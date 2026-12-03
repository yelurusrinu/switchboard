package main

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"github.com/bhargava/equal-work-manager/backend/internal/store"
)

func seedDemoInbox(db *store.Store, log *slog.Logger) {
	if strings.TrimSpace(os.Getenv("SWITCHBOARD_DEMO_DATA")) != "1" {
		return
	}
	if err := db.SeedDemoInbox(context.Background()); err != nil {
		log.Warn("demo inbox data not seeded", "error", err)
	}
}
