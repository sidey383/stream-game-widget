package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/internal/jwtutil"
)

type contextKey int

const userIDContextKey contextKey = iota

var errMissingBearerToken = errors.New("missing bearer token")

// PermissionChecker сообщает, есть ли у пользователя право прямо сейчас.
// Реализуется service.AccessService.
type PermissionChecker interface {
	HasPermission(ctx context.Context, userID uuid.UUID, permission string) (bool, error)
}

// UserIDFromContext возвращает пользователя, установленного BearerJWT.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(userIDContextKey).(uuid.UUID)
	return id, ok
}

// WithUserID кладёт установленного пользователя в контекст, откуда его
// достают обработчики.
func WithUserID(ctx context.Context, userID uuid.UUID) context.Context {
	return context.WithValue(ctx, userIDContextKey, userID)
}

// AuthenticateRequest проверяет bearer-токен из заголовка Authorization и
// возвращает его владельца.
func AuthenticateRequest(manager *jwtutil.Manager, r *http.Request) (uuid.UUID, error) {
	authHeader := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(authHeader, "Bearer ")
	if !ok || token == "" {
		return uuid.Nil, errMissingBearerToken
	}

	claims, err := manager.ParseAccessToken(token)
	if err != nil {
		return uuid.Nil, err
	}
	return claims.UserID()
}

// BearerJWT — проверка access-токена пользователя.
func BearerJWT(manager *jwtutil.Manager) Authenticator {
	return func(ctx context.Context, r *http.Request) (context.Context, error) {
		userID, err := AuthenticateRequest(manager, r)
		if err != nil {
			return nil, errUnauthorized("unauthorized")
		}
		return WithUserID(ctx, userID), nil
	}
}

// Permission — проверка access-токена и одного права его владельца.
//
// Право читается из базы, а не из клейма perms: клейм существует для
// остальных сервисов платформы, у которых нашей базы нет, а сам identity
// обязан отвечать на «можно ли этому пользователю править доступы» по
// актуальному состоянию. Иначе администратор, у которого право только что
// отобрали, продолжал бы им пользоваться до истечения выданного токена.
func Permission(manager *jwtutil.Manager, checker PermissionChecker, permission string) Authenticator {
	authenticate := BearerJWT(manager)

	return func(ctx context.Context, r *http.Request) (context.Context, error) {
		authCtx, err := authenticate(ctx, r)
		if err != nil {
			return nil, err
		}

		userID, ok := UserIDFromContext(authCtx)
		if !ok {
			return nil, errUnauthorized("unauthorized")
		}

		has, err := checker.HasPermission(ctx, userID, permission)
		if err != nil {
			return nil, fmt.Errorf("check permission %q: %w", permission, err)
		}
		if !has {
			return nil, errForbidden("forbidden")
		}
		return authCtx, nil
	}
}
