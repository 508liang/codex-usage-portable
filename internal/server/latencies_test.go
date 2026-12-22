package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/zJay26/codex-usage/internal/store"
)

func TestHandleLatencyEndpoint(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "usage.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	now := time.Now().UTC()
	localDate := now.In(st.Location()).Format("2006-01-02")
	recs := []store.LatencyRecord{
		{
			SessionID: "s1", ResponseID: "r1", TurnID: "t1", Model: "gpt-6.3-astra",
			Source: "codex_desktop", AgentType: "main", ProjectPath: "/p1",
			UsageAt: now.Add(-2 * time.Minute).Unix(), LocalDate: localDate,
			APIMs: 9000, OutputTokens: 200, InputTokens: 10000, CachedTokens: 9000,
		},
		{
			SessionID: "s1", ResponseID: "r2", TurnID: "t1", Model: "gpt-6.2-sol",
			Source: "codex_desktop", AgentType: "main", ProjectPath: "/p1",
			UsageAt: now.Add(-40 * time.Minute).Unix(), LocalDate: localDate,
			APIMs: 30000, OutputTokens: 1500, InputTokens: 10000, CachedTokens: 9500,
		},
	}
	if err := st.SaveLatencyBatch(context.Background(), store.LatencyCursor{Path: "p"}, recs, ""); err != nil {
		t.Fatalf("save batch: %v", err)
	}

	srv := &Server{Store: st}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/latency?model=gpt-6.3-astra", nil)
	rw := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rw, req)
	if rw.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rw.Code, rw.Body.String())
	}
	var rep store.LatencyReport
	if err := json.Unmarshal(rw.Body.Bytes(), &rep); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rep.Last10m.Requests != 1 || rep.Last1h.Requests != 1 || rep.Range.Requests != 1 {
		t.Fatalf("expected filtered counts 1/1/1, got %d/%d/%d", rep.Last10m.Requests, rep.Last1h.Requests, rep.Range.Requests)
	}
	if rep.Last10m.ShortMedianMs != 9000 {
		t.Fatalf("expected 9000ms, got %d", rep.Last10m.ShortMedianMs)
	}
}
