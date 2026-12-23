package usage

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGeminiWebStoreIngestAndDedupe(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gemini-web.jsonl")
	gs := NewGeminiWebStore(p)

	now := time.Now().UTC()
	events := []GeminiWebEvent{
		{
			ID:           "ev-1",
			Timestamp:    now.Format(time.RFC3339),
			Model:        "gemini-2.5-pro",
			InputTokens:  1000,
			OutputTokens: 2000,
		},
		{
			ID:           "ev-2",
			Timestamp:    now.Add(-2 * time.Hour).Format(time.RFC3339),
			Model:        "gemini-2.5-flash",
			InputTokens:  500,
			OutputTokens: 1500,
			RateLimited:  true,
		},
	}

	added, err := gs.Ingest(events)
	if err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	if added != 2 {
		t.Fatalf("expected 2 added, got %d", added)
	}

	// Duplicate ingest should add 0
	added2, err := gs.Ingest(events)
	if err != nil {
		t.Fatalf("second Ingest failed: %v", err)
	}
	if added2 != 0 {
		t.Fatalf("expected 0 added on duplicate, got %d", added2)
	}

	// Reload from disk in fresh store
	gs2 := NewGeminiWebStore(p)
	sum := gs2.Summary(now)
	if sum.Week.Count != 2 {
		t.Fatalf("expected week count 2, got %d", sum.Week.Count)
	}
	if sum.Week.Total() != 5000 {
		t.Fatalf("expected 5000 tokens, got %d", sum.Week.Total())
	}
	if sum.Week.Cost <= 0 {
		t.Fatalf("expected positive cost, got %f", sum.Week.Cost)
	}
	if sum.RateLimited != 1 {
		t.Fatalf("expected 1 rate limited event today, got %d", sum.RateLimited)
	}
}

func TestClaudeLocalStatsScan(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC()
	line := map[string]any{
		"type":      "assistant",
		"timestamp": now.Format(time.RFC3339Nano),
		"message": map[string]any{
			"id":    "msg_1",
			"model": "claude-sonnet-4-20250514",
			"usage": map[string]any{
				"input_tokens":  1000,
				"output_tokens": 500,
			},
		},
	}
	b, _ := json.Marshal(line)
	if err := os.WriteFile(filepath.Join(dir, "session.jsonl"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	cs := NewClaudeLocalStats(dir)
	sum := cs.Scan(now)
	if sum.Today.Total() != 1500 {
		t.Fatalf("expected 1500 tokens, got %d", sum.Today.Total())
	}
	if sum.Today.Cost <= 0 {
		t.Fatalf("expected positive cost, got %f", sum.Today.Cost)
	}
}

func TestHandleGeminiSyncHTTP(t *testing.T) {
	s := NewStore()
	s.geminiStore = NewGeminiWebStore(filepath.Join(t.TempDir(), "gemini-web.jsonl"))

	payload := map[string]any{
		"events": []GeminiWebEvent{
			{
				ID:           "http-1",
				Timestamp:    time.Now().UTC().Format(time.RFC3339),
				Model:        "gemini-3-pro",
				InputTokens:  400,
				OutputTokens: 600,
			},
		},
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/gemini-web/sync", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleGeminiSync(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK      bool         `json:"ok"`
		Added   int          `json:"added"`
		Summary LocalSummary `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if !resp.OK || resp.Added != 1 || resp.Summary.Today.Total() != 1000 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestCORSOriginFiltering(t *testing.T) {
	handler := withCORS(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Browser extension origin with loopback host should be allowed
	reqAllowed := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47321/api/health", nil)
	reqAllowed.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	recAllowed := httptest.NewRecorder()
	handler.ServeHTTP(recAllowed, reqAllowed)
	if recAllowed.Code != http.StatusOK {
		t.Fatalf("expected 200 for extension origin, got %d", recAllowed.Code)
	}

	// Arbitrary external website origin should be rejected
	reqBlocked := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:47321/api/state", nil)
	reqBlocked.Header.Set("Origin", "https://evil.example.com")
	recBlocked := httptest.NewRecorder()
	handler.ServeHTTP(recBlocked, reqBlocked)
	if recBlocked.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for external origin, got %d", recBlocked.Code)
	}

	// DNS rebinding with non-loopback Host header should be rejected
	reqRebind := httptest.NewRequest(http.MethodGet, "http://evil.example.com:47321/api/state", nil)
	recRebind := httptest.NewRecorder()
	handler.ServeHTTP(recRebind, reqRebind)
	if recRebind.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback host, got %d", recRebind.Code)
	}
}
