package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/game-alerts/identity-service/api"
	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/jwtutil"
	"github.com/game-alerts/identity-service/internal/middleware"
)

type RouterDeps struct {
	Server            *Server
	JWTManager        *jwtutil.Manager
	PermissionChecker middleware.PermissionChecker
	InternalToken     string
	Log               *slog.Logger
}

// authPolicy объявляет, какая проверка нужна каждой операции. У каждой ровно
// одна схема: операции /admin/* закрыты правом identity.admin, всё
// остальное — общим секретом сервисов. Всё неперечисленное попадает под
// Default (внутренний токен), поэтому новая операция защищена, даже если её
// забыли классифицировать.
func authPolicy(deps RouterDeps) middleware.AuthPolicy {
	admin := middleware.Permission(deps.JWTManager, deps.PermissionChecker, domain.PermissionAdmin)

	return middleware.AuthPolicy{
		Default: []middleware.AuthStep{middleware.Require(middleware.InternalToken(deps.InternalToken))},
		Rules: []middleware.AuthRule{
			// Точки входа браузера: пользователь по определению ещё не
			// аутентифицирован. Refresh и Logout аутентифицируются самим
			// refresh-токеном в теле запроса.
			{
				Operations: []string{"StartTwitchLogin", "CompleteTwitchLogin", "Refresh", "Logout"},
				Chain:      []middleware.AuthStep{middleware.AllowAnonymous},
			},
			{
				Operations: []string{"Me"},
				Chain:      []middleware.AuthStep{middleware.Require(middleware.BearerJWT(deps.JWTManager))},
			},
			// Админка ходит с фронтенда токеном пользователя. Те же операции
			// под /internal/* остаются на общем секрете и попадают в Default.
			{
				Operations: []string{
					"AdminListGroups", "AdminCreateGroup", "AdminDeleteGroup",
					"AdminSetGroupPermissions", "AdminGetUserAccess", "AdminSetUserGroups",
				},
				Chain: []middleware.AuthStep{middleware.Require(admin)},
			},
		},
	}
}

// NewRouter регистрирует маршруты API плюс /health и /metrics. Последние два
// висят на верхнем mux и не оборачиваются middleware.Observability: они не
// часть контракта, и собственные логи с метриками им ни к чему.
func NewRouter(deps RouterDeps) http.Handler {
	// Сгенерированный код оборачивает обработчик по списку слева направо,
	// поэтому последний элемент оказывается самым внешним. RecordOperation
	// стоит последним намеренно: иначе запросы, отклонённые Authorize, до
	// него не доходили бы и попадали в метрики как operation="unknown" —
	// ровно те запросы, по которым и хочется видеть всплеск отказов.
	strictHandler := api.NewStrictHandler(deps.Server, []api.StrictMiddlewareFunc{
		middleware.Authorize(authPolicy(deps)),
		middleware.RecordOperation(),
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", deps.Server.HandleHealth)
	mux.Handle("/metrics", promhttp.Handler())
	mux.Handle("/", middleware.Observability(deps.Log)(api.Handler(strictHandler)))

	return mux
}
