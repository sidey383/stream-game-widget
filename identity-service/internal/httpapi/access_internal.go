package httpapi

import (
	"context"
	"net/http"

	"github.com/game-alerts/identity-service/api"
)

// Обработчики /internal/*: доступны только по X-Internal-Token. Зеркалят
// /admin/* по составу и схемам, но не по авторизации — за ними стоит сервис
// платформы, а не человек, поэтому 403 здесь не бывает: секрет либо верный,
// либо нет.
//
// Именно этим путём бутстрапится первый администратор: внутренний токен не
// зависит от прав и поэтому может выдать identity.admin до того, как он у
// кого-либо появился.

func (s *Server) ListGroups(ctx context.Context, _ api.ListGroupsRequestObject) (api.ListGroupsResponseObject, error) {
	groups, accessErr := s.listGroups(ctx)
	if accessErr != nil {
		return api.ListGroups500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.ListGroups200JSONResponse(groups), nil
}

func (s *Server) CreateGroup(ctx context.Context, request api.CreateGroupRequestObject) (api.CreateGroupResponseObject, error) {
	group, accessErr := s.createGroup(ctx, request.Body)
	if accessErr != nil {
		switch accessErr.status {
		case http.StatusBadRequest:
			return api.CreateGroup400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(accessErr.body())}, nil
		case http.StatusConflict:
			return api.CreateGroup409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse(accessErr.body())}, nil
		}
		return api.CreateGroup500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.CreateGroup201JSONResponse{GroupCreatedJSONResponse: group}, nil
}

func (s *Server) DeleteGroup(ctx context.Context, request api.DeleteGroupRequestObject) (api.DeleteGroupResponseObject, error) {
	if accessErr := s.deleteGroup(ctx, request.GroupName); accessErr != nil {
		switch accessErr.status {
		case http.StatusNotFound:
			return api.DeleteGroup404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		case http.StatusConflict:
			return api.DeleteGroup409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse(accessErr.body())}, nil
		}
		return api.DeleteGroup500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.DeleteGroup200JSONResponse{DeletedJSONResponse: api.DeletedJSONResponse{Status: "ok"}}, nil
}

func (s *Server) SetGroupPermissions(ctx context.Context, request api.SetGroupPermissionsRequestObject) (api.SetGroupPermissionsResponseObject, error) {
	group, accessErr := s.setGroupPermissions(ctx, request.GroupName, request.Body)
	if accessErr != nil {
		switch accessErr.status {
		case http.StatusBadRequest:
			return api.SetGroupPermissions400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(accessErr.body())}, nil
		case http.StatusNotFound:
			return api.SetGroupPermissions404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		}
		return api.SetGroupPermissions500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.SetGroupPermissions200JSONResponse{GroupItemJSONResponse: group}, nil
}

func (s *Server) GetUserAccess(ctx context.Context, request api.GetUserAccessRequestObject) (api.GetUserAccessResponseObject, error) {
	access, accessErr := s.getUserAccess(ctx, request.UserId)
	if accessErr != nil {
		if accessErr.status == http.StatusNotFound {
			return api.GetUserAccess404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		}
		return api.GetUserAccess500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.GetUserAccess200JSONResponse{UserAccessResultJSONResponse: access}, nil
}

func (s *Server) SetUserGroups(ctx context.Context, request api.SetUserGroupsRequestObject) (api.SetUserGroupsResponseObject, error) {
	access, accessErr := s.setUserGroups(ctx, request.UserId, request.Body)
	if accessErr != nil {
		switch accessErr.status {
		case http.StatusBadRequest:
			return api.SetUserGroups400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(accessErr.body())}, nil
		case http.StatusNotFound:
			return api.SetUserGroups404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		}
		return api.SetUserGroups500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.SetUserGroups200JSONResponse{UserAccessResultJSONResponse: access}, nil
}
