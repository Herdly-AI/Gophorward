package notify

import (
	"fmt"
	"sort"

	"github.com/slack-go/slack"
)

func buildParentBlocks(level Level, title, summary string, fields map[string]string) []slack.Block {
	emoji := emojiFor(level)

	header := slack.NewHeaderBlock(
		slack.NewTextBlockObject("plain_text", fmt.Sprintf("%s %s", emoji, title), false, false),
	)

	body := slack.NewSectionBlock(
		slack.NewTextBlockObject("mrkdwn", summary, false, false),
		nil, nil,
	)

	blocks := []slack.Block{header, body}

	if len(fields) > 0 {
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		fieldObjs := make([]*slack.TextBlockObject, 0, len(keys))
		for _, k := range keys {
			fieldObjs = append(fieldObjs,
				slack.NewTextBlockObject("mrkdwn",
					fmt.Sprintf("*%s*\n`%s`", k, fields[k]),
					false, false))
		}
		blocks = append(blocks, slack.NewSectionBlock(nil, fieldObjs, nil))
	}

	if level == LevelError {
		taskID := fields["task_id"]
		retryBtn := slack.NewButtonBlockElement(
			"retry_task",
			taskID,
			slack.NewTextBlockObject("plain_text", "Retry", false, false),
		)
		retryBtn.Style = slack.StylePrimary

		cancelBtn := slack.NewButtonBlockElement(
			"cancel_task",
			taskID,
			slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		)
		cancelBtn.Style = slack.StyleDanger

		blocks = append(blocks, slack.NewActionBlock("", retryBtn, cancelBtn))
	}

	blocks = append(blocks, slack.NewContextBlock("",
		slack.NewTextBlockObject("mrkdwn",
			fmt.Sprintf("Gophorward · %s", level), false, false),
	))

	return blocks
}

func emojiFor(level Level) string {
	switch level {
	case LevelInfo:
		return ":white_check_mark:"
	case LevelWarn:
		return ":warning:"
	case LevelError:
		return ":rotating_light:"
	default:
		return ":robot_face:"
	}
}
