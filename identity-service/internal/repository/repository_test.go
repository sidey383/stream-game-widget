package repository

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/migrate"
	"github.com/game-alerts/identity-service/internal/security"
)

// Тесты этого пакета работают против настоящего PostgreSQL: проверять здесь
// нечего, кроме SQL, а подменённая БД проверяла бы подмену. Без
// IDENTITY_TEST_DB_DSN они пропускаются, чтобы `go test ./...` оставался
// запускаемым без окружения.
//
//	IDENTITY_TEST_DB_DSN='postgres://identity:identity@127.0.0.1:5432/identity?sslmode=disable' go test ./internal/repository/
func testPool(t *testing.T) (*pgxpool.Pool, *security.Cipher) {
	t.Helper()

	dsn := os.Getenv("IDENTITY_TEST_DB_DSN")
	if dsn == "" {
		t.Skip("IDENTITY_TEST_DB_DSN is not set")
	}

	ctx := context.Background()
	silent := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := migrate.Run(dsn, silent); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	// users чистится каскадом: identities, refresh_tokens и user_groups
	// ссылаются на него. Группы вычищаются кроме default — она заводится
	// миграцией, и без неё сломалась бы регистрация в следующем тесте.
	if _, err := pool.Exec(ctx, `TRUNCATE users, oauth_states CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM groups WHERE name <> $1`, domain.DefaultGroup); err != nil {
		t.Fatalf("clear groups: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM group_permissions`); err != nil {
		t.Fatalf("clear group permissions: %v", err)
	}

	cipher, err := security.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	return pool, cipher
}

func testTokens() domain.ProviderTokens {
	return domain.ProviderTokens{
		AccessToken:  "twitch-access",
		RefreshToken: "twitch-refresh",
		ExpiresAt:    time.Now().Add(time.Hour).UTC(),
		Scopes:       []string{"channel:read:redemptions"},
	}
}

func TestRegistrationAndLogin(t *testing.T) {
	pool, cipher := testPool(t)
	ctx := context.Background()

	accounts := NewAccountRepo(pool, cipher)
	identities := NewIdentityRepo(pool, cipher)
	users := NewUserRepo(pool)

	user, err := accounts.CreateUserWithIdentity(ctx, "Sidey383", domain.ProviderTwitch, "123456789", "sidey383", testTokens())
	if err != nil {
		t.Fatalf("CreateUserWithIdentity: %v", err)
	}
	if user.ID == uuid.Nil || user.DisplayName != "Sidey383" || user.CreatedAt.IsZero() {
		t.Fatalf("got %+v", user)
	}

	// Токены обязаны лежать в БД зашифрованными.
	var storedAccess []byte
	if err := pool.QueryRow(ctx, `SELECT access_token FROM identities WHERE provider_user_id = $1`, "123456789").Scan(&storedAccess); err != nil {
		t.Fatalf("read raw access token: %v", err)
	}
	if bytes.Contains(storedAccess, []byte("twitch-access")) {
		t.Fatal("access token is stored in plaintext")
	}

	identity, err := identities.GetByProviderUserID(ctx, domain.ProviderTwitch, "123456789")
	if err != nil {
		t.Fatalf("GetByProviderUserID: %v", err)
	}
	if identity.UserID != user.ID {
		t.Errorf("identity.UserID = %s, want %s", identity.UserID, user.ID)
	}
	if identity.AccessToken != "twitch-access" || identity.RefreshToken != "twitch-refresh" {
		t.Errorf("tokens did not survive the round trip: %+v", identity)
	}
	if len(identity.Scopes) != 1 || identity.Scopes[0] != "channel:read:redemptions" {
		t.Errorf("scopes = %v", identity.Scopes)
	}

	// Повторный вход того же аккаунта Twitch не заводит второй профиль.
	_, err = accounts.CreateUserWithIdentity(ctx, "Sidey383", domain.ProviderTwitch, "123456789", "sidey383", testTokens())
	if !errors.Is(err, ErrDuplicate) {
		t.Fatalf("got %v, want ErrDuplicate", err)
	}
	var userCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&userCount); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if userCount != 1 {
		t.Fatalf("users = %d, want 1: the failed registration left a profile behind", userCount)
	}

	// Смена логина на стороне Twitch подхватывается на входе.
	renewed := testTokens()
	renewed.AccessToken = "twitch-access-2"
	if err := identities.UpdateOnLogin(ctx, identity.ID, "sidey383_new", renewed); err != nil {
		t.Fatalf("UpdateOnLogin: %v", err)
	}
	identity, err = identities.GetByUserAndProvider(ctx, user.ID, domain.ProviderTwitch)
	if err != nil {
		t.Fatalf("GetByUserAndProvider: %v", err)
	}
	if identity.ProviderLogin != "sidey383_new" || identity.AccessToken != "twitch-access-2" {
		t.Errorf("got %+v", identity)
	}

	// UpdateTokens не трогает логин.
	if err := identities.UpdateTokens(ctx, identity.ID, testTokens()); err != nil {
		t.Fatalf("UpdateTokens: %v", err)
	}
	identity, err = identities.GetByUserAndProvider(ctx, user.ID, domain.ProviderTwitch)
	if err != nil {
		t.Fatalf("GetByUserAndProvider: %v", err)
	}
	if identity.ProviderLogin != "sidey383_new" {
		t.Errorf("provider_login = %q, want it untouched", identity.ProviderLogin)
	}

	list, err := identities.ListByUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListByUser: %v", err)
	}
	if len(list) != 1 || list[0].Provider != domain.ProviderTwitch {
		t.Fatalf("got %+v", list)
	}
	if list[0].AccessToken != "" {
		t.Error("ListByUser must not return provider tokens")
	}

	if _, err := users.GetByID(ctx, user.ID); err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if _, err := users.GetByID(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
	if _, err := identities.GetByProviderUserID(ctx, domain.ProviderTwitch, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestRefreshTokens(t *testing.T) {
	pool, cipher := testPool(t)
	ctx := context.Background()

	accounts := NewAccountRepo(pool, cipher)
	tokens := NewRefreshTokenRepo(pool)

	user, err := accounts.CreateUserWithIdentity(ctx, "Sidey383", domain.ProviderTwitch, "123456789", "sidey383", testTokens())
	if err != nil {
		t.Fatalf("CreateUserWithIdentity: %v", err)
	}

	if err := tokens.Create(ctx, "hash-live", user.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	stored, err := tokens.Get(ctx, "hash-live")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if stored.UserID != user.ID || stored.Revoked {
		t.Fatalf("got %+v", stored)
	}

	if err := tokens.Revoke(ctx, "hash-live"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	stored, err = tokens.Get(ctx, "hash-live")
	if err != nil {
		t.Fatalf("Get after revoke: %v", err)
	}
	if !stored.Revoked {
		t.Error("token is not marked revoked")
	}

	if _, err := tokens.Get(ctx, "unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}

	if err := tokens.Create(ctx, "hash-expired", user.ID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	deleted, err := tokens.DeleteExpired(ctx)
	if err != nil {
		t.Fatalf("DeleteExpired: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted %d, want 1 (only the expired one)", deleted)
	}
	if _, err := tokens.Get(ctx, "hash-live"); err != nil {
		t.Errorf("the live token was deleted too: %v", err)
	}
}

func TestOAuthStateIsSingleUse(t *testing.T) {
	pool, _ := testPool(t)
	ctx := context.Background()

	states := NewOAuthStateRepo(pool)

	if err := states.Create(ctx, "state-hash", domain.ProviderTwitch, "/dashboard", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Create: %v", err)
	}

	returnTo, err := states.Consume(ctx, "state-hash", domain.ProviderTwitch)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}
	if returnTo != "/dashboard" {
		t.Errorf("return_to = %q, want /dashboard", returnTo)
	}

	// Повторный переход по той же ссылке не должен давать второй вход.
	if _, err := states.Consume(ctx, "state-hash", domain.ProviderTwitch); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}

	if err := states.Create(ctx, "expired-hash", domain.ProviderTwitch, "", time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("Create expired: %v", err)
	}
	if _, err := states.Consume(ctx, "expired-hash", domain.ProviderTwitch); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired state was accepted: %v", err)
	}
	deleted, err := states.DeleteExpired(ctx)
	if err != nil {
		t.Fatalf("DeleteExpired: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted %d, want 1", deleted)
	}
}
