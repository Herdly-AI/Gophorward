package slackbot

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"
)

func (c *Consumer) handleEventsAPI(ctx context.Context, evt socketmode.Event, api slackevents.EventsAPIEvent) {
	c.socket.Ack(*evt.Request)

	if api.Type != slackevents.CallbackEvent {
		return
	}
	if mention, ok := api.InnerEvent.Data.(*slackevents.AppMentionEvent); ok {
		c.handleMention(ctx, mention)
	}
}

func (c *Consumer) handleMention(ctx context.Context, m *slackevents.AppMentionEvent) {
	text := strings.TrimSpace(stripMention(m.Text))
	parts := strings.Fields(text)

	if len(parts) == 0 {
		c.replyInThread(ctx, m, "Try `@Gophorward status <task_id>`.")
		return
	}

	switch strings.ToLower(parts[0]) {
	case "status":
		if len(parts) < 2 {
			c.replyInThread(ctx, m, "Usage: `@Gophorward status <task_id>`")
			return
		}
		a, err := c.registry.Get(parts[1])
		if err != nil {
			c.replyInThread(ctx, m,
				fmt.Sprintf("Task `%s` not found.", parts[1]))
			return
		}
		snap := a.State()
		c.replyInThread(ctx, m, fmt.Sprintf(
			"`%s` is `%s`",
			snap.ID, snap.Status,
		))
	default:
		c.replyInThread(ctx, m, "Try `status <task_id>`.")
	}
}

func (c *Consumer) replyInThread(ctx context.Context, m *slackevents.AppMentionEvent, text string) {
	_, _, err := c.api.PostMessageContext(ctx, m.Channel,
		slack.MsgOptionText(text, false),
		slack.MsgOptionTS(m.ThreadTimeStamp),
	)
	if err != nil {
		c.logger.Error("reply in thread",
			slog.String("error", err.Error()))
	}
}

func stripMention(text string) string {
	if !strings.HasPrefix(text, "<@") {
		return text
	}
	end := strings.Index(text, ">")
	if end == -1 {
		return text
	}
	return text[end+1:]
}
