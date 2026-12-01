package module

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/game-alerts/external-trigger/internal/configuration"
)

type Client struct {
	log             *slog.Logger
	baseURL         string
	eventSchemaPath string
	httpClient      *http.Client
}

func NewClient(log *slog.Logger, cfg configuration.ModuleConfig, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{
		log:             log,
		baseURL:         cfg.BaseURL,
		eventSchemaPath: cfg.EventSchemaPath,
		httpClient:      httpClient,
	}
}

func (c *Client) GetEventSchema(ctx context.Context) (*EventSchema, error) {
	url := c.baseURL + c.eventSchemaPath

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		c.log.Error("failed to build event schema request", slog.String("url", url), slog.Any("error", err))
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	c.log.Info("requesting event schema", slog.String("url", url))

	resp, err := c.httpClient.Do(req)
	if err != nil {
		c.log.Error("failed to request event schema", slog.String("url", url), slog.Any("error", err))
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		c.log.Error("unexpected event schema response status",
			slog.String("url", url),
			slog.Int("status_code", resp.StatusCode),
		)
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	var schema EventSchema
	if err := json.NewDecoder(resp.Body).Decode(&schema); err != nil {
		c.log.Error("failed to decode event schema response", slog.String("url", url), slog.Any("error", err))
		return nil, fmt.Errorf("decode response: %w", err)
	}

	c.log.Info("event schema received", slog.Int("modules_count", len(schema.Modules)))

	return &schema, nil
}
