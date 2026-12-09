package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/kobeyoung81/nanosec/nanoportal/server/internal/repository"
)

// StartAvatarSweeper runs the portrait sweep on a timer. It is a janitor, not a
// feature: the manual endpoint stays the source of truth, and interval 0 turns
// the timer off (the deployment's default is a day).
func StartAvatarSweeper(ctx context.Context, repo repository.Repository, st PortalStore, interval time.Duration) {
	if interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				result, err := sweepAvatars(ctx, repo, st)
				if err != nil {
					slog.Warn("avatar sweep failed", "error", err)
					continue
				}
				slog.Info("avatar sweep", "removed", result["removed"], "kept", result["kept"])
			}
		}
	}()
}
