package middleware

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/api"
	"github.com/game-alerts/identity-service/internal/metrics"
)

// routeInfo переносит operationId от сгенерированного обработчика обратно во
// внешний middleware. Через указатель, а не через значение в контексте:
// контекст, дополненный внутри цепочки, наружу не возвращается, а метрики
// нужно разметить именно операцией — путь запроса содержит идентификаторы
// пользователей и в качестве метки непригоден.
type routeInfo struct {
	operationID string
}

type routeInfoContextKey int

const routeInfoKey routeInfoContextKey = 0

// RecordOperation — StrictMiddlewareFunc, сообщающий внешнему middleware,
// какая операция обслужила запрос.
func RecordOperation() api.StrictMiddlewareFunc {
	return func(f api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if info, ok := ctx.Value(routeInfoKey).(*routeInfo); ok {
				info.operationID = operationID
			}
			return f(ctx, w, r, request)
		}
	}
}

// Observability оборачивает каждый запрос идентификатором запроса,
// структурированным логом и метриками Prometheus.
func Observability(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestID := r.Header.Get("X-Request-Id")
			if requestID == "" {
				requestID = uuid.NewString()
			}
			w.Header().Set("X-Request-Id", requestID)

			info := &routeInfo{}
			ctx := context.WithValue(r.Context(), routeInfoKey, info)

			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			start := time.Now()
			next.ServeHTTP(rec, r.WithContext(ctx))
			duration := time.Since(start)

			operation := info.operationID
			if operation == "" {
				operation = "unknown"
			}

			metrics.HTTPRequestsTotal.WithLabelValues(operation, r.Method, http.StatusText(rec.status)).Inc()
			metrics.HTTPRequestDurationSeconds.WithLabelValues(operation, r.Method).Observe(duration.Seconds())

			log.Info("http request",
				"request_id", requestID,
				"operation", operation,
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", duration.Milliseconds(),
				"remote_ip", ClientIP(r),
			)
		})
	}
}

// statusRecorder запоминает код ответа: net/http его не отдаёт, а без него
// метрики и лог доступа бессмысленны.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wroteHeader {
		r.status = status
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	return r.ResponseWriter.Write(b)
}

func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		return xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
