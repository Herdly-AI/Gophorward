package notify

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/slack-go/slack"
)

type Level string

const (
	LevelInfo  Level = "info"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

type Notifier interface {
	OpenTask(ctx context.Context, taskID, title string) (TaskHandle, error)
	Close()
}

type TaskHandle interface {
	UpdateStatus(ctx context.Context, level Level, summary string, fields map[string]string) error
	ThreadMessage(ctx context.Context, level Level, message string) error
}

type SlackNotifier struct {
	client    *slack.Client
	channelID string
	logger    *slog.Logger
}

func NewSlack(botToken, channelID string, logger *slog.Logger) Notifier {
	if botToken == "" || channelID == "" {
		return &noopNotifier{}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &SlackNotifier{
		client:    slack.New(botToken),
		channelID: channelID,
		logger:    logger,
	}
}

func (s *SlackNotifier) Close() {}

func (s *SlackNotifier) OpenTask(ctx context.Context, taskID, title string) (TaskHandle, error) {
	blocks := buildParentBlocks(LevelInfo, title, "Initializing…", map[string]string{
		"task_id": taskID,
	})

	_, ts, err := s.client.PostMessageContext(ctx, s.channelID,
		slack.MsgOptionBlocks(blocks...),
		slack.MsgOptionAsUser(false),
	)
	if err != nil {
		return nil, fmt.Errorf("post parent message: %w", err)
	}

	return &slackTaskHandle{
		client:    s.client,
		channelID: s.channelID,
		ts:        ts,
		taskID:    taskID,
		logger:    s.logger,
	}, nil
}

type slackTaskHandle struct {
	client    *slack.Client
	channelID string
	ts        string
	taskID    string
	logger    *slog.Logger
}

func (h *slackTaskHandle) UpdateStatus(ctx context.Context, level Level, summary string, fields map[string]string) error {
	if fields == nil {
		fields = map[string]string{}
	}
	fields["task_id"] = h.taskID

	blocks := buildParentBlocks(level, "Gophorward Task", summary, fields)

	_, _, _, err := h.client.UpdateMessageContext(ctx, h.channelID, h.ts,
		slack.MsgOptionBlocks(blocks...),
	)
	if err != nil {
		h.logger.Error("slack update failed",
			slog.String("task_id", h.taskID),
			slog.String("error", err.Error()),
		)
		return fmt.Errorf("update message: %w", err)
	}
	return nil
}

func (h *slackTaskHandle) ThreadMessage(ctx context.Context, level Level, message string) error {
	emoji := emojiFor(level)
	_, _, err := h.client.PostMessageContext(ctx, h.channelID,
		slack.MsgOptionText(fmt.Sprintf("%s %s", emoji, message), false),
		slack.MsgOptionTS(h.ts),
	)
	if err != nil {
		h.logger.Error("slack thread reply failed",
			slog.String("task_id", h.taskID),
			slog.String("error", err.Error()),
		)
		return fmt.Errorf("thread reply: %w", err)
	}
	return nil
}

type noopNotifier struct{}

func (*noopNotifier) OpenTask(_ context.Context, taskID, _ string) (TaskHandle, error) {
	return &noopHandle{taskID: taskID}, nil
}
func (*noopNotifier) Close() {}

type noopHandle struct{ taskID string }

func (*noopHandle) UpdateStatus(_ context.Context, _ Level, _ string, _ map[string]string) error {
	return nil
}
func (*noopHandle) ThreadMessage(_ context.Context, _ Level, _ string) error {
	return nil
}
