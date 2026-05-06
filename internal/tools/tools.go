package tools

import (
	"context"
	"fmt"

	"github.com/scarlett-danger/Gophorward/internal/llm"
)

// Tool is something an agent can call by name. Definition is the schema
// shown to the model; Call executes the tool with JSON arguments produced
// by the model.
type Tool interface {
	Definition() llm.Tool
	Call(ctx context.Context, args string) (string, error)
}

// Registry holds the tools available to an agent. The zero value (nil
// pointer) is safe to use — Definitions returns nil and Call returns an
// error.
type Registry struct {
	byName map[string]Tool
}

func NewRegistry(tools ...Tool) *Registry {
	r := &Registry{byName: make(map[string]Tool, len(tools))}
	for _, t := range tools {
		r.byName[t.Definition().Function.Name] = t
	}
	return r
}

func (r *Registry) Definitions() []llm.Tool {
	if r == nil || len(r.byName) == 0 {
		return nil
	}
	out := make([]llm.Tool, 0, len(r.byName))
	for _, t := range r.byName {
		out = append(out, t.Definition())
	}
	return out
}

func (r *Registry) Call(ctx context.Context, name, args string) (string, error) {
	if r == nil {
		return "", fmt.Errorf("no tools registered")
	}
	t, ok := r.byName[name]
	if !ok {
		return "", fmt.Errorf("unknown tool: %s", name)
	}
	return t.Call(ctx, args)
}

func (r *Registry) Names() []string {
	if r == nil {
		return nil
	}
	out := make([]string, 0, len(r.byName))
	for name := range r.byName {
		out = append(out, name)
	}
	return out
}
