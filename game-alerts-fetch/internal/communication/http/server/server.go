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
}

// New создаёт новый HTTP сервер и регистрирует маршруты.
func New(
	cfg configuration.HTTPConfig,
	log *slog.Logger,
	subscriptionProvider *service.SubscriptionProvider,
	repo *database.Repository,
	moduleClient *module.Client,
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
		http: &http.Server{
			Addr:    fmt.Sprintf("%s:%d", cfg.Host, cfg.Port),
			Handler: router,
		},
	}

	s.registerRoutes()

	return s
}

func (s *Server) registerRoutes() {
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
