package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/scarlett-danger/Gophorward/internal/agent"
	"github.com/scarlett-danger/Gophorward/internal/api"
	"github.com/scarlett-danger/Gophorward/internal/llm"
	"github.com/scarlett-danger/Gophorward/internal/logging"
	"github.com/scarlett-danger/Gophorward/internal/notify"
	"github.com/scarlett-danger/Gophorward/internal/slackbot"
	"github.com/scarlett-danger/Gophorward/internal/tools"
	"github.com/scarlett-danger/Gophorward/internal/tracing"
)

func main() {
	env := getenv("APP_ENV", "dev")
	addr := getenv("ADDR", ":8080")

	logger := logging.Setup(env, slog.LevelInfo)

	notifier := notify.NewSlack(
		os.Getenv("GOPHORWARD_SLACK_BOT_TOKEN"),
		os.Getenv("GOPHORWARD_SLACK_CHANNEL_ID"),
		logger,
	)
	defer notifier.Close()

	llmClient, err := llm.NewFromEnv()
	if err != nil {
		logger.Error("llm init failed", slog.String("error", err.Error()))
		os.Exit(1)
	}

	toolRegistry := buildTools(logger)

	tracer := tracing.New(
		os.Getenv("LANGFUSE_HOST"),
		os.Getenv("LANGFUSE_PUBLIC_KEY"),
		os.Getenv("LANGFUSE_SECRET_KEY"),
		logger,
	)
	if tracer != nil {
		logger.Info("langfuse tracing enabled",
			slog.String("host", os.Getenv("LANGFUSE_HOST")))
	} else {
		logger.Info("langfuse tracing disabled (no LANGFUSE_* env vars)")
	}

	registry := agent.NewRegistry(notifier, llmClient, toolRegistry, tracer)
	server := api.NewServer(registry, logger)

	ctx, stop := signal.NotifyContext(context.Background(),
		syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if appToken := os.Getenv("GOPHORWARD_SLACK_APP_TOKEN"); appToken != "" {
		botToken := os.Getenv("GOPHORWARD_SLACK_BOT_TOKEN")
		consumer := slackbot.New(botToken, appToken, registry, logger)
		go func() {
			if err := consumer.Run(ctx); err != nil &&
				!errors.Is(err, context.Canceled) {
				logger.Error("slack consumer",
					slog.String("error", err.Error()))
			}
		}()
		logger.Info("slack consumer started (socket mode)")
	} else {
		logger.Info("slack consumer disabled (no app token)")
	}

	go func() {
		<-ctx.Done()
		logger.Info("signal received, shutting down")
		registry.Shutdown()
		server.Shutdown()

		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := tracer.Shutdown(flushCtx); err != nil {
			logger.Warn("tracer flush incomplete", slog.String("error", err.Error()))
		}
	}()

	if err := server.ListenAndServe(addr); err != nil &&
		!errors.Is(err, http.ErrServerClosed) {
		logger.Error("server failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func getenv(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

// buildTools registers tools whose required env vars are present. A
// missing TAVILY_API_KEY logs a warning and skips the search tool — the
// agent still runs, just without web search.
func buildTools(logger *slog.Logger) *tools.Registry {
	var registered []tools.Tool

	if search, err := tools.NewSearch(); err != nil {
		logger.Warn("search tool disabled", slog.String("reason", err.Error()))
	} else {
		registered = append(registered, search)
		logger.Info("search tool enabled (tavily)")
	}

	return tools.NewRegistry(registered...)
}
