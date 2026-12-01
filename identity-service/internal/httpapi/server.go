package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/api"
	"github.com/game-alerts/identity-service/internal/metrics"
	"github.com/game-alerts/identity-service/internal/middleware"
	"github.com/game-alerts/identity-service/internal/repository"
	"github.com/game-alerts/identity-service/internal/service"
)

// Server реализует api.StrictServerInterface.
type Server struct {
	db       *pgxpool.Pool
	auth     *service.AuthService
	identity *service.IdentityService
	access   *service.AccessService
	log      *slog.Logger

	siteBaseURL      string
	loginSuccessPath string
}

type ServerDeps struct {
	DB               *pgxpool.Pool
	Auth             *service.AuthService
	Identity         *service.IdentityService
	Access           *service.AccessService
	SiteBaseURL      string
	LoginSuccessPath string
	Log              *slog.Logger
}

func NewServer(deps ServerDeps) *Server {
	return &Server{
		db:               deps.DB,
		auth:             deps.Auth,
		identity:         deps.Identity,
		access:           deps.Access,
		log:              deps.Log,
		siteBaseURL:      strings.TrimSuffix(deps.SiteBaseURL, "/"),
		loginSuccessPath: deps.LoginSuccessPath,
	}
}

func errorResponse(message string) api.Error {
	return api.Error{Error: message}
}

func stringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// HandleHealth обслуживает GET /health вне сгенерированного API: это проба
// живости, а не часть контракта.
func (s *Server) HandleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	resp := struct {
		Status string `json:"status"`
		DB     bool   `json:"db"`
	}{Status: "ok", DB: true}
	status := http.StatusOK
	if s.db.Ping(ctx) != nil {
		resp.Status = "degraded"
		resp.DB = false
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) StartTwitchLogin(ctx context.Context, request api.StartTwitchLoginRequestObject) (api.StartTwitchLoginResponseObject, error) {
	authorizeURL, err := s.auth.StartTwitchLogin(ctx, stringValue(request.Params.ReturnTo))
	if err != nil {
		if errors.Is(err, service.ErrInvalidReturnTo) {
			return api.StartTwitchLogin400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(errorResponse("return_to must be a path starting with /"))}, nil
		}
		s.log.Error("start twitch login failed", "err", err)
		return api.StartTwitchLogin500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	return api.StartTwitchLogin302Response{
		Headers: api.StartTwitchLogin302ResponseHeaders{Location: authorizeURL},
	}, nil
}

// CompleteTwitchLogin всегда отвечает редиректом на сайт — и при успехе, и
// при отказе. Сюда приходит браузер пользователя, а не API-клиент: показать
// ему JSON с ошибкой означало бы оставить его на пустой странице вместо
// страницы входа.
func (s *Server) CompleteTwitchLogin(ctx context.Context, request api.CompleteTwitchLoginRequestObject) (api.CompleteTwitchLoginResponseObject, error) {
	code := stringValue(request.Params.Code)
	if request.Params.Error != nil {
		// Пользователь отказал в доступе на стороне Twitch. Кода нет, но
		// state всё равно нужно погасить, поэтому вызов не пропускается.
		code = ""
	}

	session, err := s.auth.CompleteTwitchLogin(ctx, code, request.Params.State)
	if err != nil {
		return s.redirectWithError(err), nil
	}

	metrics.LoginAttempts.WithLabelValues("success").Inc()
	s.log.Info("twitch login completed", "new_user", session.IsNewUser)

	return s.redirect(session.ReturnTo, url.Values{
		"access_token":  {session.AccessToken},
		"refresh_token": {session.RefreshToken},
		"expires_in":    {strconv.Itoa(session.ExpiresIn)},
	}), nil
}

func (s *Server) Refresh(ctx context.Context, request api.RefreshRequestObject) (api.RefreshResponseObject, error) {
	if request.Body == nil || request.Body.RefreshToken == "" {
		return api.Refresh400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(errorResponse("invalid request body"))}, nil
	}

	token, err := s.auth.Refresh(ctx, request.Body.RefreshToken)
	if err != nil {
		if errors.Is(err, service.ErrInvalidRefreshToken) {
			return api.Refresh401JSONResponse(errorResponse("invalid or expired refresh token")), nil
		}
		s.log.Error("refresh failed", "err", err)
		return api.Refresh500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	return api.Refresh200JSONResponse{AccessToken: token.Token, ExpiresIn: token.ExpiresIn}, nil
}

func (s *Server) Logout(ctx context.Context, request api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	if request.Body == nil || request.Body.RefreshToken == "" {
		return api.Logout400JSONResponse{BadRequestJSONResponse: api.BadRequestJSONResponse(errorResponse("invalid request body"))}, nil
	}

	if err := s.auth.Logout(ctx, request.Body.RefreshToken); err != nil {
		s.log.Error("logout failed", "err", err)
		return api.Logout500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	return api.Logout200JSONResponse{Status: "ok"}, nil
}

func (s *Server) Me(ctx context.Context, _ api.MeRequestObject) (api.MeResponseObject, error) {
	userID, ok := middleware.UserIDFromContext(ctx)
	if !ok {
		return api.Me401JSONResponse{UnauthorizedJSONResponse: api.UnauthorizedJSONResponse(errorResponse("unauthorized"))}, nil
	}

	profile, err := s.auth.Me(ctx, userID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// Токен подписан нами и не истёк, но профиля уже нет: аккаунт
			// удалён после выдачи токена.
			return api.Me401JSONResponse{UnauthorizedJSONResponse: api.UnauthorizedJSONResponse(errorResponse("unauthorized"))}, nil
		}
		s.log.Error("me failed", "err", err)
		return api.Me500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	identities := make([]api.IdentityInfo, len(profile.Identities))
	for i, identity := range profile.Identities {
		identities[i] = api.IdentityInfo{
			Provider:      api.IdentityInfoProvider(identity.Provider),
			ProviderLogin: identity.ProviderLogin,
			LinkedAt:      identity.LinkedAt,
		}
	}

	return api.Me200JSONResponse{
		Id:          profile.User.ID,
		DisplayName: profile.User.DisplayName,
		CreatedAt:   profile.User.CreatedAt,
		Identities:  identities,
		Groups:      profile.Groups,
		Permissions: profile.Permissions,
	}, nil
}

func (s *Server) GetUser(ctx context.Context, request api.GetUserRequestObject) (api.GetUserResponseObject, error) {
	user, err := s.identity.GetUser(ctx, request.UserId)
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			return api.GetUser404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(errorResponse("user not found"))}, nil
		}
		s.log.Error("get user failed", "err", err)
		return api.GetUser500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	return api.GetUser200JSONResponse{
		Id:          user.ID,
		DisplayName: user.DisplayName,
		CreatedAt:   user.CreatedAt,
	}, nil
}

func (s *Server) ResolveTwitchIdentity(ctx context.Context, request api.ResolveTwitchIdentityRequestObject) (api.ResolveTwitchIdentityResponseObject, error) {
	identity, err := s.identity.ResolveTwitchIdentity(ctx, request.TwitchUserId)
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			return api.ResolveTwitchIdentity404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(errorResponse("identity not found"))}, nil
		}
		s.log.Error("resolve twitch identity failed", "err", err)
		return api.ResolveTwitchIdentity500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	return api.ResolveTwitchIdentity200JSONResponse{
		UserId:       identity.UserID,
		TwitchUserId: identity.ProviderUserID,
		TwitchLogin:  identity.ProviderLogin,
		LinkedAt:     identity.LinkedAt,
	}, nil
}

func (s *Server) GetTwitchAccessToken(ctx context.Context, request api.GetTwitchAccessTokenRequestObject) (api.GetTwitchAccessTokenResponseObject, error) {
	token, err := s.identity.TwitchAccessToken(ctx, request.UserId)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrNotFound):
			return api.GetTwitchAccessToken404JSONResponse{NotFoundJSONResponse: api.NotFoundJSONResponse(errorResponse("twitch identity not found"))}, nil
		case errors.Is(err, service.ErrReauthRequired):
			return api.GetTwitchAccessToken409JSONResponse(errorResponse("twitch re-authorization required")), nil
		}
		s.log.Error("get twitch access token failed", "err", err)
		return api.GetTwitchAccessToken500JSONResponse{InternalErrorJSONResponse: api.InternalErrorJSONResponse(errorResponse("internal error"))}, nil
	}

	return api.GetTwitchAccessToken200JSONResponse{
		AccessToken: token.AccessToken,
		ExpiresAt:   token.ExpiresAt,
		Scopes:      token.Scopes,
	}, nil
}

// redirect собирает ответ-редирект на сайт. Полезная нагрузка уходит во
// фрагменте URL: он не отправляется серверу и не попадает ни в access-логи
// фронтенда, ни в логи прокси по пути — в отличие от query-параметров, в
// которых токены пришлось бы считать скомпрометированными.
func (s *Server) redirect(path string, fragment url.Values) api.CompleteTwitchLogin302Response {
	if path == "" {
		path = s.loginSuccessPath
	}
	location := s.siteBaseURL + path
	if len(fragment) > 0 {
		location += "#" + fragment.Encode()
	}
	return api.CompleteTwitchLogin302Response{
		Headers: api.CompleteTwitchLogin302ResponseHeaders{Location: location},
	}
}

// redirectWithError переводит ошибку входа в код для фронтенда. Наружу
// уходит только код: подробности пишутся в лог, а страница входа всё равно
// показывает пользователю одно и то же — «попробуйте ещё раз».
func (s *Server) redirectWithError(err error) api.CompleteTwitchLogin302Response {
	code := "internal_error"
	switch {
	case errors.Is(err, service.ErrInvalidState):
		code = "invalid_state"
	case errors.Is(err, service.ErrAccessDenied):
		code = "access_denied"
	default:
		s.log.Error("twitch login failed", "err", err)
	}

	metrics.LoginAttempts.WithLabelValues(code).Inc()
	return s.redirect("", url.Values{"error": {code}})
}
