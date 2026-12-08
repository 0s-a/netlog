package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/husam/netlog/cmd/netlogd/daemon"
	"github.com/husam/netlog/internal/collector"
	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/storage"
)

func main() {
	configPath := flag.String("config", config.DefaultPath, "path to configuration file")
	flag.Parse()

	explicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "config" {
			explicit = true
		}
	})

	cfg, err := config.LoadOrDefault(*configPath, explicit)
	if err != nil {
		slog.Error("failed to load configuration", "err", err)
		os.Exit(1)
	}

	store, err := storage.OpenWrite(cfg.Storage.DBPath)
	if err != nil {
		slog.Error("failed to open storage database", "err", err, "path", cfg.Storage.DBPath)
		os.Exit(1)
	}
	defer store.Close()

	coll, err := collector.New(cfg)
	if err != nil {
		slog.Error("failed to initialize collector", "err", err)
		os.Exit(1)
	}
	defer coll.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	d := netlogd.NewDaemon(coll, store, cfg, logger)

	if err := d.Run(ctx); err != nil {
		logger.Error("daemon terminated with error", "err", err)
		os.Exit(1)
	}
}
