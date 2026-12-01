package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	"github.com/game-alerts/external-trigger/internal/communication/http/module"
	"github.com/game-alerts/external-trigger/internal/configuration"
	"github.com/game-alerts/external-trigger/internal/database"
	"github.com/game-alerts/external-trigger/internal/service"
)

// Префиксы API. Мажорная версия живёт в пути — та же схема, что у остальных
// сервисов платформы: /api/{сервис}/v{N} для публичного API и
// /api-internal/{сервис}/v{N} для межсервисного.
//
// Несовместимое изменение вводит v2 рядом с v1, и v1 живёт, пока от него не
// отписались все клиенты; совместимые изменения идут в текущую версию.
// Версия в пути не связана с версией в huma.DefaultConfig ниже: та описывает
// сборку сервиса, эта — контракт.
//
// Константы, а не строки по месту: иначе при добавлении маршрута префикс
// пишется заново, и рано или поздно один эндпоинт окажется без версии.
const (
	apiPrefix         = "/api/external-trigger/v1"
	internalAPIPrefix = "/api-internal/external-trigger/v1"
)

// twitchEventSubPath — путь вебхука EventSub. Вне версионирования по той же
// причине, что и callback OAuth в identity: адрес уходит в Twitch при создании
// подписки, и смена версии потребовала бы пересоздания всех подписок.
// Значение должно совпадать с TWITCH_WEBHOOK_URL.
const twitchEventSubPath = "/twitch/eventsub"

// Server оборачивает HTTP сервер на базе huma.
type Server struct {
	log                  *slog.Logger
	cfg                  configuration.HTTPConfig
	http                 *http.Server
	api                  huma.API
	router               chi.Router
	subscriptionProvider *service.SubscriptionProvider
	repo                 *database.Repository
	moduleClient         *module.Client
	twitchWebhook        http.Handler
}

// New создаёт новый HTTP сервер и регистрирует маршруты.
func New(
	cfg configuration.HTTPConfig,
	log *slog.Logger,
	subscriptionProvider *service.SubscriptionProvider,
	repo *database.Repository,
	moduleClient *module.Client,
	twitchWebhook http.Handler,
) *Server {
	router := chi.NewRouter()
	api := humachi.New(router, huma.DefaultConfig("external-trigger", "1.0.0"))

	s := &Server{
		log:                  log,
		cfg:                  cfg,
		router:               router,
		api:                  api,
		subscriptionProvider: subscriptionProvider,
		repo:                 repo,
		moduleClient:         moduleClient,
		twitchWebhook:        twitchWebhook,
		http: &http.Server{
			Addr:    fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
			Handler: router,
		},
	}

	s.registerRoutes()

	return s
}

func (s *Server) registerRoutes() {
	// /health вне версионирования: это эксплуатационная проба, а не часть
	// контракта.
	huma.Register(s.api, huma.Operation{
		OperationID: "health-check",
		Method:      http.MethodGet,
		Path:        "/health",
		Summary:     "Health check",
	}, func(ctx context.Context, _ *struct{}) (*HealthResponse, error) {
		resp := &HealthResponse{}
		resp.Body.Status = "ok"
		return resp, nil
	})

	s.registerSubscriptionRoutes()
	s.registerBindingRoutes()

	// Вебхук регистрируется прямо на chi, минуя huma: его тело и заголовки
	// разбирает и проверяет по подписи обработчик библиотеки helix, а не наша
	// схема, поэтому в OpenAPI ему делать нечего.
	s.router.Handle(twitchEventSubPath, s.twitchWebhook)
}

// HealthResponse ответ health-check эндпоинта.
type HealthResponse struct {
	Body struct {
		Status string `json:"status" example:"ok"`
	}
}

// Start запускает HTTP сервер (блокирующий вызов).
func (s *Server) Start() error {
	s.log.Info("starting http server", slog.String("addr", s.http.Addr))
	if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Shutdown останавливает HTTP сервер.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}
