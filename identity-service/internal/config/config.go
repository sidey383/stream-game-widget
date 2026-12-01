package config

import (
	"log/slog"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/game-alerts/identity-service/internal/logging"
)

type Config struct {
	DBDSN string `env:"DB_DSN,required"`

	JWTPrivateKeyPath string        `env:"JWT_PRIVATE_KEY_PATH,required"`
	JWTPublicKeyPath  string        `env:"JWT_PUBLIC_KEY_PATH,required"`
	JWTAccessTTL      time.Duration `env:"JWT_ACCESS_TTL" envDefault:"15m"`
	JWTRefreshTTL     time.Duration `env:"JWT_REFRESH_TTL" envDefault:"720h"`

	TwitchClientID     string   `env:"TWITCH_CLIENT_ID,required"`
	TwitchClientSecret string   `env:"TWITCH_CLIENT_SECRET,required"`
	TwitchRedirectURL  string   `env:"TWITCH_REDIRECT_URL,required"`
	TwitchScopes       []string `env:"TWITCH_SCOPES" envSeparator:"," envDefault:"channel:read:redemptions"`

	// OAuthStateTTL ограничивает время между GET /auth/twitch и возвратом на
	// callback: state одноразовый, но не должен оставаться валидным вечно.
	OAuthStateTTL time.Duration `env:"OAUTH_STATE_TTL" envDefault:"10m"`

	// SiteBaseURL — база для редиректа после входа. return_to из запроса
	// приклеивается к ней как путь, поэтому увести токены на чужой домен
	// нельзя даже подделанной ссылкой.
	SiteBaseURL     string `env:"SITE_BASE_URL,required"`
	LoginSuccessURL string `env:"LOGIN_SUCCESS_URL" envDefault:"/"`

	// TokenEncryptionKey — 32 байта в base64: ключ AES-256-GCM, которым
	// шифруются токены Twitch перед записью в БД.
	TokenEncryptionKey string `env:"TOKEN_ENCRYPTION_KEY,required"`

	InternalToken string `env:"INTERNAL_TOKEN,required"`

	ListenAddr string `env:"LISTEN_ADDR" envDefault:":8080"`

	LogLevel  slog.Level        `env:"LOG_LEVEL" envDefault:"info"`
	LogFormat logging.LogFormat `env:"LOG_FORMAT" envDefault:"json"`
}

func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return c, err
	}
	return c, nil
}
