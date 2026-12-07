package usage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/zJay26/codex-usage/internal/model"
	"github.com/zJay26/codex-usage/internal/store"
)

func TestCompressedRolloutResolvesOldPathAndKeepsExistingCounts(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	liveDir := filepath.Join(home, "sessions")
	archiveDir := filepath.Join(home, "archived_sessions")
	for _, dir := range []string{liveDir, archiveDir} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(liveDir, "rollout-test.jsonl")
	state, err := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.Exec("CREATE TABLE threads (id TEXT, rollout_path TEXT); INSERT INTO threads VALUES ('archived', ?)", log); err != nil {
		state.Close()
		t.Fatal(err)
	}
	state.Close()
	content := "{\"type\":\"session_meta\",\"payload\":{\"id\":\"archived\"}}\n" +
		tokenLine("2026-07-30T01:00:00Z", usage(40, 5, 0, 10, 1, 50), usage(40, 5, 0, 10, 1, 50)) + "\n"
	if err := os.WriteFile(log, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ledger, err := store.Open(filepath.Join(t.TempDir(), "usage.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close()
	scanner := &Scanner{Store: ledger}
	if _, err := scanner.Scan(ctx, []string{home}, false); err != nil {
		t.Fatal(err)
	}

	archive := filepath.Join(archiveDir, filepath.Base(log)+".zst")
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	content += tokenLine("2026-07-30T01:01:00Z", usage(120, 25, 0, 30, 2, 150), usage(80, 20, 0, 20, 1, 100)) + "\n"
	compressed := encoder.EncodeAll([]byte(content), nil)
	encoder.Close()
	if err := os.WriteFile(archive, compressed, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	found := DiscoverHome(ctx, home)
	if found.Warning != "" || len(found.Sessions) != 1 || !samePath(found.Sessions[0].RolloutPath, archive) {
		t.Fatalf("archive not resolved: %+v", found)
	}
	for _, expected := range []int64{1, 0} {
		result, err := scanner.Scan(ctx, []string{home}, false)
		if err != nil || result.EventsInserted != expected {
			t.Fatalf("scan inserted %d, want %d (error %v)", result.EventsInserted, expected, err)
		}
	}
	summary, err := ledger.Summary(ctx, model.Filter{})
	if err != nil || summary.Usage.Total != 150 || summary.Usage.CachedInput != 25 {
		t.Fatalf("archive was omitted or counted twice: %+v (error %v)", summary.Usage, err)
	}
}
