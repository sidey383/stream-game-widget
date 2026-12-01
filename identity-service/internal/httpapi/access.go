package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/game-alerts/identity-service/api"
	"github.com/game-alerts/identity-service/internal/domain"
	"github.com/game-alerts/identity-service/internal/service"
)

// Операции над группами и правами живут под двумя префиксами — /admin/* с
// проверкой права identity.admin и /internal/* с общим секретом сервисов, —
// но делают одно и то же. Реализация здесь одна, а обработчики в
// access_admin.go и access_internal.go только раскладывают её результат по
// сгенерированным типам своего пространства имён.
//
// Решение «какой статус и с каким текстом» принимается один раз, здесь:
// разъехавшиеся ответы двух половин на одну и ту же ошибку — ровно тот сорт
// расхождений, который дублирование обычно и приносит.

// accessError — неуспешный результат операции с уже выбранным HTTP-статусом.
type accessError struct {
	status  int
	message string
}

func (e *accessError) body() api.Error { return errorResponse(e.message) }

func badRequest(message string) *accessError {
	return &accessError{status: http.StatusBadRequest, message: message}
}

func notFound(message string) *accessError {
	return &accessError{status: http.StatusNotFound, message: message}
}

func conflict(message string) *accessError {
	return &accessError{status: http.StatusConflict, message: message}
}

// internalError скрывает подробности от вызывающего: причина уже в логе.
func internalError() *accessError {
	return &accessError{status: http.StatusInternalServerError, message: "internal error"}
}

func (s *Server) listGroups(ctx context.Context) ([]api.Group, *accessError) {
	groups, err := s.access.ListGroups(ctx)
	if err != nil {
		s.log.Error("list groups failed", "err", err)
		return nil, internalError()
	}
	return groupsResponse(groups), nil
}

func (s *Server) createGroup(ctx context.Context, body *api.CreateGroupRequest) (api.GroupCreatedJSONResponse, *accessError) {
	if body == nil || body.Name == "" {
		return api.GroupCreatedJSONResponse{}, badRequest("invalid request body")
	}

	group, err := s.access.CreateGroup(ctx, body.Name, stringValue(body.Description))
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidGroupName):
			return api.GroupCreatedJSONResponse{}, badRequest("group name must match ^[a-z0-9][a-z0-9._-]{0,63}$")
		case errors.Is(err, service.ErrGroupExists):
			return api.GroupCreatedJSONResponse{}, conflict("group already exists")
		}
		s.log.Error("create group failed", "err", err)
		return api.GroupCreatedJSONResponse{}, internalError()
	}
	return api.GroupCreatedJSONResponse(groupResponse(*group)), nil
}

func (s *Server) deleteGroup(ctx context.Context, name string) *accessError {
	if err := s.access.DeleteGroup(ctx, name); err != nil {
		switch {
		case errors.Is(err, service.ErrGroupProtected):
			return conflict("group " + domain.DefaultGroup + " cannot be deleted")
		case errors.Is(err, service.ErrNotFound):
			return notFound("group not found")
		}
		s.log.Error("delete group failed", "err", err)
		return internalError()
	}
	return nil
}

func (s *Server) setGroupPermissions(ctx context.Context, name string, body *api.PermissionsRequest) (api.GroupItemJSONResponse, *accessError) {
	if body == nil {
		return api.GroupItemJSONResponse{}, badRequest("invalid request body")
	}

	group, err := s.access.SetGroupPermissions(ctx, name, body.Permissions)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidPermission):
			return api.GroupItemJSONResponse{}, badRequest("permission must be a non-empty string without whitespace")
		case errors.Is(err, service.ErrNotFound):
			return api.GroupItemJSONResponse{}, notFound("group not found")
		}
		s.log.Error("set group permissions failed", "err", err)
		return api.GroupItemJSONResponse{}, internalError()
	}
	return api.GroupItemJSONResponse(groupResponse(*group)), nil
}

func (s *Server) getUserAccess(ctx context.Context, userID uuid.UUID) (api.UserAccessResultJSONResponse, *accessError) {
	access, err := s.access.UserAccess(ctx, userID)
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			return api.UserAccessResultJSONResponse{}, notFound("user not found")
		}
		s.log.Error("get user access failed", "err", err)
		return api.UserAccessResultJSONResponse{}, internalError()
	}
	return api.UserAccessResultJSONResponse(accessResponse(*access)), nil
}

func (s *Server) setUserGroups(ctx context.Context, userID uuid.UUID, body *api.GroupsRequest) (api.UserAccessResultJSONResponse, *accessError) {
	if body == nil {
		return api.UserAccessResultJSONResponse{}, badRequest("invalid request body")
	}

	access, err := s.access.SetUserGroups(ctx, userID, body.Groups)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUnknownGroup):
			return api.UserAccessResultJSONResponse{}, notFound("one of the groups does not exist")
		case errors.Is(err, service.ErrNotFound):
			return api.UserAccessResultJSONResponse{}, notFound("user not found")
		}
		s.log.Error("set user groups failed", "err", err)
		return api.UserAccessResultJSONResponse{}, internalError()
	}
	return api.UserAccessResultJSONResponse(accessResponse(*access)), nil
}

func groupResponse(group domain.Group) api.Group {
	return api.Group{
		Name:        group.Name,
		Description: group.Description,
		Permissions: group.Permissions,
		CreatedAt:   group.CreatedAt,
	}
}

func groupsResponse(groups []domain.Group) []api.Group {
	out := make([]api.Group, len(groups))
	for i, group := range groups {
		out[i] = groupResponse(group)
	}
	return out
}

func accessResponse(access domain.Access) api.UserAccess {
	return api.UserAccess{
		UserId:      access.UserID,
		Groups:      access.Groups,
		Permissions: access.Permissions,
	}
}
