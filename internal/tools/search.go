package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/scarlett-danger/Gophorward/internal/llm"
)

const (
	tavilyEndpoint  = "https://api.tavily.com/search"
	tavilyTimeout   = 30 * time.Second
	tavilyMaxResult = 5
)

type Search struct {
	apiKey string
	client *http.Client
}

func NewSearch() (*Search, error) {
	key := os.Getenv("TAVILY_API_KEY")
	if key == "" {
		return nil, errors.New("TAVILY_API_KEY is required for the search tool")
	}
	return &Search{
		apiKey: key,
		client: &http.Client{Timeout: tavilyTimeout},
	}, nil
}

func (s *Search) Definition() llm.Tool {
	return llm.Tool{
		Type: "function",
		Function: llm.FunctionDefinition{
			Name: "search_web",
			Description: "Search the web for current information. Use this for recent events, " +
				"specific facts, news, prices, or anything that may have changed after your training data. " +
				"Returns a short summary plus the top results with title, URL, and an excerpt.",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "The search query. Be specific.",
					},
				},
				"required": []string{"query"},
			},
		},
	}
}

type tavilyRequest struct {
	APIKey        string `json:"api_key"`
	Query         string `json:"query"`
	SearchDepth   string `json:"search_depth"`
	MaxResults    int    `json:"max_results"`
	IncludeAnswer bool   `json:"include_answer"`
}

type tavilyResponse struct {
	Answer  string         `json:"answer"`
	Results []tavilyResult `json:"results"`
}

type tavilyResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

func (s *Search) Call(ctx context.Context, args string) (string, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return "", fmt.Errorf("invalid args: %w", err)
	}
	if strings.TrimSpace(input.Query) == "" {
		return "", errors.New("query is required")
	}

	body, err := json.Marshal(tavilyRequest{
		APIKey:        s.apiKey,
		Query:         input.Query,
		SearchDepth:   "basic",
		MaxResults:    tavilyMaxResult,
		IncludeAnswer: true,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tavilyEndpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("tavily request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("tavily %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var out tavilyResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("decode tavily: %w", err)
	}

	return formatSearchResults(out), nil
}

func formatSearchResults(r tavilyResponse) string {
	var b strings.Builder
	if r.Answer != "" {
		b.WriteString("Summary: ")
		b.WriteString(r.Answer)
		b.WriteString("\n\n")
	}
	if len(r.Results) == 0 {
		if r.Answer == "" {
			return "No results."
		}
		return strings.TrimRight(b.String(), "\n")
	}
	for i, item := range r.Results {
		fmt.Fprintf(&b, "[%d] %s\n%s\n%s\n\n", i+1, item.Title, item.URL, item.Content)
	}
	return strings.TrimRight(b.String(), "\n")
}
