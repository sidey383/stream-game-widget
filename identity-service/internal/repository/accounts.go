package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/security"
)

// AccountRepo создаёт профиль вместе с первой привязкой и зачислением в
// группу по умолчанию. Вынесен из UserRepo/IdentityRepo/GroupRepo, потому что
// охватывает три таблицы в одной транзакции: профиль без привязки — это
// аккаунт, в который невозможно войти, и оставлять такой в БД при сбое на
// следующем INSERT нельзя.
type AccountRepo struct {
	db     *pgxpool.Pool
	cipher *security.Cipher
}

func NewAccountRepo(db *pgxpool.Pool, cipher *security.Cipher) *AccountRepo {
	return &AccountRepo{db: db, cipher: cipher}
}

// CreateUserWithIdentity регистрирует нового пользователя. Возвращает
// ErrDuplicate, если аккаунт провайдера уже привязан — так завершается гонка
// двух параллельных первых входов одного и того же стримера: проигравший
// повторяет поиск и находит уже созданный профиль.
func (r *AccountRepo) CreateUserWithIdentity(
	ctx context.Context,
	displayName string,
	provider domain.Provider,
	providerUserID, providerLogin string,
	tokens domain.ProviderTokens,
) (*domain.User, error) {
	accessToken, err := r.cipher.Encrypt(tokens.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("encrypt access token: %w", err)
	}
	refreshToken, err := r.cipher.Encrypt(tokens.RefreshToken)
	if err != nil {
		return nil, fmt.Errorf("encrypt refresh token: %w", err)
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var user domain.User
	err = tx.QueryRow(ctx,
		`INSERT INTO users (id, display_name) VALUES ($1, $2)
		 RETURNING id, display_name, created_at, updated_at`,
		uuid.New(), displayName,
	).Scan(&user.ID, &user.DisplayName, &user.CreatedAt, &user.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO identities
		     (user_id, provider, provider_user_id, provider_login, access_token, refresh_token, token_expires_at, scopes)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		user.ID, provider, providerUserID, providerLogin,
		accessToken, refreshToken, nullableTime(tokens.ExpiresAt), tokens.Scopes,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, ErrDuplicate
		}
		return nil, fmt.Errorf("create identity: %w", err)
	}

	// Зачисление в default здесь, а не отдельным вызовом после регистрации:
	// «каждый пользователь состоит в default» должно быть инвариантом, а не
	// тем, что обычно успевает выполниться.
	_, err = tx.Exec(ctx,
		`INSERT INTO user_groups (user_id, group_name) VALUES ($1, $2)`,
		user.ID, domain.DefaultGroup,
	)
	if err != nil {
		return nil, fmt.Errorf("add user to default group: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit tx: %w", err)
	}
	return &user, nil
}
