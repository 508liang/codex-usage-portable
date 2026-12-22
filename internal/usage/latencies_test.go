package usage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zJay26/codex-usage/internal/model"
	"github.com/zJay26/codex-usage/internal/store"
)

func TestScanLatenciesIncrementalForkAndHugePayload(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "usage.sqlite")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	home := filepath.Join(dir, "codex_home")
	sessDir := filepath.Join(home, "sessions", "2026", "12", "22")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rollout := filepath.Join(sessDir, "rollout-2026-12-22T01-00-00-child.jsonl")

	now := time.Now().UTC().Truncate(time.Second)
	t0 := now.Add(-15 * time.Minute)
	t1 := t0.Add(8 * time.Second)            // 8000ms short req (out=200)
	t2 := t1.Add(2 * time.Second)            // tool exec ends (huge >300KB payload!)
	t3 := t2.Add(40 * time.Second)           // 40000ms long req (out=2000 => 50 tok/s)
	t4 := now.Add(-5 * time.Minute)          // inside last 10m
	t5 := t4.Add(10 * time.Second)           // 10000ms short req (out=250)
	t6 := t5.Add(1 * time.Second)            // sleep gap start
	t7 := t6.Add(15 * time.Minute)           // 900s > 600s cap -> must be filtered!
	bigOut := strings.Repeat("x", 320<<10)   // > latencyMaxRecordBytes (256KB)

	linesPart1 := []string{
		`{"timestamp":"` + t0.Format(time.RFC3339Nano) + `","type":"session_meta","payload":{"id":"child-sess","cwd":"/proj/a","originator":"codex_desktop","source":"vscode"}}`,
		`{"timestamp":"` + t0.Format(time.RFC3339Nano) + `","type":"turn_context","payload":{"turn_id":"turn-1","model":"gpt-6.3-astra","cwd":"/proj/a"}}`,
		`{"timestamp":"` + t0.Format(time.RFC3339Nano) + `","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}}`,
		// Copied parent record in fork file -> must be ignored!
		`{"timestamp":"` + t1.Format(time.RFC3339Nano) + `","type":"token_usage_record","payload":{"thread_id":"parent-sess","turn_id":"turn-0","response_id":"resp-parent","model":"gpt-6.3-astra","usage":{"input_tokens":50000,"cached_input_tokens":45000,"output_tokens":999,"total_tokens":50999}}}`,
		// Re-issue user trigger (since parent record cleared? Wait: parent record should NOT clear reqStart!)
		`{"timestamp":"` + t1.Format(time.RFC3339Nano) + `","type":"token_usage_record","payload":{"thread_id":"child-sess","turn_id":"turn-1","response_id":"resp-1","model":"gpt-6.3-astra","usage":{"input_tokens":10000,"cached_input_tokens":9000,"output_tokens":200,"reasoning_output_tokens":50,"total_tokens":10200}}}`,
		// Huge tool output (>300KB) containing literal "token_usage_record" in stdout
		`{"timestamp":"` + t2.Format(time.RFC3339Nano) + `","type":"response_item","payload":{"type":"custom_tool_call_output","output":"token_usage_record ` + bigOut + `"}}`,
		`{"timestamp":"` + t3.Format(time.RFC3339Nano) + `","type":"token_usage_record","payload":{"thread_id":"child-sess","turn_id":"turn-1","response_id":"resp-2","model":"gpt-6.3-astra","usage":{"input_tokens":12000,"cached_input_tokens":10800,"output_tokens":2000,"reasoning_output_tokens":1200,"total_tokens":14000}}}`,
	}
	if err := os.WriteFile(rollout, []byte(strings.Join(linesPart1, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write part1: %v", err)
	}

	sc := &Scanner{Store: st}
	ctx := context.Background()
	sc.scanLatencies(ctx, home, []string{rollout}, nil)

	rep, err := st.LatencyReport(ctx, model.Filter{}, now)
	if err != nil {
		t.Fatalf("report 1: %v", err)
	}
	if rep.Last1h.Requests != 2 {
		t.Fatalf("expected 2 requests in 1h, got %d (%+v)", rep.Last1h.Requests, rep.Last1h)
	}
	if rep.Last1h.ShortRequests != 1 || rep.Last1h.ShortMedianMs != 8000 {
		t.Fatalf("unexpected short stats: %+v", rep.Last1h)
	}
	if rep.Last1h.LongRequests != 1 || rep.Last1h.LongTPS < 49.9 || rep.Last1h.LongTPS > 50.1 {
		t.Fatalf("expected long_tps=50, got %+v", rep.Last1h)
	}
	if rep.Last10m.Requests != 0 {
		t.Fatalf("expected 0 requests in 10m, got %d", rep.Last10m.Requests)
	}

	// Incremental append: add one valid 10s request inside last 10m + one 15m sleep-gap request (filtered)
	part2 := strings.Join([]string{
		`{"timestamp":"` + t4.Format(time.RFC3339Nano) + `","type":"response_item","payload":{"type":"function_call_output","output":"ok"}}`,
		`{"timestamp":"` + t5.Format(time.RFC3339Nano) + `","type":"token_usage_record","payload":{"thread_id":"child-sess","turn_id":"turn-2","response_id":"resp-3","model":"gpt-6.3-astra","usage":{"input_tokens":15000,"cached_input_tokens":14000,"output_tokens":250,"total_tokens":15250}}}`,
		`{"timestamp":"` + t6.Format(time.RFC3339Nano) + `","type":"response_item","payload":{"type":"function_call_output","output":"sleep"}}`,
		`{"timestamp":"` + t7.Format(time.RFC3339Nano) + `","type":"token_usage_record","payload":{"thread_id":"child-sess","turn_id":"turn-2","response_id":"resp-4","model":"gpt-6.3-astra","usage":{"input_tokens":15000,"cached_input_tokens":14000,"output_tokens":100,"total_tokens":15100}}}`,
	}, "\n") + "\n"
	f, err := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("append open: %v", err)
	}
	if _, err := f.WriteString(part2); err != nil {
		f.Close()
		t.Fatalf("append write: %v", err)
	}
	f.Close()

	sc.scanLatencies(ctx, home, []string{rollout}, nil)
	rep2, err := st.LatencyReport(ctx, model.Filter{}, now)
	if err != nil {
		t.Fatalf("report 2: %v", err)
	}
	if rep2.Last1h.Requests != 3 || rep2.Last10m.Requests != 1 {
		b, _ := json.Marshal(rep2)
		t.Fatalf("expected 1h=3, 10m=1 (sleep gap excluded), got %s", string(b))
	}
	if rep2.Last10m.ShortMedianMs != 10000 {
		t.Fatalf("expected 10m short_median_ms=10000, got %+v", rep2.Last10m)
	}
}
