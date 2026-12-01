package middleware

import (
	"context"
	"errors"
	"net/http"

	"github.com/game-alerts/identity-service/api"
)

// Authenticator проверяет запрос и при успехе возвращает контекст,
// дополненный установленной личностью.
//
// Проверка ничего не пишет в ответ — она только сообщает результат, а решение
// о статусе принимает Require. Так отказ и сбой различимы: невозможность
// проверить право это не то же самое, что его отсутствие.
type Authenticator func(ctx context.Context, r *http.Request) (context.Context, error)

// authError — отказ с конкретным HTTP-статусом. Всё остальное считается сбоем
// инфраструктуры и превращается в 500: невозможность проверить право — это не
// то же самое, что его отсутствие.
type authError struct {
	status  int
	message string
}

func (e *authError) Error() string { return e.message }

func errUnauthorized(message string) error { return &authError{http.StatusUnauthorized, message} }

func errForbidden(message string) error { return &authError{http.StatusForbidden, message} }

// Require превращает проверку в шаг политики: при отказе отвечает её
// статусом, при сбое самой проверки — 500.
func Require(auth Authenticator) AuthStep {
	return func(next api.StrictHandlerFunc) api.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			authCtx, err := auth(ctx, r)
			if err == nil {
				return next(authCtx, w, r, request)
			}

			var authErr *authError
			if errors.As(err, &authErr) {
				http.Error(w, authErr.message, authErr.status)
				return nil, nil
			}

			http.Error(w, "internal error", http.StatusInternalServerError)
			return nil, err
		}
	}
}
