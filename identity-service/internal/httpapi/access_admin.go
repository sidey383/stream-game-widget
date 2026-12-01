package httpapi

import (
	"context"
	"net/http"

	"github.com/game-alerts/identity-service/api"
)

// Обработчики /admin/*: доступны только по Bearer-токену пользователя с
// правом identity.admin. Вся логика — в access.go, здесь только раскладка
// результата по сгенерированным типам этого пространства имён.
//
// 401/403 сюда не доходят: их отдаёт политика авторизации до обработчика.

func (s *Server) AdminListGroups(ctx context.Context, _ api.AdminListGroupsRequestObject) (api.AdminListGroupsResponseObject, error) {
	groups, accessErr := s.listGroups(ctx)
	if accessErr != nil {
		return api.AdminListGroups500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.AdminListGroups200JSONResponse(groups), nil
}

func (s *Server) AdminCreateGroup(ctx context.Context, request api.AdminCreateGroupRequestObject) (api.AdminCreateGroupResponseObject, error) {
	group, accessErr := s.createGroup(ctx, request.Body)
	if accessErr != nil {
		switch accessErr.status {
		case http.StatusBadRequest:
			return api.AdminCreateGroup400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(accessErr.body())}, nil
		case http.StatusConflict:
			return api.AdminCreateGroup409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse(accessErr.body())}, nil
		}
		return api.AdminCreateGroup500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.AdminCreateGroup201JSONResponse{GroupCreatedJSONResponse: group}, nil
}

func (s *Server) AdminDeleteGroup(ctx context.Context, request api.AdminDeleteGroupRequestObject) (api.AdminDeleteGroupResponseObject, error) {
	if accessErr := s.deleteGroup(ctx, request.GroupName); accessErr != nil {
		switch accessErr.status {
		case http.StatusNotFound:
			return api.AdminDeleteGroup404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		case http.StatusConflict:
			return api.AdminDeleteGroup409JSONResponse{ConflictJSONResponse: api.ConflictJSONResponse(accessErr.body())}, nil
		}
		return api.AdminDeleteGroup500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.AdminDeleteGroup200JSONResponse{DeletedJSONResponse: api.DeletedJSONResponse{Status: "ok"}}, nil
}

func (s *Server) AdminSetGroupPermissions(ctx context.Context, request api.AdminSetGroupPermissionsRequestObject) (api.AdminSetGroupPermissionsResponseObject, error) {
	group, accessErr := s.setGroupPermissions(ctx, request.GroupName, request.Body)
	if accessErr != nil {
		switch accessErr.status {
		case http.StatusBadRequest:
			return api.AdminSetGroupPermissions400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(accessErr.body())}, nil
		case http.StatusNotFound:
			return api.AdminSetGroupPermissions404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		}
		return api.AdminSetGroupPermissions500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.AdminSetGroupPermissions200JSONResponse{GroupItemJSONResponse: group}, nil
}

func (s *Server) AdminGetUserAccess(ctx context.Context, request api.AdminGetUserAccessRequestObject) (api.AdminGetUserAccessResponseObject, error) {
	access, accessErr := s.getUserAccess(ctx, request.UserId)
	if accessErr != nil {
		if accessErr.status == http.StatusNotFound {
			return api.AdminGetUserAccess404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		}
		return api.AdminGetUserAccess500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.AdminGetUserAccess200JSONResponse{UserAccessResultJSONResponse: access}, nil
}

func (s *Server) AdminSetUserGroups(ctx context.Context, request api.AdminSetUserGroupsRequestObject) (api.AdminSetUserGroupsResponseObject, error) {
	access, accessErr := s.setUserGroups(ctx, request.UserId, request.Body)
	if accessErr != nil {
		switch accessErr.status {
		case http.StatusBadRequest:
			return api.AdminSetUserGroups400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(accessErr.body())}, nil
		case http.StatusNotFound:
			return api.AdminSetUserGroups404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(accessErr.body())}, nil
		}
		return api.AdminSetUserGroups500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(accessErr.body())}, nil
	}
	return api.AdminSetUserGroups200JSONResponse{UserAccessResultJSONResponse: access}, nil
}
