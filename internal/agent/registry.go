package agent

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"github.com/scarlett-danger/Gophorward/internal/llm"
	"github.com/scarlett-danger/Gophorward/internal/notify"
	"github.com/scarlett-danger/Gophorward/internal/tools"
	"github.com/scarlett-danger/Gophorward/internal/tracing"
)

var (
	ErrNotFound      = errors.New("agent not found")
	ErrAlreadyClosed = errors.New("registry closed")
	ErrPromptEmpty   = errors.New("prompt is required")
)

type Registry struct {
	mu       sync.RWMutex
	agents   map[string]*Agent
	cancels  map[string]context.CancelFunc
	rootCtx  context.Context
	rootStop context.CancelFunc
	closed   bool

	notifier notify.Notifier
	llm      *llm.Client
	tools    *tools.Registry
	tracer   *tracing.Client
}

func NewRegistry(notifier notify.Notifier, llm *llm.Client, tools *tools.Registry, tracer *tracing.Client) *Registry {
	rootCtx, rootStop := context.WithCancel(context.Background())
	return &Registry{
		agents:   make(map[string]*Agent),
		cancels:  make(map[string]context.CancelFunc),
		rootCtx:  rootCtx,
		rootStop: rootStop,
		notifier: notifier,
		llm:      llm,
		tools:    tools,
		tracer:   tracer,
	}
}

func (r *Registry) Start(prompt string, logger *slog.Logger) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", ErrPromptEmpty
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return "", ErrAlreadyClosed
	}

	a := New(Options{
		Prompt:   prompt,
		Logger:   logger,
		Notifier: r.notifier,
		LLM:      r.llm,
		Tools:    r.tools,
		Tracer:   r.tracer,
	})
	taskCtx, cancel := context.WithCancel(r.rootCtx)
	r.agents[a.ID()] = a
	r.cancels[a.ID()] = cancel
	r.mu.Unlock()

	a.Start(taskCtx)
	return a.ID(), nil
}

func (r *Registry) Get(id string) (*Agent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.agents[id]
	if !ok {
		return nil, ErrNotFound
	}
	return a, nil
}

func (r *Registry) Cancel(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cancel, ok := r.cancels[id]
	if !ok {
		return ErrNotFound
	}
	cancel()
	return nil
}

func (r *Registry) Shutdown() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	r.rootStop()
}
