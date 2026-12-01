package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/jwtutil"
	"github.com/game-alerts/identity-service/internal/repository"
	"github.com/game-alerts/identity-service/internal/security"
	"github.com/game-alerts/identity-service/internal/twitch"
)

var (
	ErrInvalidReturnTo     = errors.New("return_to must be a path starting with /")
	ErrInvalidState        = errors.New("invalid or expired oauth state")
	ErrAccessDenied        = errors.New("user denied access on the provider side")
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
)

// AuthService владеет входом через провайдера и жизненным циклом сессии:
// от выдачи state до отзыва refresh-токена.
type AuthService struct {
	users         *repository.UserRepo
	identities    *repository.IdentityRepo
	accounts      *repository.AccountRepo
	refreshTokens *repository.RefreshTokenRepo
	oauthStates   *repository.OAuthStateRepo
	groups        *repository.GroupRepo

	twitch     *twitch.Client
	jwt        *jwtutil.Manager
	refreshTTL time.Duration
	stateTTL   time.Duration
	log        *slog.Logger
}

func NewAuthService(
	users *repository.UserRepo,
	identities *repository.IdentityRepo,
	accounts *repository.AccountRepo,
	refreshTokens *repository.RefreshTokenRepo,
	oauthStates *repository.OAuthStateRepo,
	groups *repository.GroupRepo,
	twitchClient *twitch.Client,
	jwt *jwtutil.Manager,
	refreshTTL time.Duration,
	stateTTL time.Duration,
	log *slog.Logger,
) *AuthService {
	return &AuthService{
		users:         users,
		identities:    identities,
		accounts:      accounts,
		refreshTokens: refreshTokens,
		oauthStates:   oauthStates,
		groups:        groups,
		twitch:        twitchClient,
		jwt:           jwt,
		refreshTTL:    refreshTTL,
		stateTTL:      stateTTL,
		log:           log,
	}
}

type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int
}

// Session — результат завершённого входа. ReturnTo возвращается наверх
// нетронутым: решение, куда именно отправить браузер, принимает httpapi,
// который знает базовый URL сайта.
type Session struct {
	TokenPair
	ReturnTo  string
	IsNewUser bool
}

// StartTwitchLogin выдаёт одноразовый state и ссылку на авторизацию Twitch.
// В БД уходит только хэш state — само значение существует лишь в выданной
// пользователю ссылке.
func (s *AuthService) StartTwitchLogin(ctx context.Context, returnTo string) (string, error) {
	if err := validateReturnTo(returnTo); err != nil {
		return "", err
	}

	state, err := security.GenerateOpaqueToken()
	if err != nil {
		return "", fmt.Errorf("generate oauth state: %w", err)
	}

	expiresAt := time.Now().Add(s.stateTTL)
	if err := s.oauthStates.Create(ctx, security.HashToken(state), domain.ProviderTwitch, returnTo, expiresAt); err != nil {
		return "", fmt.Errorf("store oauth state: %w", err)
	}

	return s.twitch.AuthorizeURL(state), nil
}

// CompleteTwitchLogin завершает вход: гасит state, меняет код на токены
// Twitch и находит или создаёт локальный профиль. Регистрация и вход — один
// и тот же путь: отдельного эндпоинта регистрации нет, потому что «первый
// вход» отличается от остальных только отсутствием строки в identities.
func (s *AuthService) CompleteTwitchLogin(ctx context.Context, code, state string) (*Session, error) {
	returnTo, err := s.oauthStates.Consume(ctx, security.HashToken(state), domain.ProviderTwitch)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidState
		}
		return nil, fmt.Errorf("consume oauth state: %w", err)
	}
	if code == "" {
		return nil, ErrAccessDenied
	}

	twitchTokens, err := s.twitch.ExchangeCode(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange twitch code: %w", err)
	}

	twitchUser, err := s.twitch.CurrentUser(ctx, twitchTokens.AccessToken)
	if err != nil {
		return nil, fmt.Errorf("fetch twitch user: %w", err)
	}

	tokens := domain.ProviderTokens{
		AccessToken:  twitchTokens.AccessToken,
		RefreshToken: twitchTokens.RefreshToken,
		ExpiresAt:    twitchTokens.ExpiresAt,
		Scopes:       twitchTokens.Scopes,
	}

	userID, isNew, err := s.resolveUser(ctx, twitchUser, tokens)
	if err != nil {
		return nil, err
	}

	pair, err := s.issueTokenPair(ctx, userID)
	if err != nil {
		return nil, err
	}

	return &Session{TokenPair: *pair, ReturnTo: returnTo, IsNewUser: isNew}, nil
}

// resolveUser находит профиль по аккаунту Twitch или создаёт новый.
func (s *AuthService) resolveUser(ctx context.Context, twitchUser *twitch.User, tokens domain.ProviderTokens) (uuid.UUID, bool, error) {
	identity, err := s.identities.GetByProviderUserID(ctx, domain.ProviderTwitch, twitchUser.ID)
	switch {
	case err == nil:
		if err := s.identities.UpdateOnLogin(ctx, identity.ID, twitchUser.Login, tokens); err != nil {
			return uuid.Nil, false, fmt.Errorf("update identity on login: %w", err)
		}
		return identity.UserID, false, nil

	case errors.Is(err, repository.ErrNotFound):
		// Регистрация.

	default:
		return uuid.Nil, false, fmt.Errorf("lookup identity: %w", err)
	}

	displayName := twitchUser.DisplayName
	if displayName == "" {
		displayName = twitchUser.Login
	}

	user, err := s.accounts.CreateUserWithIdentity(ctx, displayName, domain.ProviderTwitch, twitchUser.ID, twitchUser.Login, tokens)
	switch {
	case err == nil:
		return user.ID, true, nil

	case errors.Is(err, repository.ErrDuplicate):
		// Два первых входа одного стримера разошлись по разным репликам и
		// добрались до INSERT одновременно. Проигравший просто перечитывает
		// уже созданную привязку — для пользователя это обычный вход.
		identity, err := s.identities.GetByProviderUserID(ctx, domain.ProviderTwitch, twitchUser.ID)
		if err != nil {
			return uuid.Nil, false, fmt.Errorf("lookup identity after duplicate: %w", err)
		}
		if err := s.identities.UpdateOnLogin(ctx, identity.ID, twitchUser.Login, tokens); err != nil {
			return uuid.Nil, false, fmt.Errorf("update identity on login: %w", err)
		}
		return identity.UserID, false, nil

	default:
		return uuid.Nil, false, fmt.Errorf("create user with identity: %w", err)
	}
}

// AccessToken — обновлённый access-токен без выдачи нового refresh-токена.
type AccessToken struct {
	Token     string
	ExpiresIn int
}

func (s *AuthService) Refresh(ctx context.Context, refreshToken string) (*AccessToken, error) {
	rt, err := s.refreshTokens.Get(ctx, security.HashToken(refreshToken))
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrInvalidRefreshToken
		}
		return nil, fmt.Errorf("refresh lookup: %w", err)
	}
	if rt.Revoked || time.Now().After(rt.ExpiresAt) {
		return nil, ErrInvalidRefreshToken
	}

	accessToken, err := s.issueAccessToken(ctx, rt.UserID)
	if err != nil {
		return nil, err
	}

	return &AccessToken{Token: accessToken, ExpiresIn: int(s.jwt.AccessTTL().Seconds())}, nil
}

func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	return s.refreshTokens.Revoke(ctx, security.HashToken(refreshToken))
}

// Profile — профиль пользователя вместе с его привязками и доступом.
type Profile struct {
	User        domain.User
	Identities  []domain.Identity
	Groups      []string
	Permissions []string
}

func (s *AuthService) Me(ctx context.Context, userID uuid.UUID) (*Profile, error) {
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("get user: %w", err)
	}

	identities, err := s.identities.ListByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}

	groups, err := s.groups.ListUserGroups(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list user groups: %w", err)
	}

	permissions, err := s.groups.EffectivePermissions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list effective permissions: %w", err)
	}

	return &Profile{User: *user, Identities: identities, Groups: groups, Permissions: permissions}, nil
}

// CleanupExpired удаляет протухшие state незавершённых входов и истёкшие
// refresh-токены.
func (s *AuthService) CleanupExpired(ctx context.Context) (states, tokens int64, err error) {
	states, err = s.oauthStates.DeleteExpired(ctx)
	if err != nil {
		return 0, 0, err
	}
	tokens, err = s.refreshTokens.DeleteExpired(ctx)
	if err != nil {
		return states, 0, err
	}
	return states, tokens, nil
}

// issueAccessToken вшивает в токен действующие права пользователя. Они
// читаются на каждой выдаче и на каждом обновлении, поэтому изменение прав
// доезжает до остальных сервисов со следующим POST /auth/refresh, а не
// требует отдельного механизма рассылки.
func (s *AuthService) issueAccessToken(ctx context.Context, userID uuid.UUID) (string, error) {
	permissions, err := s.groups.EffectivePermissions(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("list effective permissions: %w", err)
	}

	accessToken, err := s.jwt.IssueAccessToken(userID, permissions)
	if err != nil {
		return "", fmt.Errorf("issue access token: %w", err)
	}
	return accessToken, nil
}

func (s *AuthService) issueTokenPair(ctx context.Context, userID uuid.UUID) (*TokenPair, error) {
	accessToken, err := s.issueAccessToken(ctx, userID)
	if err != nil {
		return nil, err
	}

	refreshToken, err := security.GenerateOpaqueToken()
	if err != nil {
		return nil, fmt.Errorf("generate refresh token: %w", err)
	}
	expiresAt := time.Now().Add(s.refreshTTL)
	if err := s.refreshTokens.Create(ctx, security.HashToken(refreshToken), userID, expiresAt); err != nil {
		return nil, fmt.Errorf("store refresh token: %w", err)
	}

	return &TokenPair{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int(s.jwt.AccessTTL().Seconds()),
	}, nil
}

// validateReturnTo пропускает только путь внутри сайта. Абсолютный URL,
// протокол-относительный "//evil.tld" и его вариант через обратный слэш
// (часть браузеров нормализует "/\" в "//") превратили бы вход в открытый
// редирект, уносящий свежевыданные токены на чужой домен.
func validateReturnTo(returnTo string) error {
	if returnTo == "" {
		return nil
	}
	if !strings.HasPrefix(returnTo, "/") {
		return ErrInvalidReturnTo
	}
	if strings.HasPrefix(returnTo, "//") || strings.HasPrefix(returnTo, `/\`) {
		return ErrInvalidReturnTo
	}
	return nil
}
