package slackbot

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

func (c *Consumer) handleSlashCommand(ctx context.Context, evt socketmode.Event, cmd slack.SlashCommand) {
	c.socket.Ack(*evt.Request)

	parts := strings.Fields(cmd.Text)
	subcommand := ""
	if len(parts) > 0 {
		subcommand = strings.ToLower(parts[0])
	}

	switch subcommand {
	case "start":
		prompt := strings.TrimSpace(strings.TrimPrefix(cmd.Text, parts[0]))
		c.cmdStart(ctx, cmd, prompt)
	case "status":
		if len(parts) < 2 {
			c.respondEphemeral(ctx, cmd,
				"Usage: `/gophorward status <task_id>`")
			return
		}
		c.cmdStatus(ctx, cmd, parts[1])
	case "cancel":
		if len(parts) < 2 {
			c.respondEphemeral(ctx, cmd,
				"Usage: `/gophorward cancel <task_id>`")
			return
		}
		c.cmdCancel(ctx, cmd, parts[1])
	default:
		c.respondEphemeral(ctx, cmd,
			"Unknown subcommand. Try `start <prompt>`, `status <task_id>`, or `cancel <task_id>`.")
	}
}

func (c *Consumer) cmdStart(ctx context.Context, cmd slack.SlashCommand, prompt string) {
	if prompt == "" {
		c.respondEphemeral(ctx, cmd,
			"Usage: `/gophorward start <prompt>`")
		return
	}

	id, err := c.registry.Start(prompt, c.logger)
	if err != nil {
		c.respondEphemeral(ctx, cmd,
			fmt.Sprintf("Failed to start: `%s`", err.Error()))
		return
	}
	_, _, err = c.api.PostMessageContext(ctx, cmd.ChannelID,
		slack.MsgOptionText(
			fmt.Sprintf(":rocket: <@%s> started task `%s`", cmd.UserID, id),
			false),
	)
	if err != nil {
		c.logger.Error("post start message",
			slog.String("error", err.Error()))
	}
}

func (c *Consumer) cmdStatus(ctx context.Context, cmd slack.SlashCommand, taskID string) {
	a, err := c.registry.Get(taskID)
	if err != nil {
		c.respondEphemeral(ctx, cmd,
			fmt.Sprintf("Task `%s` not found.", taskID))
		return
	}
	snap := a.State()
	msg := fmt.Sprintf(
		"*Task* `%s`\n*Status:* `%s`\n*Prompt:* %s",
		snap.ID, snap.Status, snap.Prompt,
	)
	c.respondEphemeral(ctx, cmd, msg)
}

func (c *Consumer) cmdCancel(ctx context.Context, cmd slack.SlashCommand, taskID string) {
	if err := c.registry.Cancel(taskID); err != nil {
		c.respondEphemeral(ctx, cmd,
			fmt.Sprintf("Cancel failed: `%s`", err.Error()))
		return
	}
	c.respondEphemeral(ctx, cmd,
		fmt.Sprintf(":octagonal_sign: Cancelled task `%s`.", taskID))
}

func (c *Consumer) respondEphemeral(ctx context.Context, cmd slack.SlashCommand, text string) {
	_, err := c.api.PostEphemeralContext(ctx, cmd.ChannelID, cmd.UserID,
		slack.MsgOptionText(text, false))
	if err != nil {
		c.logger.Error("post ephemeral",
			slog.String("error", err.Error()))
	}
}
