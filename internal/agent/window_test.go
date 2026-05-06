package agent

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/scarlett-danger/Gophorward/internal/llm"
)

func TestTrimWindow(t *testing.T) {
	t.Parallel()

	msg := func(s string) llm.Message {
		return llm.Message{Role: llm.RoleAssistant, Content: s}
	}

	tests := []struct {
		name     string
		input    []llm.Message
		n        int
		wantLen  int
		wantLast string // content of the last retained message; "" if empty
	}{
		{
			name:    "empty input returns empty",
			input:   []llm.Message{},
			n:       5,
			wantLen: 0,
		},
		{
			name:     "below cap returns unchanged",
			input:    []llm.Message{msg("a"), msg("b"), msg("c")},
			n:        5,
			wantLen:  3,
			wantLast: "c",
		},
		{
			name:     "at cap returns unchanged",
			input:    []llm.Message{msg("a"), msg("b"), msg("c"), msg("d"), msg("e")},
			n:        5,
			wantLen:  5,
			wantLast: "e",
		},
		{
			name:     "above cap retains trailing n",
			input:    []llm.Message{msg("a"), msg("b"), msg("c"), msg("d"), msg("e"), msg("f"), msg("g")},
			n:        5,
			wantLen:  5,
			wantLast: "g",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := trimWindow(tc.input, tc.n)
			assert.Len(t, got, tc.wantLen)

			if tc.wantLen > 0 {
				assert.Equal(t, tc.wantLast, got[len(got)-1].Content)
			}
		})
	}
}

// TestTrimWindowDoesNotShareBackingArray proves the trimmed slice has its
// own backing array — mutating the original must not be visible.
func TestTrimWindowDoesNotShareBackingArray(t *testing.T) {
	t.Parallel()

	msg := func(s string) llm.Message {
		return llm.Message{Role: llm.RoleAssistant, Content: s}
	}

	original := []llm.Message{
		msg("old1"), msg("old2"), msg("old3"),
		msg("keep1"), msg("keep2"), msg("keep3"),
		msg("keep4"), msg("keep5"),
	}

	trimmed := trimWindow(original, 5)

	original[0] = msg("STOMPED")
	original[3] = msg("STOMPED")

	for i, m := range trimmed {
		assert.NotEqual(t, "STOMPED", m.Content, "trimmed[%d] shares memory with original", i)
	}
}
