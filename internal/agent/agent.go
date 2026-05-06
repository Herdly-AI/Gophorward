package agent

import (
	"log/slog"
	"sync"

	"github.com/google/uuid"

	"github.com/scarlett-danger/Gophorward/internal/llm"
	"github.com/scarlett-danger/Gophorward/internal/notify"
	"github.com/scarlett-danger/Gophorward/internal/tools"
	"github.com/scarlett-danger/Gophorward/internal/tracing"
)

type Status string

const (
	StatusIdle     Status = "idle"
	StatusRunning  Status = "running"
	StatusComplete Status = "complete"
	StatusFailed   Status = "failed"
)

const (
	windowSize          = 64
	maxTurns            = 10
	defaultSystemPrompt = "You are Gophorward, a concise task-oriented assistant. " +
		"Answer the user's request directly and clearly. " +
		"You have access to tools — use them when the user asks about current events, " +
		"specific facts you're not confident about, or anything that may have changed since your training. " +
		"Prefer searching once with a focused query over many vague ones. " +
		"After tools return, synthesize the answer in your own words and cite URLs you used."
)

type Agent struct {
	mu sync.Mutex

	id      string
	status  Status
	prompt  string
	system  string
	history []llm.Message

	logger   *slog.Logger
	notifier notify.Notifier
	llm      *llm.Client
	tools    *tools.Registry
	tracer   *tracing.Client

	subsMu sync.RWMutex
	subs   map[Subscriber]struct{}
}

type Options struct {
	Prompt       string
	SystemPrompt string
	Logger       *slog.Logger
	Notifier     notify.Notifier
	LLM          *llm.Client
	Tools        *tools.Registry
	Tracer       *tracing.Client
}

func New(opts Options) *Agent {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Notifier == nil {
		opts.Notifier = notify.NewSlack("", "", nil)
	}
	if opts.SystemPrompt == "" {
		opts.SystemPrompt = defaultSystemPrompt
	}
	id := uuid.NewString()

	history := make([]llm.Message, 0, windowSize)
	history = append(history,
		llm.Message{Role: llm.RoleSystem, Content: opts.SystemPrompt},
		llm.Message{Role: llm.RoleUser, Content: opts.Prompt},
	)

	return &Agent{
		id:       id,
		status:   StatusIdle,
		prompt:   opts.Prompt,
		system:   opts.SystemPrompt,
		history:  history,
		logger:   opts.Logger.With(slog.String("task_id", id)),
		notifier: opts.Notifier,
		llm:      opts.LLM,
		tools:    opts.Tools,
		tracer:   opts.Tracer,
	}
}

func (a *Agent) ID() string { return a.id }

type Snapshot struct {
	ID      string        `json:"id"`
	Status  Status        `json:"status"`
	Prompt  string        `json:"prompt"`
	History []llm.Message `json:"history"`
}

func (a *Agent) State() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()

	historyCopy := make([]llm.Message, len(a.history))
	copy(historyCopy, a.history)

	return Snapshot{
		ID:      a.id,
		Status:  a.status,
		Prompt:  a.prompt,
		History: historyCopy,
	}
}

func (a *Agent) advance(status Status) {
	a.mu.Lock()
	prev := a.status
	a.status = status
	a.mu.Unlock()

	a.broadcast(a.State())

	if prev != status {
		a.logger.Info("status transition",
			slog.String("from", string(prev)),
			slog.String("to", string(status)),
		)
	}
}

func (a *Agent) AppendMessage(msg llm.Message) {
	a.mu.Lock()
	a.history = append(a.history, msg)
	a.history = trimWindow(a.history, windowSize)
	a.mu.Unlock()

	a.broadcast(a.State())
}
