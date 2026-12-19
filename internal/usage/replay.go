package usage

import (
	"context"
	"os"
	"strings"

	"github.com/zJay26/codex-usage/internal/model"
	"github.com/zJay26/codex-usage/internal/store"
)

// One worker and transaction per file. A rewritten transcript must account for
// every old event before its cursor or any newly discovered events can commit.
type fileReplay struct {
	previous store.FileCursor
	pending  map[string]model.UsageEvent
	legacy   bool
	conflict *RebuildRequiredError
}

func (s *Scanner) beginReplay(ctx context.Context, cursor store.FileCursor, info os.FileInfo, truncated bool) error {
	conflict := &RebuildRequiredError{Kind: "rollout_rewritten", Path: cursor.Path, Detail: "文件重写后无法核对原有用量，已保留该文件的统计，其他文件继续扫描"}
	if truncated {
		conflict.Kind = "rollout_truncated"
		conflict.Detail = "文件缩短后无法核对原有用量，已保留该文件的统计，其他文件继续扫描"
	}
	if cursor.SessionID == "" || cursor.Accounting.LegacyHistory || info.Size() == 0 {
		return conflict
	}
	events, err := s.Store.FileEvents(ctx, cursor.SessionID, cursor.Path)
	if err != nil {
		return err
	}
	replay := &fileReplay{previous: cursor, pending: events, conflict: conflict}
	for id := range events {
		if !strings.HasPrefix(id, "jsonl-response:") {
			replay.legacy = true
			break
		}
	}
	s.replay = replay
	return nil
}

func (r *fileReplay) observe(e model.UsageEvent) error {
	if r == nil {
		return nil
	}
	old, ok := r.pending[e.ID]
	if !ok {
		// A new legacy snapshot inside a previously counted prefix would change
		// its deltas. Only allow legacy extensions after the old prefix.
		if !strings.HasPrefix(e.ID, "jsonl-response:") && len(r.pending) > 0 {
			return r.conflict
		}
		return nil
	}
	// RecordResponse already compares both the raw and cumulative vectors.
	if old.TurnID != e.TurnID || old.Timestamp.Unix() != e.Timestamp.Unix() ||
		(old.Model != "" && e.Model != "" && old.Model != e.Model) ||
		(!strings.HasPrefix(e.ID, "jsonl-response:") && !old.Usage.Equal(e.Usage.Compatible())) {
		return r.conflict
	}
	delete(r.pending, e.ID)
	return nil
}

func (r *fileReplay) verify(path string, before os.FileInfo) error {
	if len(r.pending) != 0 {
		return r.conflict
	}
	after, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) || after.Size() < before.Size() ||
		(after.Size() == before.Size() && !after.ModTime().Equal(before.ModTime())) {
		return r.conflict
	}
	return nil
}
