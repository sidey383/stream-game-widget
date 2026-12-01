package middleware

import (
	"context"
	"crypto/subtle"
	"net/http"
)

// ValidInternalToken сообщает, несёт ли запрос ожидаемый X-Internal-Token.
func ValidInternalToken(r *http.Request, expected string) bool {
	got := r.Header.Get("X-Internal-Token")
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

// InternalToken — проверка общего секрета, которым сервисы платформы
// представляются друг другу. Личность пользователя при этом не
// устанавливается: за внутренним токеном стоит сервис, а не человек.
func InternalToken(expected string) Authenticator {
	return func(ctx context.Context, r *http.Request) (context.Context, error) {
		if !ValidInternalToken(r, expected) {
			return nil, errUnauthorized("unauthorized")
		}
		return ctx, nil
	}
}
