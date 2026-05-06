// Package tracing implements a minimal Langfuse client that posts trace
// and generation events to Langfuse's ingestion endpoint over plain HTTP.
// No OpenTelemetry, no SDKs — just net/http + encoding/json.
package tracing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	ingestionPath = "/api/public/ingestion"
	httpTimeout   = 10 * time.Second
	batchSize     = 20
	flushInterval = 1 * time.Second
	bufferSize    = 256
)

// Client is a non-blocking Langfuse ingestion client. The zero value
// (nil pointer) is safe — every method is a no-op so callers don't need
// nil checks.
type Client struct {
	host string
	auth string
	http *http.Client

	events chan event
	done   chan struct{}
	wg     sync.WaitGroup

	logger *slog.Logger
}

type event struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Body      any    `json:"body"`
}

// New returns a started Client, or nil if credentials are missing
// (callers can use a nil *Client safely — all methods no-op).
func New(host, publicKey, secretKey string, logger *slog.Logger) *Client {
	if publicKey == "" || secretKey == "" || host == "" {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	c := &Client{
		host:   strings.TrimRight(host, "/"),
		auth:   "Basic " + base64.StdEncoding.EncodeToString([]byte(publicKey+":"+secretKey)),
		http:   &http.Client{Timeout: httpTimeout},
		events: make(chan event, bufferSize),
		done:   make(chan struct{}),
		logger: logger,
	}
	c.wg.Add(1)
	go c.run()
	return c
}

// StartTrace records the trace's name, input, and metadata. Call once at
// the start of a logical task.
func (c *Client) StartTrace(traceID, name, input, userID, sessionID string, metadata map[string]any) {
	if c == nil {
		return
	}
	body := map[string]any{
		"id":    traceID,
		"name":  name,
		"input": input,
	}
	if userID != "" {
		body["userId"] = userID
	}
	if sessionID != "" {
		body["sessionId"] = sessionID
	}
	if len(metadata) > 0 {
		body["metadata"] = metadata
	}
	c.enqueue("trace-create", body)
}

// EndTrace upserts the trace with its final output (and error info if
// the task failed). Langfuse merges by trace id.
func (c *Client) EndTrace(traceID, output string, err error) {
	if c == nil {
		return
	}
	body := map[string]any{
		"id":     traceID,
		"output": output,
	}
	if err != nil {
		body["level"] = "ERROR"
		body["statusMessage"] = err.Error()
	}
	c.enqueue("trace-create", body)
}

// RecordGeneration posts a single LLM generation observation under the
// given trace.
func (c *Client) RecordGeneration(
	traceID, name string,
	start, end time.Time,
	model string,
	input any,
	output string,
	usage map[string]int,
	err error,
) {
	if c == nil {
		return
	}
	body := map[string]any{
		"id":        uuid.NewString(),
		"traceId":   traceID,
		"name":      name,
		"startTime": start.UTC().Format(time.RFC3339Nano),
		"endTime":   end.UTC().Format(time.RFC3339Nano),
		"model":     model,
		"input":     input,
		"output":    output,
	}
	if len(usage) > 0 {
		body["usage"] = usage
	}
	if err != nil {
		body["level"] = "ERROR"
		body["statusMessage"] = err.Error()
	}
	c.enqueue("generation-create", body)
}

// Shutdown stops the worker and flushes any buffered events. Bounded by
// ctx — if it expires, in-flight events may be dropped.
func (c *Client) Shutdown(ctx context.Context) error {
	if c == nil {
		return nil
	}
	close(c.events)
	finished := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) enqueue(eventType string, body any) {
	e := event{
		ID:        uuid.NewString(),
		Type:      eventType,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Body:      body,
	}
	select {
	case c.events <- e:
	default:
		c.logger.Warn("langfuse buffer full, dropping event",
			slog.String("type", eventType))
	}
}

func (c *Client) run() {
	defer c.wg.Done()

	var batch []event
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()

	for {
		select {
		case e, ok := <-c.events:
			if !ok {
				if len(batch) > 0 {
					c.flush(batch)
				}
				return
			}
			batch = append(batch, e)
			if len(batch) >= batchSize {
				c.flush(batch)
				batch = nil
			}
		case <-ticker.C:
			if len(batch) > 0 {
				c.flush(batch)
				batch = nil
			}
		}
	}
}

func (c *Client) flush(batch []event) {
	body, err := json.Marshal(map[string]any{"batch": batch})
	if err != nil {
		c.logger.Warn("langfuse marshal failed", slog.String("error", err.Error()))
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.host+ingestionPath, bytes.NewReader(body))
	if err != nil {
		c.logger.Warn("langfuse build request failed", slog.String("error", err.Error()))
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", c.auth)

	resp, err := c.http.Do(req)
	if err != nil {
		c.logger.Warn("langfuse ingest failed", slog.String("error", err.Error()))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		c.logger.Warn("langfuse ingest rejected",
			slog.Int("status", resp.StatusCode),
			slog.String("body", strings.TrimSpace(string(b))),
		)
		return
	}

	c.logger.Debug("langfuse batch sent", slog.Int("events", len(batch)))
}
