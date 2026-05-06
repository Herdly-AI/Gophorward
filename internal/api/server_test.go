package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/scarlett-danger/Gophorward/internal/agent"
	"github.com/scarlett-danger/Gophorward/internal/logging"
	"github.com/scarlett-danger/Gophorward/internal/notify"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func newServer() *Server {
	registry := agent.NewRegistry(notify.NewSlack("", "", nil), nil, nil, nil)
	return NewServer(registry, logging.Discard())
}

func TestHealth(t *testing.T) {
	s := newServer()

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestStartReturnsTaskID(t *testing.T) {
	s := newServer()

	body := bytes.NewBufferString(`{"prompt":"hello"}`)
	req := httptest.NewRequest(http.MethodPost, "/start", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, http.StatusAccepted, w.Body.String())
	}

	var got struct {
		TaskID string `json:"task_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.TaskID == "" {
		t.Error("expected non-empty task_id")
	}
	if got.Status != "accepted" {
		t.Errorf("status = %q, want %q", got.Status, "accepted")
	}
}

func TestStartRejectsEmptyPrompt(t *testing.T) {
	s := newServer()

	body := bytes.NewBufferString(`{"prompt":""}`)
	req := httptest.NewRequest(http.MethodPost, "/start", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestStatusNotFound(t *testing.T) {
	s := newServer()

	req := httptest.NewRequest(http.MethodGet, "/status/missing", nil)
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestStartThenStatus(t *testing.T) {
	s := newServer()
	router := s.Router()

	body := bytes.NewBufferString(`{"prompt":"hi"}`)
	req := httptest.NewRequest(http.MethodPost, "/start", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("start status = %d (body: %s)", w.Code, w.Body.String())
	}

	var startBody struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &startBody); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet,
		"/status/"+startBody.TaskID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status status = %d", w.Code)
	}

	var snap agent.Snapshot
	if err := json.Unmarshal(w.Body.Bytes(), &snap); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if snap.ID != startBody.TaskID {
		t.Errorf("snapshot ID = %q, want %q", snap.ID, startBody.TaskID)
	}
	if snap.Prompt != "hi" {
		t.Errorf("snapshot Prompt = %q, want %q", snap.Prompt, "hi")
	}
}
