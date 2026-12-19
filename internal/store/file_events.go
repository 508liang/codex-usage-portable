package store

import (
	"context"
	"time"

	"github.com/zJay26/codex-usage/internal/model"
)

// FileEvents returns only the evidence needed to validate an in-place rewrite.
// A second physical copy of this session may have contributed other events.
func (s *Store) FileEvents(ctx context.Context, session, path string) (map[string]model.UsageEvent, error) {
	rows, err := s.reader().QueryContext(ctx, `SELECT id,turn_id,usage_at,model,input_tokens,cached_input_tokens,cache_write_input_tokens,output_tokens,reasoning_output_tokens,total_tokens
 FROM usage_events WHERE session_id=? AND origin_path=? AND provenance='session_jsonl'`, session, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]model.UsageEvent)
	for rows.Next() {
		var e model.UsageEvent
		var at int64
		u := &e.Usage
		if err := rows.Scan(&e.ID, &e.TurnID, &at, &e.Model, &u.Input, &u.CachedInput, &u.CacheWriteInput, &u.Output, &u.ReasoningOutput, &u.Total); err != nil {
			return nil, err
		}
		if at != 0 {
			e.Timestamp = time.Unix(at, 0)
		}
		out[e.ID] = e
	}
	return out, rows.Err()
}
