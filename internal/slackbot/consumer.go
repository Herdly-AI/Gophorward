package slackbot

import (
	"context"
	"log/slog"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"

	"github.com/scarlett-danger/Gophorward/internal/agent"
)

type Consumer struct {
	api      *slack.Client
	socket   *socketmode.Client
	registry *agent.Registry
	logger   *slog.Logger
}

func New(botToken, appToken string, registry *agent.Registry, logger *slog.Logger) *Consumer {
	api := slack.New(botToken, slack.OptionAppLevelToken(appToken))
	socket := socketmode.New(api,
		socketmode.OptionDebug(false),
		socketmode.OptionLog(socketmodeLogger{logger}),
	)
	return &Consumer{
		api:      api,
		socket:   socket,
		registry: registry,
		logger:   logger,
	}
}

func (c *Consumer) Run(ctx context.Context) error {
	go c.dispatch(ctx)
	return c.socket.RunContext(ctx)
}

func (c *Consumer) dispatch(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case evt, ok := <-c.socket.Events:
			if !ok {
				return
			}
			go c.handle(ctx, evt)
		}
	}
}

func (c *Consumer) handle(ctx context.Context, evt socketmode.Event) {
	defer func() {
		if r := recover(); r != nil {
			c.logger.Error("slack handler panic",
				slog.Any("panic", r),
				slog.String("event_type", string(evt.Type)),
			)
		}
	}()

	switch evt.Type {
	case socketmode.EventTypeSlashCommand:
		cmd, ok := evt.Data.(slack.SlashCommand)
		if !ok {
			return
		}
		c.handleSlashCommand(ctx, evt, cmd)

	case socketmode.EventTypeEventsAPI:
		api, ok := evt.Data.(slackevents.EventsAPIEvent)
		if !ok {
			return
		}
		c.handleEventsAPI(ctx, evt, api)

	case socketmode.EventTypeInteractive:
		callback, ok := evt.Data.(slack.InteractionCallback)
		if !ok {
			return
		}
		c.handleInteraction(ctx, evt, callback)

	case socketmode.EventTypeConnecting,
		socketmode.EventTypeConnected,
		socketmode.EventTypeHello:
		c.logger.Info("slack socket event",
			slog.String("type", string(evt.Type)))

	case socketmode.EventTypeDisconnect:
		c.logger.Warn("slack socket disconnected")
	}
}

type socketmodeLogger struct{ *slog.Logger }

func (l socketmodeLogger) Output(_ int, msg string) error {
	l.Info(msg)
	return nil
}
