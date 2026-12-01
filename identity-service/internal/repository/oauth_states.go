package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/internal/domain"
)

type OAuthStateRepo struct {
	db *pgxpool.Pool
}

func NewOAuthStateRepo(db *pgxpool.Pool) *OAuthStateRepo {
	return &OAuthStateRepo{db: db}
}

func (r *OAuthStateRepo) Create(ctx context.Context, stateHash string, provider domain.Provider, returnTo string, expiresAt time.Time) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO oauth_states (state_hash, provider, return_to, expires_at) VALUES ($1, $2, $3, $4)`,
		stateHash, provider, returnTo, expiresAt,
	)
	if err != nil {
		return fmt.Errorf("create oauth state: %w", err)
	}
	return nil
}

// Consume гасит state и отдаёт сохранённый вместе с ним return_to. Удаление и
// чтение — один DELETE ... RETURNING, поэтому повторный возврат с тем же
// state (в том числе подсунутый чужой ссылкой) не находит строки и
// заканчивается ErrNotFound, а не вторым входом.
func (r *OAuthStateRepo) Consume(ctx context.Context, stateHash string, provider domain.Provider) (string, error) {
	var returnTo string
	err := r.db.QueryRow(ctx,
		`DELETE FROM oauth_states
		 WHERE state_hash = $1 AND provider = $2 AND expires_at > now()
		 RETURNING return_to`,
		stateHash, provider,
	).Scan(&returnTo)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("consume oauth state: %w", err)
	}
	return returnTo, nil
}

// DeleteExpired убирает state незавершённых входов — пользователь ушёл со
// страницы Twitch и не вернулся.
func (r *OAuthStateRepo) DeleteExpired(ctx context.Context) (int64, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM oauth_states WHERE expires_at < now()`)
	if err != nil {
		return 0, fmt.Errorf("delete expired oauth states: %w", err)
	}
	return tag.RowsAffected(), nil
}
