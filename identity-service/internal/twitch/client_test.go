package twitch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// newTestClient направляет клиент на подставной Twitch.
func newTestClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	c := NewClient("client-id", "client-secret", "https://identity.example/auth/twitch/callback", []string{"channel:read:redemptions"})
	c.authorizeURL = srv.URL + "/authorize"
	c.tokenURL = srv.URL + "/token"
	c.usersURL = srv.URL + "/users"
	return c
}

func TestAuthorizeURL(t *testing.T) {
	c := newTestClient(t, http.NotFoundHandler())

	parsed, err := url.Parse(c.AuthorizeURL("state-value"))
	if err != nil {
		t.Fatalf("parse authorize url: %v", err)
	}

	q := parsed.Query()
	want := map[string]string{
		"client_id":     "client-id",
		"redirect_uri":  "https://identity.example/auth/twitch/callback",
		"response_type": "code",
		"scope":         "channel:read:redemptions",
		"state":         "state-value",
	}
	for key, value := range want {
		if got := q.Get(key); got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
}

func TestExchangeCode(t *testing.T) {
	var gotForm url.Values
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotForm = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"acc","refresh_token":"ref","expires_in":3600,"scope":["channel:read:redemptions"],"token_type":"bearer"}`))
	}))

	tokens, err := c.ExchangeCode(context.Background(), "the-code")
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}

	if gotForm.Get("grant_type") != "authorization_code" {
		t.Errorf("grant_type = %q, want authorization_code", gotForm.Get("grant_type"))
	}
	if gotForm.Get("code") != "the-code" {
		t.Errorf("code = %q, want the-code", gotForm.Get("code"))
	}
	if tokens.AccessToken != "acc" || tokens.RefreshToken != "ref" {
		t.Errorf("got tokens %+v, want acc/ref", tokens)
	}
	if remaining := time.Until(tokens.ExpiresAt); remaining < 59*time.Minute || remaining > time.Hour {
		t.Errorf("expires in %v, want about an hour", remaining)
	}
}

func TestRefreshTokensSendsRefreshGrant(t *testing.T) {
	var gotForm url.Values
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotForm = r.PostForm
		_, _ = w.Write([]byte(`{"access_token":"acc2","refresh_token":"ref2","expires_in":3600}`))
	}))

	tokens, err := c.RefreshTokens(context.Background(), "old-refresh")
	if err != nil {
		t.Fatalf("RefreshTokens: %v", err)
	}
	if gotForm.Get("grant_type") != "refresh_token" {
		t.Errorf("grant_type = %q, want refresh_token", gotForm.Get("grant_type"))
	}
	if gotForm.Get("refresh_token") != "old-refresh" {
		t.Errorf("refresh_token = %q, want old-refresh", gotForm.Get("refresh_token"))
	}
	// Twitch гасит прежний refresh-токен, поэтому новый обязан доехать до
	// вызывающего — иначе привязка потеряется на следующем обновлении.
	if tokens.RefreshToken != "ref2" {
		t.Errorf("refresh token = %q, want ref2", tokens.RefreshToken)
	}
}

// Отозванный refresh-токен должен отличаться от временного сбоя: на него
// сервис отвечает «нужен повторный вход», а не повторяет запрос.
func TestRefreshTokensRejectedIsInvalidGrant(t *testing.T) {
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":400,"message":"Invalid refresh token"}`))
	}))

	_, err := c.RefreshTokens(context.Background(), "revoked")
	if !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("got %v, want ErrInvalidGrant", err)
	}
}

func TestRefreshTokensServerErrorIsNotInvalidGrant(t *testing.T) {
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))

	_, err := c.RefreshTokens(context.Background(), "whatever")
	if err == nil {
		t.Fatal("want an error")
	}
	if errors.Is(err, ErrInvalidGrant) {
		t.Fatal("a 500 from Twitch must not be reported as a revoked grant")
	}
}

func TestCurrentUser(t *testing.T) {
	var authHeader, clientIDHeader string
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		clientIDHeader = r.Header.Get("Client-Id")
		_, _ = w.Write([]byte(`{"data":[{"id":"123456789","login":"sidey383","display_name":"Sidey383"}]}`))
	}))

	user, err := c.CurrentUser(context.Background(), "acc")
	if err != nil {
		t.Fatalf("CurrentUser: %v", err)
	}
	if authHeader != "Bearer acc" {
		t.Errorf("Authorization = %q, want Bearer acc", authHeader)
	}
	if clientIDHeader != "client-id" {
		t.Errorf("Client-Id = %q, want client-id", clientIDHeader)
	}
	if user.ID != "123456789" || user.Login != "sidey383" || user.DisplayName != "Sidey383" {
		t.Errorf("got %+v", user)
	}
}

func TestCurrentUserEmptyData(t *testing.T) {
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))

	if _, err := c.CurrentUser(context.Background(), "acc"); err == nil {
		t.Fatal("want an error on an empty data array")
	}
}
