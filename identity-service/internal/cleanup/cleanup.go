package cleanup

import (
	"context"
	"log/slog"
	"time"

	"github.com/game-alerts/identity-service/internal/service"
)

// Run периодически удаляет протухшие state незавершённых входов и истёкшие
// refresh-токены, пока не отменён ctx.
func Run(ctx context.Context, auth *service.AuthService, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			states, tokens, err := auth.CleanupExpired(ctx)
			if err != nil {
				log.Error("cleanup failed", "err", err)
				continue
			}
			if states > 0 || tokens > 0 {
				log.Info("cleanup", "oauth_states", states, "refresh_tokens", tokens)
			}
		}
	}
}
