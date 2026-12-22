package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/zJay26/codex-usage/internal/model"
)

const (
	LatencyShortOutputMax = 400
	LatencyLongOutputMin  = 1000
	LatencyMaxAPIMs       = 600_000 // 10 minutes: excludes sleep/suspend gaps
)

type LatencyCursor struct {
	Path          string
	Size          int64
	ModifiedNanos int64
	Offset        int64
	SessionID     string
	ReqStartNanos int64
	Model         string
	ProjectPath   string
	Source        string
	AgentType     string
}

type LatencyRecord struct {
	SessionID       string
	ResponseID      string
	TurnID          string
	Model           string
	Source          string
	AgentType       string
	ProjectPath     string
	UsageAt         int64
	LocalDate       string
	APIMs           int64
	OutputTokens    int64
	ReasoningTokens int64
	InputTokens     int64
	CachedTokens    int64
}

type LatencyWindow struct {
	Requests             int64   `json:"requests"`
	MedianMs             int64   `json:"median_ms"`
	P90Ms                int64   `json:"p90_ms"`
	AvgMs                int64   `json:"avg_ms"`
	ShortRequests        int64   `json:"short_requests"`
	ShortMedianMs        int64   `json:"short_median_ms"`
	LongRequests         int64   `json:"long_requests"`
	LongOutputTokens     int64   `json:"long_output_tokens"`
	LongAPIMs            int64   `json:"long_api_ms"`
	LongTPS              float64 `json:"long_tps"`
	TotalOutputTokens    int64   `json:"total_output_tokens"`
	TotalReasoningTokens int64   `json:"total_reasoning_tokens"`
	TotalInputTokens     int64   `json:"total_input_tokens"`
	TotalCachedTokens    int64   `json:"total_cached_tokens"`
	TotalAPIMs           int64   `json:"total_api_ms"`
	OverallTPS           float64 `json:"overall_tps"`
	CacheHitRatio        float64 `json:"cache_hit_ratio"`
	OutputPerMin         float64 `json:"output_per_min"`
	InputPerMin          float64 `json:"input_per_min"`
	WindowSeconds        int64   `json:"window_seconds"`
}

type LatencyPoint struct {
	UsageAt      int64   `json:"usage_at"`
	APIMs        int64   `json:"api_ms"`
	OutputTokens int64   `json:"output_tokens"`
	InputTokens  int64   `json:"input_tokens"`
	CachedTokens int64   `json:"cached_tokens"`
	TPS          float64 `json:"tps"`
	Model        string  `json:"model,omitempty"`
}

type LatencyReport struct {
	Last10m       LatencyWindow  `json:"last_10m"`
	Last1h        LatencyWindow  `json:"last_1h"`
	Range         LatencyWindow  `json:"range"`
	LastRequestAt int64          `json:"last_request_at"`
	SeriesScope   string         `json:"series_scope"`
	Series        []LatencyPoint `json:"series"`
	TimeZone      string         `json:"time_zone"`
}

func migrateLatencies(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS response_latencies (
			session_id TEXT NOT NULL,
			response_id TEXT NOT NULL,
			turn_id TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			agent_type TEXT NOT NULL DEFAULT 'main',
			project_path TEXT NOT NULL DEFAULT '',
			usage_at INTEGER NOT NULL,
			local_date TEXT NOT NULL DEFAULT '',
			api_ms INTEGER NOT NULL,
			output_tokens INTEGER NOT NULL DEFAULT 0,
			reasoning_tokens INTEGER NOT NULL DEFAULT 0,
			input_tokens INTEGER NOT NULL DEFAULT 0,
			cached_tokens INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY(session_id, response_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_latencies_usage_at ON response_latencies(usage_at)`,
		`CREATE INDEX IF NOT EXISTS idx_latencies_local_date ON response_latencies(local_date)`,
		`CREATE TABLE IF NOT EXISTS latency_cursors (
			path TEXT PRIMARY KEY,
			size INTEGER NOT NULL DEFAULT 0,
			modified_nanos INTEGER NOT NULL DEFAULT 0,
			offset INTEGER NOT NULL DEFAULT 0,
			session_id TEXT NOT NULL DEFAULT '',
			req_start_nanos INTEGER NOT NULL DEFAULT 0,
			model TEXT NOT NULL DEFAULT '',
			project_path TEXT NOT NULL DEFAULT '',
			source TEXT NOT NULL DEFAULT '',
			agent_type TEXT NOT NULL DEFAULT 'main'
		)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetLatencyCursor(ctx context.Context, path string) (LatencyCursor, bool, error) {
	var c LatencyCursor
	err := s.writer().QueryRowContext(ctx, `SELECT path,size,modified_nanos,offset,session_id,req_start_nanos,model,project_path,source,agent_type FROM latency_cursors WHERE path=?`, path).
		Scan(&c.Path, &c.Size, &c.ModifiedNanos, &c.Offset, &c.SessionID, &c.ReqStartNanos, &c.Model, &c.ProjectPath, &c.Source, &c.AgentType)
	if errors.Is(err, sql.ErrNoRows) {
		return LatencyCursor{Path: path}, false, nil
	}
	return c, err == nil, err
}

func (s *Store) SaveLatencyBatch(ctx context.Context, cursor LatencyCursor, recs []LatencyRecord, resetSession string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if resetSession != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM response_latencies WHERE session_id=?`, resetSession); err != nil {
			return err
		}
	}
	if len(recs) > 0 {
		stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO response_latencies(
			session_id,response_id,turn_id,model,source,agent_type,project_path,
			usage_at,local_date,api_ms,output_tokens,reasoning_tokens,input_tokens,cached_tokens
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range recs {
			if _, err := stmt.ExecContext(ctx,
				r.SessionID, r.ResponseID, r.TurnID, r.Model, r.Source, r.AgentType, r.ProjectPath,
				r.UsageAt, r.LocalDate, r.APIMs, r.OutputTokens, r.ReasoningTokens, r.InputTokens, r.CachedTokens,
			); err != nil {
				return err
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO latency_cursors(
		path,size,modified_nanos,offset,session_id,req_start_nanos,model,project_path,source,agent_type
	) VALUES(?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(path) DO UPDATE SET
		size=excluded.size, modified_nanos=excluded.modified_nanos, offset=excluded.offset,
		session_id=excluded.session_id, req_start_nanos=excluded.req_start_nanos,
		model=excluded.model, project_path=excluded.project_path, source=excluded.source, agent_type=excluded.agent_type`,
		cursor.Path, cursor.Size, cursor.ModifiedNanos, cursor.Offset,
		cursor.SessionID, cursor.ReqStartNanos, cursor.Model, cursor.ProjectPath, cursor.Source, cursor.AgentType,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func latencyWhere(filter model.Filter, includeTime bool) (string, []any) {
	parts := []string{"api_ms>0", "api_ms<=600000"}
	var args []any
	if includeTime {
		if filter.SinceDate != "" {
			parts = append(parts, "local_date>=?")
			args = append(args, filter.SinceDate)
		} else if !filter.Since.IsZero() {
			parts = append(parts, "usage_at>=?")
			args = append(args, ceilUnixSecond(filter.Since))
		}
		if filter.UntilDate != "" {
			parts = append(parts, "local_date<?")
			args = append(args, filter.UntilDate)
		} else if !filter.Until.IsZero() {
			parts = append(parts, "usage_at<?")
			args = append(args, ceilUnixSecond(filter.Until))
		}
	}
	for col, val := range map[string]string{
		"model":        filter.Model,
		"source":       filter.Source,
		"agent_type":   filter.AgentType,
		"project_path": filter.Project,
		"session_id":   filter.SessionID,
	} {
		if val == "" {
			continue
		}
		parts = append(parts, col+"=?")
		args = append(args, val)
	}
	return strings.Join(parts, " AND "), args
}

type rawLatencyRow struct {
	usageAt         int64
	apiMs           int64
	outputTokens    int64
	reasoningTokens int64
	inputTokens     int64
	cachedTokens    int64
	model           string
}

func (s *Store) queryLatencyRows(ctx context.Context, where string, args []any) ([]rawLatencyRow, error) {
	rows, err := s.reader().QueryContext(ctx,
		`SELECT usage_at,api_ms,output_tokens,reasoning_tokens,input_tokens,cached_tokens,model FROM response_latencies WHERE `+where+` ORDER BY usage_at ASC`,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rawLatencyRow
	for rows.Next() {
		var r rawLatencyRow
		if err := rows.Scan(&r.usageAt, &r.apiMs, &r.outputTokens, &r.reasoningTokens, &r.inputTokens, &r.cachedTokens, &r.model); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func summarizeLatencyRows(rows []rawLatencyRow, fixedWindowSec int64) LatencyWindow {
	w := LatencyWindow{Requests: int64(len(rows))}
	if len(rows) == 0 {
		w.WindowSeconds = fixedWindowSec
		return w
	}
	allMs := make([]int64, 0, len(rows))
	shortMs := make([]int64, 0)
	var minAt, maxAt int64 = rows[0].usageAt, rows[0].usageAt
	for _, r := range rows {
		allMs = append(allMs, r.apiMs)
		w.TotalAPIMs += r.apiMs
		w.TotalOutputTokens += r.outputTokens
		w.TotalReasoningTokens += r.reasoningTokens
		w.TotalInputTokens += r.inputTokens
		w.TotalCachedTokens += r.cachedTokens
		if r.usageAt < minAt {
			minAt = r.usageAt
		}
		if r.usageAt > maxAt {
			maxAt = r.usageAt
		}
		if r.outputTokens <= LatencyShortOutputMax {
			shortMs = append(shortMs, r.apiMs)
		}
		if r.outputTokens >= LatencyLongOutputMin {
			w.LongRequests++
			w.LongOutputTokens += r.outputTokens
			w.LongAPIMs += r.apiMs
		}
	}
	sort.Slice(allMs, func(i, j int) bool { return allMs[i] < allMs[j] })
	w.MedianMs = percentileInt64(allMs, 0.50)
	w.P90Ms = percentileInt64(allMs, 0.90)
	w.AvgMs = w.TotalAPIMs / w.Requests
	if len(shortMs) > 0 {
		sort.Slice(shortMs, func(i, j int) bool { return shortMs[i] < shortMs[j] })
		w.ShortRequests = int64(len(shortMs))
		w.ShortMedianMs = percentileInt64(shortMs, 0.50)
	}
	if w.LongAPIMs > 0 {
		w.LongTPS = float64(w.LongOutputTokens) / (float64(w.LongAPIMs) / 1000.0)
	}
	if w.TotalAPIMs > 0 {
		w.OverallTPS = float64(w.TotalOutputTokens) / (float64(w.TotalAPIMs) / 1000.0)
	}
	if w.TotalInputTokens > 0 {
		w.CacheHitRatio = float64(w.TotalCachedTokens) / float64(w.TotalInputTokens)
	}
	spanSec := fixedWindowSec
	if spanSec <= 0 {
		spanSec = maxAt - minAt
		if spanSec < 60 {
			spanSec = 60
		}
	}
	w.WindowSeconds = spanSec
	mins := float64(spanSec) / 60.0
	w.OutputPerMin = float64(w.TotalOutputTokens) / mins
	w.InputPerMin = float64(w.TotalInputTokens) / mins
	return w
}

func percentileInt64(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func (s *Store) LatencyReport(ctx context.Context, filter model.Filter, now time.Time) (LatencyReport, error) {
	nowUnix := now.Unix()
	rep := LatencyReport{
		TimeZone: s.Location().String(),
		Series:   []LatencyPoint{},
	}

	baseWhere, baseArgs := latencyWhere(filter, false)
	var lastAt int64
	if err := s.reader().QueryRowContext(ctx, `SELECT COALESCE(MAX(usage_at),0) FROM response_latencies WHERE `+baseWhere, baseArgs...).Scan(&lastAt); err != nil {
		return rep, err
	}
	rep.LastRequestAt = lastAt

	w1hArgs := append(append([]any{}, baseArgs...), nowUnix-3600, nowUnix+60)
	rows1h, err := s.queryLatencyRows(ctx, baseWhere+` AND usage_at>=? AND usage_at<=?`, w1hArgs)
	if err != nil {
		return rep, err
	}
	var rows10m []rawLatencyRow
	cut10m := nowUnix - 600
	for _, r := range rows1h {
		if r.usageAt >= cut10m {
			rows10m = append(rows10m, r)
		}
	}
	rep.Last10m = summarizeLatencyRows(rows10m, 600)
	rep.Last1h = summarizeLatencyRows(rows1h, 3600)

	rangeWhere, rangeArgs := latencyWhere(filter, true)
	rowsRange, err := s.queryLatencyRows(ctx, rangeWhere, rangeArgs)
	if err != nil {
		return rep, err
	}
	rep.Range = summarizeLatencyRows(rowsRange, 0)

	// Prefer the most recent hour for the live sparkline; fall back to selected range.
	seriesSrc := rows1h
	rep.SeriesScope = "1h"
	if len(seriesSrc) < 2 {
		seriesSrc = rowsRange
		rep.SeriesScope = "range"
	}
	if len(seriesSrc) > 60 {
		seriesSrc = seriesSrc[len(seriesSrc)-60:]
	}
	rep.Series = make([]LatencyPoint, 0, len(seriesSrc))
	for _, r := range seriesSrc {
		tps := 0.0
		if r.apiMs > 0 {
			tps = float64(r.outputTokens) / (float64(r.apiMs) / 1000.0)
		}
		rep.Series = append(rep.Series, LatencyPoint{
			UsageAt:      r.usageAt,
			APIMs:        r.apiMs,
			OutputTokens: r.outputTokens,
			InputTokens:  r.inputTokens,
			CachedTokens: r.cachedTokens,
			TPS:          tps,
			Model:        r.model,
		})
	}
	return rep, nil
}
