package server

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// SubscriptionPathInput описывает путь с идентификатором стримера,
// общий для всех /internal/subscriptions/{streamerId}... эндпоинтов.
type SubscriptionPathInput struct {
	StreamerID string `path:"streamerId"`
}

// SubscriptionActionResponse — ответ на регистрацию/удаление подписок стримера.
type SubscriptionActionResponse struct {
	Body struct {
		Registered bool `json:"registered" example:"true"`
	}
}

// SubscriptionStatusResponse — ответ на запрос статуса подписок стримера.
type SubscriptionStatusResponse struct {
	Body struct {
		Registered bool `json:"registered" example:"true"`
	}
}

// registerSubscriptionRoutes регистрирует внутренние эндпоинты управления
// EventSub-подписками стримера. Пока топорно: подписка либо есть на все
// поддерживаемые источники, либо её нет — без выбора конкретных источников.
func (s *Server) registerSubscriptionRoutes() {
	huma.Register(s.api, huma.Operation{
		OperationID: "internal-register-streamer-subscriptions",
		Method:      http.MethodPost,
		Path:        internalAPIPrefix + "/subscriptions/{streamerId}",
		Summary:     "Зарегистрировать стримера (создать EventSub подписки)",
	}, func(ctx context.Context, input *SubscriptionPathInput) (*SubscriptionActionResponse, error) {
		if err := s.subscriptionProvider.CreateChannelPointsCustomRewardRedemptionSubscription(ctx, input.StreamerID); err != nil {
			s.log.Error("failed to register streamer subscriptions", subscriptionRouteLogArgs(input.StreamerID, err)...)
			return nil, huma.Error502BadGateway("failed to register subscriptions", err)
		}

		resp := &SubscriptionActionResponse{}
		resp.Body.Registered = true
		return resp, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "internal-delete-streamer-subscriptions",
		Method:      http.MethodDelete,
		Path:        internalAPIPrefix + "/subscriptions/{streamerId}",
		Summary:     "Удалить EventSub подписки стримера",
	}, func(ctx context.Context, input *SubscriptionPathInput) (*SubscriptionActionResponse, error) {
		if err := s.subscriptionProvider.DeleteChannelPointsCustomRewardRedemptionSubscription(ctx, input.StreamerID); err != nil {
			s.log.Error("failed to delete streamer subscriptions", subscriptionRouteLogArgs(input.StreamerID, err)...)
			return nil, huma.Error502BadGateway("failed to delete subscriptions", err)
		}

		resp := &SubscriptionActionResponse{}
		resp.Body.Registered = false
		return resp, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "internal-get-streamer-subscriptions-status",
		Method:      http.MethodGet,
		Path:        internalAPIPrefix + "/subscriptions/{streamerId}/status",
		Summary:     "Получить статус EventSub подписок стримера",
	}, func(ctx context.Context, input *SubscriptionPathInput) (*SubscriptionStatusResponse, error) {
		registered, err := s.subscriptionProvider.HasChannelPointsCustomRewardRedemptionSubscription(ctx, input.StreamerID)
		if err != nil {
			s.log.Error("failed to get streamer subscriptions status", subscriptionRouteLogArgs(input.StreamerID, err)...)
			return nil, huma.Error502BadGateway("failed to get subscriptions status", err)
		}

		resp := &SubscriptionStatusResponse{}
		resp.Body.Registered = registered
		return resp, nil
	})
}

func subscriptionRouteLogArgs(streamerID string, err error) []any {
	return []any{"streamer_id", streamerID, "error", err}
}
