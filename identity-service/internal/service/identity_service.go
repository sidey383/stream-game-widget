package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/metrics"
	"github.com/game-alerts/identity-service/internal/repository"
	"github.com/game-alerts/identity-service/internal/twitch"
)

// ErrReauthRequired означает, что сохранённый refresh-токен провайдера больше
// не действует: доступ отозван пользователем или сброшен сменой пароля.
// Восстановить его сервис не может — нужен новый вход.
var ErrReauthRequired = errors.New("provider re-authorization required")

// twitchTokenRefreshSkew — запас, с которым токен считается истекающим.
// Токен, живущий ещё несколько секунд, успеет протухнуть, пока
// сервис-потребитель дойдёт с ним до Twitch.
const twitchTokenRefreshSkew = time.Minute

// IdentityService отвечает на вопросы других сервисов о пользователях и их
// привязках и выдаёт действующие токены провайдера.
type IdentityService struct {
	users      *repository.UserRepo
	identities *repository.IdentityRepo
	twitch     *twitch.Client
	log        *slog.Logger
}

func NewIdentityService(
	users *repository.UserRepo,
	identities *repository.IdentityRepo,
	twitchClient *twitch.Client,
	log *slog.Logger,
) *IdentityService {
	return &IdentityService{users: users, identities: identities, twitch: twitchClient, log: log}
}

// ErrNotFound пробрасывается наверх как есть: httpapi отличает по нему 404 от
// внутренней ошибки.
var ErrNotFound = repository.ErrNotFound

func (s *IdentityService) GetUser(ctx context.Context, userID uuid.UUID) (*domain.User, error) {
	return s.users.GetByID(ctx, userID)
}

// ResolveTwitchIdentity находит привязку по идентификатору пользователя
// Twitch — обратное разрешение для сервисов, которые получают события с
// broadcaster_user_id и должны понять, чьи они.
func (s *IdentityService) ResolveTwitchIdentity(ctx context.Context, twitchUserID string) (*domain.Identity, error) {
	return s.identities.GetByProviderUserID(ctx, domain.ProviderTwitch, twitchUserID)
}

// TwitchToken — действующий user-scoped токен Twitch.
type TwitchToken struct {
	AccessToken string
	ExpiresAt   time.Time
	Scopes      []string
}

// TwitchAccessToken отдаёт действующий токен пользователя, обновляя его при
// необходимости. Обновление живёт только здесь: Twitch выдаёт новый
// refresh-токен на каждое обновление и гасит предыдущий, поэтому обновлять
// параллельно из нескольких сервисов означало бы регулярно ронять привязку.
func (s *IdentityService) TwitchAccessToken(ctx context.Context, userID uuid.UUID) (*TwitchToken, error) {
	identity, err := s.identities.GetByUserAndProvider(ctx, userID, domain.ProviderTwitch)
	if err != nil {
		return nil, err
	}

	if identity.AccessToken != "" && time.Until(identity.TokenExpiresAt) > twitchTokenRefreshSkew {
		return &TwitchToken{
			AccessToken: identity.AccessToken,
			ExpiresAt:   identity.TokenExpiresAt,
			Scopes:      identity.Scopes,
		}, nil
	}

	if identity.RefreshToken == "" {
		return nil, ErrReauthRequired
	}

	refreshed, err := s.twitch.RefreshTokens(ctx, identity.RefreshToken)
	if err != nil {
		if errors.Is(err, twitch.ErrInvalidGrant) {
			metrics.TwitchTokenRefreshes.WithLabelValues("invalid_grant").Inc()
			s.log.Warn("twitch refresh token rejected, re-authorization required",
				"user_id", userID, "twitch_user_id", identity.ProviderUserID)
			return nil, ErrReauthRequired
		}
		metrics.TwitchTokenRefreshes.WithLabelValues("error").Inc()
		return nil, fmt.Errorf("refresh twitch tokens: %w", err)
	}

	tokens := domain.ProviderTokens{
		AccessToken:  refreshed.AccessToken,
		RefreshToken: refreshed.RefreshToken,
		ExpiresAt:    refreshed.ExpiresAt,
		Scopes:       refreshed.Scopes,
	}
	if err := s.identities.UpdateTokens(ctx, identity.ID, tokens); err != nil {
		return nil, fmt.Errorf("store refreshed twitch tokens: %w", err)
	}
	metrics.TwitchTokenRefreshes.WithLabelValues("success").Inc()

	return &TwitchToken{
		AccessToken: refreshed.AccessToken,
		ExpiresAt:   refreshed.ExpiresAt,
		Scopes:      refreshed.Scopes,
	}, nil
}
