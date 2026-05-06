package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/scarlett-danger/Gophorward/internal/llm"
	"github.com/scarlett-danger/Gophorward/internal/notify"
)

const (
	maxRetries          = 3
	baseBackoff         = 500 * time.Millisecond
	toolPreviewMaxChars = 400
)

// taskFunc produces the agent's final answer for a given prompt+history.
// It receives a Slack handle so multi-step internals (tool calls, retries)
// can post progress updates as thread replies.
type taskFunc func(ctx context.Context, handle notify.TaskHandle) (string, error)

func (a *Agent) RunTask(ctx context.Context) error {
	return a.runTaskWith(ctx, a.callLLM)
}

func (a *Agent) Start(ctx context.Context) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.advance(StatusFailed)
				a.logger.Error("task panicked", slog.Any("panic", r))
			}
		}()

		if err := a.RunTask(ctx); err != nil && !isContextErr(err) {
			a.logger.Error("task failed", slog.String("error", err.Error()))
		}
	}()
}

func (a *Agent) runTaskWith(ctx context.Context, do taskFunc) error {
	handle := a.openSlackTask(ctx)

	a.tracer.StartTrace(a.id, "gophorward.task", a.prompt, "", a.id, nil)

	a.advance(StatusRunning)
	a.logger.Info("task started")

	if handle != nil {
		_ = handle.UpdateStatus(ctx, notify.LevelInfo,
			fmt.Sprintf("*Status:* `running`\n>%s", quoteLines(a.prompt)),
			nil,
		)
	}

	response, err := do(ctx, handle)
	if err != nil {
		a.advance(StatusFailed)
		a.logger.Error("task failed permanently", slog.String("error", err.Error()))
		a.tracer.EndTrace(a.id, "", err)
		if handle != nil {
			_ = handle.UpdateStatus(ctx, notify.LevelError,
				fmt.Sprintf("*Status:* `failed`\n>%s\n```%s```",
					quoteLines(a.prompt), err.Error()),
				nil,
			)
		}
		return err
	}

	a.advance(StatusComplete)
	a.logger.Info("task completed")
	a.tracer.EndTrace(a.id, response, nil)

	if handle != nil {
		_ = handle.ThreadMessage(ctx, notify.LevelInfo, response)
		_ = handle.UpdateStatus(ctx, notify.LevelInfo,
			fmt.Sprintf("*Status:* `complete`\n>%s", quoteLines(a.prompt)),
			nil,
		)
	}

	return nil
}

func (a *Agent) openSlackTask(ctx context.Context) notify.TaskHandle {
	if a.notifier == nil {
		return nil
	}
	h, err := a.notifier.OpenTask(ctx, a.id, "Gophorward Task")
	if err != nil {
		a.logger.Warn("slack open task failed", slog.String("error", err.Error()))
		return nil
	}
	return h
}

// callLLM is the agent's main loop. Each turn calls the model; if the
// model emits tool calls we execute them, append the results, and loop.
// A turn returning plain text terminates the loop.
func (a *Agent) callLLM(ctx context.Context, handle notify.TaskHandle) (string, error) {
	if a.llm == nil {
		return "", errors.New("no llm configured")
	}

	toolDefs := a.tools.Definitions()

	for turn := 1; turn <= maxTurns; turn++ {
		result, err := a.callOneTurn(ctx, handle, turn, toolDefs)
		if err != nil {
			return "", err
		}

		a.appendAssistant(result)

		if len(result.ToolCalls) == 0 {
			if result.Content == "" {
				return "", errors.New("model returned empty content with no tool calls")
			}
			return result.Content, nil
		}

		a.executeToolCalls(ctx, handle, result.ToolCalls)
	}

	return "", fmt.Errorf("agent did not converge after %d turns", maxTurns)
}

func (a *Agent) callOneTurn(ctx context.Context, handle notify.TaskHandle, turn int, toolDefs []llm.Tool) (*llm.CompletionResult, error) {
	var lastErr error

	for attempt := 1; attempt <= maxRetries; attempt++ {
		if attempt > 1 {
			backoff := baseBackoff * (1 << (attempt - 2))
			jitter := time.Duration(rand.Int64N(int64(backoff/2 + 1)))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff + jitter):
			}
		}

		a.mu.Lock()
		msgs := make([]llm.Message, len(a.history))
		copy(msgs, a.history)
		a.mu.Unlock()

		start := time.Now()
		result, err := a.llm.Complete(ctx, msgs, toolDefs)
		end := time.Now()

		a.tracer.RecordGeneration(
			a.id,
			fmt.Sprintf("turn-%d", turn),
			start, end,
			a.llm.Model(),
			msgs,
			completionOutput(result),
			usageMap(result),
			err,
		)

		if err == nil {
			if attempt > 1 && handle != nil {
				_ = handle.ThreadMessage(ctx, notify.LevelInfo,
					fmt.Sprintf("Turn %d recovered on attempt %d.", turn, attempt))
			}
			return result, nil
		}

		if isContextErr(err) {
			return nil, err
		}
		lastErr = err

		a.logger.Warn("llm call failed",
			slog.Int("turn", turn),
			slog.Int("attempt", attempt),
			slog.Int("max", maxRetries),
			slog.String("error", err.Error()),
		)
		if handle != nil {
			_ = handle.ThreadMessage(ctx, notify.LevelWarn,
				fmt.Sprintf("Turn %d attempt %d/%d failed: `%s`",
					turn, attempt, maxRetries, err.Error()))
		}
	}

	return nil, fmt.Errorf("turn %d failed after %d attempts: %w", turn, maxRetries, lastErr)
}

func (a *Agent) executeToolCalls(ctx context.Context, handle notify.TaskHandle, calls []llm.ToolCall) {
	for _, tc := range calls {
		name := tc.Function.Name
		args := tc.Function.Arguments

		if handle != nil {
			_ = handle.ThreadMessage(ctx, notify.LevelInfo,
				fmt.Sprintf(":wrench: calling `%s` with `%s`", name, truncate(args, toolPreviewMaxChars)))
		}

		result, err := a.tools.Call(ctx, name, args)
		content := result
		if err != nil {
			content = "ERROR: " + err.Error()
			a.logger.Warn("tool failed",
				slog.String("tool", name),
				slog.String("error", err.Error()),
			)
			if handle != nil {
				_ = handle.ThreadMessage(ctx, notify.LevelWarn,
					fmt.Sprintf("Tool `%s` failed: `%s`", name, err.Error()))
			}
		} else if handle != nil {
			_ = handle.ThreadMessage(ctx, notify.LevelInfo,
				fmt.Sprintf("`%s` returned:\n```%s```", name, truncate(result, toolPreviewMaxChars)))
		}

		a.appendToolResult(tc.ID, name, content)
	}
}

func (a *Agent) appendAssistant(result *llm.CompletionResult) {
	msg := llm.Message{
		Role:      llm.RoleAssistant,
		Content:   result.Content,
		ToolCalls: result.ToolCalls,
	}
	a.appendMessageInternal(msg)
}

func (a *Agent) appendToolResult(callID, name, content string) {
	a.appendMessageInternal(llm.Message{
		Role:       llm.RoleTool,
		ToolCallID: callID,
		Name:       name,
		Content:    content,
	})
}

func (a *Agent) appendMessageInternal(msg llm.Message) {
	a.mu.Lock()
	a.history = append(a.history, msg)
	a.history = trimWindow(a.history, windowSize)
	a.mu.Unlock()
	a.broadcast(a.State())
}

func isContextErr(err error) bool {
	return errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}

func quoteLines(s string) string {
	if s == "" {
		return ""
	}
	out := ""
	for i, line := range splitLines(s) {
		if i > 0 {
			out += "\n>"
		}
		out += line
	}
	return out
}

// completionOutput serializes an LLM response for Langfuse — content
// when the model answered in plain text, otherwise a description of the
// tool calls it requested.
func completionOutput(result *llm.CompletionResult) string {
	if result == nil {
		return ""
	}
	if result.Content != "" {
		return result.Content
	}
	if len(result.ToolCalls) == 0 {
		return ""
	}
	parts := make([]string, 0, len(result.ToolCalls))
	for _, tc := range result.ToolCalls {
		parts = append(parts, fmt.Sprintf("%s(%s)", tc.Function.Name, tc.Function.Arguments))
	}
	return "tool_calls: " + strings.Join(parts, ", ")
}

func usageMap(result *llm.CompletionResult) map[string]int {
	if result == nil {
		return nil
	}
	u := result.Usage
	if u.PromptTokens == 0 && u.CompletionTokens == 0 && u.TotalTokens == 0 {
		return nil
	}
	return map[string]int{
		"input":  u.PromptTokens,
		"output": u.CompletionTokens,
		"total":  u.TotalTokens,
	}
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	lines = append(lines, s[start:])
	return lines
}
