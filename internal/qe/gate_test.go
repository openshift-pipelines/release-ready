package qe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEvaluateClearedSignal(t *testing.T) {
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	result := Evaluate(Signal{
		Release:     "1.20.0",
		Environment: "stage",
		Status:      "passed",
		CheckedAt:   now.Add(-time.Hour),
		Evidence:    []string{"https://example.test/report"},
	}, EvaluateOptions{Release: "1.20.0", Environment: "stage", Source: "test", MaxAge: 24 * time.Hour, Now: now})
	if !result.Cleared {
		t.Fatalf("expected cleared result: %#v", result)
	}
}

func TestEvaluateBlocksPendingMismatchedAndMissingEvidence(t *testing.T) {
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	cases := []Signal{
		{Release: "1.20.0", Environment: "stage", Status: "pending", CheckedAt: now, Evidence: []string{"https://example.test/report"}},
		{Release: "1.21.0", Environment: "stage", Status: "passed", CheckedAt: now, Evidence: []string{"https://example.test/report"}},
		{Release: "1.20.0", Environment: "stage", Status: "passed", CheckedAt: now},
		{Release: "1.20.0", Environment: "stage", Status: "passed", CheckedAt: now.Add(-48 * time.Hour), Evidence: []string{"https://example.test/report"}},
	}
	for _, signal := range cases {
		result := Evaluate(signal, EvaluateOptions{Release: "1.20.0", Environment: "stage", Source: "test", MaxAge: 24 * time.Hour, Now: now})
		if result.Cleared {
			t.Fatalf("expected blocked result for %#v", signal)
		}
	}
}

func TestLoadSignalURL(t *testing.T) {
	signal := Signal{Release: "1.20.0", Environment: "stage", Status: "cleared", CheckedAt: time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC), Evidence: []string{"https://example.test/report"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(signal)
	}))
	defer server.Close()
	loaded, err := LoadSignalURL(context.Background(), server.URL, server.Client())
	if err != nil {
		t.Fatalf("LoadSignalURL: %v", err)
	}
	if loaded.Release != signal.Release || loaded.Status != signal.Status {
		t.Fatalf("loaded signal mismatch: %#v", loaded)
	}
}
