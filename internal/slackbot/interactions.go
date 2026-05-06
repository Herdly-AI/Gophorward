package slackbot

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

const (
	ActionCancelTask = "cancel_task"
	ActionRetryTask  = "retry_task"
)

func (c *Consumer) handleInteraction(ctx context.Context, evt socketmode.Event, cb slack.InteractionCallback) {
	c.socket.Ack(*evt.Request)

	if cb.Type != slack.InteractionTypeBlockActions {
		return
	}

	for _, action := range cb.ActionCallback.BlockActions {
		switch action.ActionID {
		case ActionCancelTask:
			c.actionCancel(ctx, cb, action.Value)
		case ActionRetryTask:
			c.actionRetry(ctx, cb, action.Value)
		}
	}
}

func (c *Consumer) actionCancel(ctx context.Context, cb slack.InteractionCallback, taskID string) {
	if err := c.registry.Cancel(taskID); err != nil {
		c.logger.Warn("cancel via button failed",
			slog.String("task_id", taskID),
			slog.String("error", err.Error()),
		)
		return
	}
	_, _, err := c.api.PostMessageContext(ctx, cb.Channel.ID,
		slack.MsgOptionText(
			fmt.Sprintf(":octagonal_sign: <@%s> cancelled `%s`.",
				cb.User.ID, taskID),
			false),
		slack.MsgOptionTS(cb.Message.Timestamp),
	)
	if err != nil {
		c.logger.Error("post cancel audit",
			slog.String("error", err.Error()))
	}
}

func (c *Consumer) actionRetry(ctx context.Context, cb slack.InteractionCallback, taskID string) {
	a, err := c.registry.Get(taskID)
	if err != nil {
		c.logger.Warn("retry via button: original task not found",
			slog.String("task_id", taskID),
			slog.String("error", err.Error()),
		)
		return
	}
	prompt := a.State().Prompt

	id, err := c.registry.Start(prompt, c.logger)
	if err != nil {
		c.logger.Error("retry via button failed",
			slog.String("error", err.Error()))
		return
	}
	_, _, err = c.api.PostMessageContext(ctx, cb.Channel.ID,
		slack.MsgOptionText(
			fmt.Sprintf(":arrows_counterclockwise: <@%s> retried as `%s`",
				cb.User.ID, id),
			false),
		slack.MsgOptionTS(cb.Message.Timestamp),
	)
	if err != nil {
		c.logger.Error("post retry audit",
			slog.String("error", err.Error()))
	}
}
