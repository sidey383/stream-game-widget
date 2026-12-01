package middleware

import (
	"context"
	"net/http"

	"github.com/game-alerts/identity-service/api"
)

// AuthStep оборачивает StrictHandlerFunc одной проверкой аутентификации или
// авторизации. Шаги мелкие и составные: BearerJWT кладёт в контекст
// установленную личность, а следующий шаг читает её, не зная, как именно она
// была установлена.
type AuthStep func(api.StrictHandlerFunc) api.StrictHandlerFunc

// AllowAnonymous — пустой шаг для явно публичных операций.
func AllowAnonymous(next api.StrictHandlerFunc) api.StrictHandlerFunc { return next }

// AuthRule переопределяет Default для набора операций с одинаковым
// требованием, чтобы серия одинаково защищённых эндпоинтов не требовала
// копии правила на каждый.
type AuthRule struct {
	Operations []string
	Chain      []AuthStep
}

// AuthPolicy — таблица авторизации в духе Spring Security: явные Rules
// выигрывают, всё неперечисленное попадает под Default. Пустой Default
// означает отказ: политика закрывается по умолчанию, даже если про новую
// операцию забыли, вместо того чтобы молча пропускать всё подряд.
type AuthPolicy struct {
	Default []AuthStep
	Rules   []AuthRule
}

func denyAll(_ api.StrictHandlerFunc) api.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, nil
	}
}

// Authorize собирает единственный StrictMiddlewareFunc, применяющий политику
// к каждой операции: Chain[0] выполняется первым.
//
// Соответствие operationId → цепочка компилируется в map один раз: политика
// фиксируется на старте и больше не меняется, поэтому запрос платит за поиск
// в map, а не за проход по Rules.
func Authorize(policy AuthPolicy) api.StrictMiddlewareFunc {
	byOperation := make(map[string][]AuthStep, len(policy.Rules))
	for _, r := range policy.Rules {
		for _, op := range r.Operations {
			byOperation[op] = r.Chain
		}
	}

	defaultChain := policy.Default
	if len(defaultChain) == 0 {
		defaultChain = []AuthStep{denyAll}
	}

	return func(f api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
		chain, ok := byOperation[operationID]
		if !ok {
			chain = defaultChain
		}
		result := f
		for i := len(chain) - 1; i >= 0; i-- {
			result = chain[i](result)
		}
		return result
	}
}
