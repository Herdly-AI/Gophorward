package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/scarlett-danger/Gophorward/internal/llm"
	"github.com/scarlett-danger/Gophorward/internal/logging"
	"github.com/scarlett-danger/Gophorward/internal/notify"
)

func newTestAgent(prompt string) *Agent {
	return New(Options{
		Prompt: prompt,
		Logger: logging.Discard(),
	})
}

func TestNewAgentDefaults(t *testing.T) {
	a := newTestAgent("hello")
	snap := a.State()

	if snap.ID == "" {
		t.Error("expected non-empty ID")
	}
	if snap.Status != StatusIdle {
		t.Errorf("Status = %q, want %q", snap.Status, StatusIdle)
	}
	if snap.Prompt != "hello" {
		t.Errorf("Prompt = %q, want %q", snap.Prompt, "hello")
	}
	// History is seeded with system + user messages.
	if len(snap.History) != 2 {
		t.Fatalf("History length = %d, want 2 (system + user)", len(snap.History))
	}
	if snap.History[0].Role != llm.RoleSystem {
		t.Errorf("History[0].Role = %q, want system", snap.History[0].Role)
	}
	if snap.History[1].Role != llm.RoleUser {
		t.Errorf("History[1].Role = %q, want user", snap.History[1].Role)
	}
}

func TestAdvanceUpdatesState(t *testing.T) {
	a := newTestAgent("hi")
	a.advance(StatusRunning)

	if a.State().Status != StatusRunning {
		t.Errorf("Status = %q, want %q", a.State().Status, StatusRunning)
	}
}

func TestSlidingWindowCapsHistory(t *testing.T) {
	a := newTestAgent("hi")

	for i := 0; i < windowSize*2; i++ {
		a.AppendMessage(llm.Message{Role: llm.RoleAssistant, Content: "msg"})
	}

	if got := len(a.State().History); got != windowSize {
		t.Errorf("History length = %d, want %d", got, windowSize)
	}
}

func TestStateSnapshotIsIndependent(t *testing.T) {
	a := newTestAgent("hi")
	a.AppendMessage(llm.Message{Role: llm.RoleAssistant, Content: "extra"})

	snap := a.State()
	snap.Status = StatusFailed

	if a.State().Status == StatusFailed {
		t.Error("snapshot mutation leaked into agent state")
	}
}

func TestSnapshotJSONRoundtrip(t *testing.T) {
	a := newTestAgent("hi")
	a.advance(StatusRunning)

	data, err := json.Marshal(a.State())
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got Snapshot
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if got.Status != StatusRunning {
		t.Errorf("Status = %q, want %q", got.Status, StatusRunning)
	}
	if got.Prompt != "hi" {
		t.Errorf("Prompt = %q, want %q", got.Prompt, "hi")
	}
}

func TestRunTaskCompletes(t *testing.T) {
	a := newTestAgent("say hi")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ok := func(_ context.Context, _ notify.TaskHandle) (string, error) { return "hi back", nil }
	if err := a.runTaskWith(ctx, ok); err != nil {
		t.Fatalf("runTaskWith: %v", err)
	}

	if a.State().Status != StatusComplete {
		t.Errorf("Status = %q, want %q", a.State().Status, StatusComplete)
	}
}

func TestRunTaskFailsWhenTaskErrors(t *testing.T) {
	a := newTestAgent("doomed")

	always := func(_ context.Context, _ notify.TaskHandle) (string, error) {
		return "", errors.New("always fails")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := a.runTaskWith(ctx, always); err == nil {
		t.Fatal("expected error from task")
	}
	if a.State().Status != StatusFailed {
		t.Errorf("Status = %q, want %q", a.State().Status, StatusFailed)
	}
}

func TestRunTaskCancels(t *testing.T) {
	a := newTestAgent("cancel me")

	ctx, cancel := context.WithCancel(context.Background())

	// A task that blocks until ctx is canceled.
	blocking := func(ctx context.Context, _ notify.TaskHandle) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}

	done := make(chan error, 1)
	go func() {
		done <- a.runTaskWith(ctx, blocking)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runTaskWith did not return after cancel")
	}

	if a.State().Status != StatusFailed {
		t.Errorf("Status = %q, want %q", a.State().Status, StatusFailed)
	}
}

func TestConcurrentReadsAndWrites(t *testing.T) {
	a := newTestAgent("concurrent")

	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			a.AppendMessage(llm.Message{Role: llm.RoleAssistant, Content: "msg"})
			a.advance(StatusRunning)
		}
	}()

	for r := 0; r < 20; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				_ = a.State()
			}
		}()
	}

	wg.Wait()

	if a.State().Status != StatusRunning {
		t.Errorf("Status = %q, want %q", a.State().Status, StatusRunning)
	}
}
