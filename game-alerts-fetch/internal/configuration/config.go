package configuration

import (
	"fmt"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	HTTP     HTTPConfig     `yaml:"http"`
	Kafka    KafkaConfig    `yaml:"kafka"`
	Database DatabaseConfig `yaml:"database"`
	Logging  LoggingConfig  `yaml:"logging"`
	Module   ModuleConfig   `yaml:"module"`
	Twitch   TwitchConfig   `yaml:"twitch"`
}

// TwitchConfig — доступ к API Twitch и параметры EventSub-вебхука.
//
// WebhookURL — публичный адрес нашего обработчика уведомлений: он уходит в
// Twitch при создании подписки, поэтому должен быть доступен снаружи и
// совпадать с путём, на котором сервис слушает.
//
// WebhookSecret подписывает уведомления: Twitch считает от него HMAC, а
// обработчик сверяет подпись. Пустой секрет означал бы, что подделать
// уведомление о погашении награды может кто угодно, поэтому он обязателен —
// см. проверку в service.NewSubscriptionProvider.
type TwitchConfig struct {
	ClientID      string `yaml:"client_id" env:"TWITCH_CLIENT_ID"`
	ClientSecret  string `yaml:"client_secret" env:"TWITCH_CLIENT_SECRET"`
	WebhookURL    string `yaml:"webhook_url" env:"TWITCH_WEBHOOK_URL"`
	WebhookSecret string `yaml:"webhook_secret" env:"TWITCH_WEBHOOK_SECRET"`
}

type HTTPConfig struct {
	Host string `yaml:"host" env:"HTTP_HOST" env-default:"0.0.0.0"`
	Port int    `yaml:"port" env:"HTTP_PORT" env-default:"8080"`
}

type KafkaConfig struct {
	Brokers []string `yaml:"brokers" env:"KAFKA_BROKERS" env-separator:","`
	GroupID string   `yaml:"group_id" env:"KAFKA_GROUP_ID"`
}

type DatabaseConfig struct {
	URI  string `yaml:"uri" env:"DATABASE_URI"`
	Name string `yaml:"name" env:"DATABASE_NAME" env-default:"game_alerts"`
}

type LoggingConfig struct {
	Level  string `yaml:"level" env:"LOG_LEVEL" env-default:"info"`
	Format string `yaml:"format" env:"LOG_FORMAT" env-default:"json"`
}

type ModuleConfig struct {
	BaseURL         string `yaml:"base_url" env:"MODULE_BASE_URL"`
	EventSchemaPath string `yaml:"event_schema_path" env:"MODULE_EVENT_SCHEMA_PATH" env-default:"/event-schema"`
}

func Load(path string) (*Config, error) {
	var cfg Config

	if path != "" {
		if err := cleanenv.ReadConfig(path, &cfg); err != nil {
			return nil, fmt.Errorf("read config file: %w", err)
		}
	} else {
		if err := cleanenv.ReadEnv(&cfg); err != nil {
			return nil, fmt.Errorf("read config env: %w", err)
		}
	}

	return &cfg, nil
}
