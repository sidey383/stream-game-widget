package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// HTTP-метрики размечены operationId, а не путём запроса: путь содержит UUID
// и идентификаторы Twitch, и разметка по нему породила бы новую серию на
// каждого пользователя.
var (
	HTTPRequestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "identity_http_requests_total",
		Help: "Total number of HTTP requests.",
	}, []string{"operation", "method", "status"})

	HTTPRequestDurationSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "identity_http_request_duration_seconds",
		Help:    "HTTP request duration in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation", "method"})

	LoginAttempts = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "identity_login_attempts_total",
		Help: "Total number of completed Twitch login attempts.",
	}, []string{"result"})

	TwitchTokenRefreshes = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "identity_twitch_token_refreshes_total",
		Help: "Total number of Twitch access token refresh attempts.",
	}, []string{"result"})
)
