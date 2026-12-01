// Package twitch — тонкий клиент той части API Twitch, которая нужна
// идентификации: обмен кода на токены, их обновление и чтение профиля
// владельца токена. Ничего сверх этого сервис у Twitch не спрашивает.
package twitch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultAuthorizeURL = "https://id.twitch.tv/oauth2/authorize"
	defaultTokenURL     = "https://id.twitch.tv/oauth2/token"
	defaultUsersURL     = "https://api.twitch.tv/helix/users"
)

// ErrInvalidGrant означает, что refresh-токен больше не действует: доступ
// отозван пользователем или сброшен сменой пароля. Отличается от сетевых
// ошибок тем, что повторять запрос бессмысленно — нужен новый вход.
var ErrInvalidGrant = errors.New("twitch: invalid grant")

type Client struct {
	httpClient   *http.Client
	clientID     string
	clientSecret string
	redirectURL  string
	scopes       []string

	// Адреса Twitch — поля, а не константы: тесты подменяют их на httptest,
	// чтобы проверять разбор ответов и ошибок, не ходя в настоящий Twitch.
	authorizeURL string
	tokenURL     string
	usersURL     string
}

func NewClient(clientID, clientSecret, redirectURL string, scopes []string) *Client {
	return &Client{
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		clientID:     clientID,
		clientSecret: clientSecret,
		redirectURL:  redirectURL,
		scopes:       scopes,
		authorizeURL: defaultAuthorizeURL,
		tokenURL:     defaultTokenURL,
		usersURL:     defaultUsersURL,
	}
}

// AuthorizeURL собирает ссылку на страницу авторизации Twitch, куда
// отправляется браузер пользователя.
func (c *Client) AuthorizeURL(state string) string {
	q := url.Values{
		"client_id":     {c.clientID},
		"redirect_uri":  {c.redirectURL},
		"response_type": {"code"},
		"scope":         {strings.Join(c.scopes, " ")},
		"state":         {state},
	}
	return c.authorizeURL + "?" + q.Encode()
}

// Tokens — пара токенов Twitch со сроком жизни access-токена.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	Scopes       []string
}

// ExchangeCode меняет код авторизации на токены.
func (c *Client) ExchangeCode(ctx context.Context, code string) (*Tokens, error) {
	return c.requestTokens(ctx, url.Values{
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"code":          {code},
		"grant_type":    {"authorization_code"},
		"redirect_uri":  {c.redirectURL},
	})
}

// RefreshTokens обновляет истекающий access-токен. Twitch выдаёт при этом
// новый refresh-токен, поэтому вызывающий обязан сохранить оба.
func (c *Client) RefreshTokens(ctx context.Context, refreshToken string) (*Tokens, error) {
	return c.requestTokens(ctx, url.Values{
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

// User — профиль владельца токена в объёме, который сервис сохраняет.
type User struct {
	ID          string
	Login       string
	DisplayName string
}

// CurrentUser читает профиль владельца access-токена.
func (c *Client) CurrentUser(ctx context.Context, accessToken string) (*User, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.usersURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build users request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Client-Id", c.clientID)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call users: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read users response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("twitch users: %s: %s", resp.Status, apiMessage(body))
	}

	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			Login       string `json:"login"`
			DisplayName string `json:"display_name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode users response: %w", err)
	}
	if len(payload.Data) == 0 {
		return nil, errors.New("twitch users: empty response")
	}

	u := payload.Data[0]
	return &User{ID: u.ID, Login: u.Login, DisplayName: u.DisplayName}, nil
}

func (c *Client) requestTokens(ctx context.Context, form url.Values) (*Tokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call token endpoint: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		// 400/401 на этом эндпоинте — это отвергнутый код или отозванный
		// refresh-токен: повтор не поможет, нужен новый вход пользователя.
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("%w: %s", ErrInvalidGrant, apiMessage(body))
		}
		return nil, fmt.Errorf("twitch token: %s: %s", resp.Status, apiMessage(body))
	}

	var payload struct {
		AccessToken  string   `json:"access_token"`
		RefreshToken string   `json:"refresh_token"`
		ExpiresIn    int64    `json:"expires_in"`
		Scope        []string `json:"scope"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode token response: %w", err)
	}
	if payload.AccessToken == "" {
		return nil, errors.New("twitch token: empty access token")
	}

	return &Tokens{
		AccessToken:  payload.AccessToken,
		RefreshToken: payload.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second),
		Scopes:       payload.Scope,
	}, nil
}

// apiMessage достаёт человекочитаемую часть ошибки Twitch, не утаскивая в лог
// всё тело ответа.
func apiMessage(body []byte) string {
	var payload struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && payload.Message != "" {
		return payload.Message
	}
	return strings.TrimSpace(string(body))
}
