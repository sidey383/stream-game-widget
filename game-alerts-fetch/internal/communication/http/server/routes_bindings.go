package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/game-alerts/external-trigger/internal/database"
	"github.com/game-alerts/external-trigger/internal/model"
)

// StreamerPathInput описывает путь с идентификатором стримера (канала Twitch).
type StreamerPathInput struct {
	StreamerID string `path:"streamerId"`
}

// BindingPathInput описывает путь с идентификатором биндинга.
type BindingPathInput struct {
	BindingID string `path:"bindingId"`
}

// BindingListResponse — ответ на запрос списка биндингов стримера.
type BindingListResponse struct {
	Body struct {
		Bindings []model.Binding `json:"bindings"`
	}
}

// BindingResponse — ответ, содержащий один биндинг.
type BindingResponse struct {
	Body model.Binding
}

// BindingRequest — тело запроса создания/редактирования биндинга.
// Форма совпадает с моделью, возвращаемой в GET, кроме поля ID: оно
// игнорируется при создании и берётся из пути при редактировании.
type BindingRequest struct {
	Body model.Binding
}

// RewardListResponse — ответ на запрос списка наград канала.
type RewardListResponse struct {
	Body struct {
		Rewards []model.Reward `json:"rewards"`
	}
}

// registerBindingRoutes регистрирует пользовательские эндпоинты управления
// биндингами (событие Twitch → целевое событие модуля) и просмотра наград
// канала. Пока поддерживаются только twitch_reward биндинги: donation_alerts
// не привязан к streamerId в текущей модели авторизации.
func (s *Server) registerBindingRoutes() {
	huma.Register(s.api, huma.Operation{
		OperationID: "list-streamer-bindings",
		Method:      http.MethodGet,
		Path:        apiPrefix + "/streamers/{streamerId}/bindings",
		Summary:     "Список биндингов стримера",
	}, func(ctx context.Context, input *StreamerPathInput) (*BindingListResponse, error) {
		mappings, err := s.repo.FindTwitchRewardMappingsByChannel(ctx, input.StreamerID)
		if err != nil {
			s.log.Error("failed to list bindings", "streamer_id", input.StreamerID, "error", err)
			return nil, huma.Error500InternalServerError("failed to list bindings", err)
		}

		resp := &BindingListResponse{}
		resp.Body.Bindings = make([]model.Binding, 0, len(mappings))
		for _, mapping := range mappings {
			binding, err := mapping.ToModel()
			if err != nil {
				s.log.Error("failed to convert binding", "streamer_id", input.StreamerID, "error", err)
				return nil, huma.Error500InternalServerError("failed to convert binding", err)
			}
			resp.Body.Bindings = append(resp.Body.Bindings, *binding)
		}
		return resp, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "create-streamer-binding",
		Method:      http.MethodPost,
		Path:        apiPrefix + "/streamers/{streamerId}/bindings",
		Summary:     "Создать биндинг",
	}, func(ctx context.Context, input *struct {
		StreamerPathInput
		Body model.Binding
	}) (*BindingResponse, error) {
		if err := s.validateBindingTarget(ctx, input.Body.Target); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}

		mapping, err := database.EventMappingFromModel(&input.Body)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid binding", err)
		}

		if err := s.repo.CreateEventMapping(ctx, mapping); err != nil {
			s.log.Error("failed to create binding", "streamer_id", input.StreamerID, "error", err)
			return nil, huma.Error500InternalServerError("failed to create binding", err)
		}

		binding, err := mapping.ToModel()
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to convert binding", err)
		}

		resp := &BindingResponse{}
		resp.Body = *binding
		return resp, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "update-binding",
		Method:      http.MethodPatch,
		Path:        apiPrefix + "/bindings/{bindingId}",
		Summary:     "Отредактировать биндинг",
	}, func(ctx context.Context, input *struct {
		BindingPathInput
		Body model.Binding
	}) (*BindingResponse, error) {
		id, err := bson.ObjectIDFromHex(input.BindingID)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid binding id", err)
		}

		if err := s.validateBindingTarget(ctx, input.Body.Target); err != nil {
			return nil, huma.Error422UnprocessableEntity(err.Error())
		}

		mapping, err := database.EventMappingFromModel(&input.Body)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid binding", err)
		}

		if err := s.repo.UpdateEventMapping(ctx, id, mapping); err != nil {
			if errors.Is(err, database.ErrEventMappingNotFound) {
				return nil, huma.Error404NotFound("binding not found")
			}
			s.log.Error("failed to update binding", "binding_id", input.BindingID, "error", err)
			return nil, huma.Error500InternalServerError("failed to update binding", err)
		}

		mapping.ID = id
		binding, err := mapping.ToModel()
		if err != nil {
			return nil, huma.Error500InternalServerError("failed to convert binding", err)
		}

		resp := &BindingResponse{}
		resp.Body = *binding
		return resp, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "delete-binding",
		Method:      http.MethodDelete,
		Path:        apiPrefix + "/bindings/{bindingId}",
		Summary:     "Удалить биндинг",
	}, func(ctx context.Context, input *BindingPathInput) (*struct{}, error) {
		id, err := bson.ObjectIDFromHex(input.BindingID)
		if err != nil {
			return nil, huma.Error400BadRequest("invalid binding id", err)
		}

		if err := s.repo.DeleteEventMapping(ctx, id); err != nil {
			s.log.Error("failed to delete binding", "binding_id", input.BindingID, "error", err)
			return nil, huma.Error500InternalServerError("failed to delete binding", err)
		}

		return nil, nil
	})

	huma.Register(s.api, huma.Operation{
		OperationID: "list-streamer-channel-rewards",
		Method:      http.MethodGet,
		Path:        apiPrefix + "/streamers/{streamerId}/rewards",
		Summary:     "Список наград канала Twitch стримера",
	}, func(ctx context.Context, input *StreamerPathInput) (*RewardListResponse, error) {
		rewards, err := s.subscriptionProvider.GetChannelRewards(ctx, input.StreamerID)
		if err != nil {
			s.log.Error("failed to list channel rewards", "streamer_id", input.StreamerID, "error", err)
			return nil, huma.Error502BadGateway("failed to list channel rewards", err)
		}

		resp := &RewardListResponse{}
		resp.Body.Rewards = rewards
		return resp, nil
	})
}

// validateBindingTarget проверяет target биндинга против актуальной модели
// событий, полученной от сервиса игровой логики. module_instance_id не
// валидируется — конкретные инстансы модуля этому сервису неизвестны.
func (s *Server) validateBindingTarget(ctx context.Context, target model.Target) error {
	schema, err := s.moduleClient.GetEventSchema(ctx)
	if err != nil {
		return err
	}

	return model.ValidateTarget(schema, target)
}
