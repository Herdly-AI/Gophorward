package agent

import "github.com/scarlett-danger/Gophorward/internal/llm"

func trimWindow(in []llm.Message, n int) []llm.Message {
	if len(in) <= n {
		return in
	}
	out := make([]llm.Message, n)
	copy(out, in[len(in)-n:])
	return out
}
