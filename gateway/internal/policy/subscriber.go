package policy

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/redis/go-redis/v9"
)

type updateMessage struct {
	Type     string `json:"type"`
	TenantID string `json:"tenant_id"`
}

// WatchUpdates listens for control-plane policy changes and drops stale cache entries.
func WatchUpdates(ctx context.Context, rdb *redis.Client, channel string, store *Store, log *slog.Logger) {
	sub := rdb.Subscribe(ctx, channel)
	defer func() { _ = sub.Close() }()

	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var update updateMessage
			if err := json.Unmarshal([]byte(msg.Payload), &update); err != nil {
				log.Warn("ignoring malformed policy update", "payload", msg.Payload, "err", err)
				store.InvalidateAll()
				continue
			}
			if update.TenantID == "" {
				store.InvalidateAll()
			} else {
				store.InvalidateTenant(update.TenantID)
			}
			log.Info("policy cache invalidated", "type", update.Type, "tenant_id", update.TenantID)
		}
	}
}
