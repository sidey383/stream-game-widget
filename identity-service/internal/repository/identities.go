package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/security"
)

// IdentityRepo — единственное место, где токены провайдера пересекают границу
// БД, поэтому шифрование живёт здесь: выше по стеку с ними работают как с
// обычными строками, а мимо шифра записать их некуда.
type IdentityRepo struct {
	db     *pgxpool.Pool
	cipher *security.Cipher
}

func NewIdentityRepo(db *pgxpool.Pool, cipher *security.Cipher) *IdentityRepo {
	return &IdentityRepo{db: db, cipher: cipher}
}

const identityColumns = `id, user_id, provider, provider_user_id, provider_login,
	access_token, refresh_token, token_expires_at, scopes, linked_at, updated_at`

func (r *IdentityRepo) GetByProviderUserID(ctx context.Context, provider domain.Provider, providerUserID string) (*domain.Identity, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+identityColumns+` FROM identities WHERE provider = $1 AND provider_user_id = $2`,
		provider, providerUserID,
	)
	return r.scanIdentity(row)
}

func (r *IdentityRepo) GetByUserAndProvider(ctx context.Context, userID uuid.UUID, provider domain.Provider) (*domain.Identity, error) {
	row := r.db.QueryRow(ctx,
		`SELECT `+identityColumns+` FROM identities WHERE user_id = $1 AND provider = $2`,
		userID, provider,
	)
	return r.scanIdentity(row)
}

// ListByUser возвращает привязки пользователя без токенов: список нужен для
// показа профиля, а расшифровывать то, что вызывающий всё равно не смотрит,
// незачем.
func (r *IdentityRepo) ListByUser(ctx context.Context, userID uuid.UUID) ([]domain.Identity, error) {
	rows, err := r.db.Query(ctx,
		`SELECT id, user_id, provider, provider_user_id, provider_login, linked_at, updated_at
		 FROM identities WHERE user_id = $1 ORDER BY linked_at`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	defer rows.Close()

	var identities []domain.Identity
	for rows.Next() {
		var i domain.Identity
		if err := rows.Scan(&i.ID, &i.UserID, &i.Provider, &i.ProviderUserID, &i.ProviderLogin, &i.LinkedAt, &i.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan identity: %w", err)
		}
		identities = append(identities, i)
	}
	return identities, rows.Err()
}

// UpdateOnLogin обновляет привязку после успешного повторного входа: логин у
// провайдера мог смениться, токены выданы новые.
func (r *IdentityRepo) UpdateOnLogin(ctx context.Context, id int64, providerLogin string, tokens domain.ProviderTokens) error {
	return r.updateIdentity(ctx, id, &providerLogin, tokens)
}

// UpdateTokens сохраняет токены, полученные при их обновлении, не трогая
// остальные поля привязки.
func (r *IdentityRepo) UpdateTokens(ctx context.Context, id int64, tokens domain.ProviderTokens) error {
	return r.updateIdentity(ctx, id, nil, tokens)
}

func (r *IdentityRepo) updateIdentity(ctx context.Context, id int64, providerLogin *string, tokens domain.ProviderTokens) error {
	accessToken, refreshToken, err := r.encryptTokens(tokens)
	if err != nil {
		return err
	}

	tag, err := r.db.Exec(ctx,
		`UPDATE identities
		 SET provider_login   = COALESCE($2, provider_login),
		     access_token     = $3,
		     refresh_token    = $4,
		     token_expires_at = $5,
		     scopes           = $6,
		     updated_at       = now()
		 WHERE id = $1`,
		id, providerLogin, accessToken, refreshToken, nullableTime(tokens.ExpiresAt), tokens.Scopes,
	)
	if err != nil {
		return fmt.Errorf("update identity: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *IdentityRepo) encryptTokens(tokens domain.ProviderTokens) (accessToken, refreshToken []byte, err error) {
	accessToken, err = r.cipher.Encrypt(tokens.AccessToken)
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt access token: %w", err)
	}
	refreshToken, err = r.cipher.Encrypt(tokens.RefreshToken)
	if err != nil {
		return nil, nil, fmt.Errorf("encrypt refresh token: %w", err)
	}
	return accessToken, refreshToken, nil
}

func (r *IdentityRepo) scanIdentity(row pgx.Row) (*domain.Identity, error) {
	var (
		i              domain.Identity
		accessToken    []byte
		refreshToken   []byte
		tokenExpiresAt *time.Time
	)
	err := row.Scan(&i.ID, &i.UserID, &i.Provider, &i.ProviderUserID, &i.ProviderLogin,
		&accessToken, &refreshToken, &tokenExpiresAt, &i.Scopes, &i.LinkedAt, &i.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("scan identity: %w", err)
	}

	if i.AccessToken, err = r.cipher.Decrypt(accessToken); err != nil {
		return nil, fmt.Errorf("decrypt access token: %w", err)
	}
	if i.RefreshToken, err = r.cipher.Decrypt(refreshToken); err != nil {
		return nil, fmt.Errorf("decrypt refresh token: %w", err)
	}
	if tokenExpiresAt != nil {
		i.TokenExpiresAt = *tokenExpiresAt
	}
	return &i, nil
}

// nullableTime отображает нулевое время в NULL: отсутствие срока действия —
// это отсутствие значения, а не 0001-01-01.
func nullableTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
