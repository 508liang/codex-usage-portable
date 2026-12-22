package usage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/zJay26/codex-usage/internal/model"
	"github.com/zJay26/codex-usage/internal/store"
)

const latencyMaxRecordBytes = 256 << 10

type latencyMetaRecord struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type         string          `json:"type"`
		Role         string          `json:"role"`
		ID           string          `json:"id"`
		SessionID    string          `json:"session_id"`
		ThreadID     string          `json:"thread_id"`
		TurnID       string          `json:"turn_id"`
		ResponseID   string          `json:"response_id"`
		Model        string          `json:"model"`
		Cwd          string          `json:"cwd"`
		Originator   string          `json:"originator"`
		Source       json.RawMessage `json:"source"`
		ThreadSource string          `json:"thread_source"`
		Usage        tokenVector     `json:"usage"`
	} `json:"payload"`
}

func (s *Scanner) scanLatencies(ctx context.Context, home string, paths []string, metadata map[string]model.SessionInfo) {
	loc := s.Store.Location()
	for _, path := range paths {
		if ctx.Err() != nil {
			return
		}
		if !isRollout(path) {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		if err := s.scanLatencyFile(ctx, path, info, metadata[pathKey(path)], loc); err != nil {
			// Latency metrics are strictly best-effort telemetry; never abort token accounting.
			continue
		}
	}
}

func (s *Scanner) scanLatencyFile(ctx context.Context, path string, info os.FileInfo, meta model.SessionInfo, loc *time.Location) error {
	cursor, exists, err := s.Store.GetLatencyCursor(ctx, path)
	if err != nil {
		return err
	}
	size := info.Size()
	modNanos := info.ModTime().UnixNano()
	if exists && cursor.Size == size && cursor.ModifiedNanos == modNanos {
		return nil
	}

	compressed := compressedRollout(path)
	resetSession := ""
	startOffset := cursor.Offset
	if !exists || compressed || size < cursor.Offset {
		// Re-scan from byte 0 on new files, compressed files, or truncated rewrites.
		if exists && cursor.SessionID != "" && (compressed || size < cursor.Offset) {
			resetSession = cursor.SessionID
		}
		startOffset = 0
		cursor = store.LatencyCursor{
			Path:        path,
			SessionID:   meta.SessionID,
			Model:       meta.Model,
			ProjectPath: meta.ProjectPath,
			Source:      firstNonEmpty(meta.Source, meta.ThreadSource),
			AgentType:   firstNonEmpty(meta.AgentType, "main"),
		}
	}

	f, err := openRolloutInput(path, startOffset)
	if err != nil {
		return err
	}
	defer f.Close()

	var stream io.Reader = f
	if !compressed {
		stream = io.LimitReader(f, size-startOffset)
	}
	reader := bufio.NewReaderSize(stream, 64<<10)
	committed := startOffset
	var recs []store.LatencyRecord

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		head, consumed, complete, fullLine, err := readLatencyLine(reader, latencyMaxRecordBytes)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		if consumed == 0 && errors.Is(err, io.EOF) {
			break
		}
		if !complete {
			break
		}
		committed += consumed
		if len(head) > 0 {
			rec := processLatencyLine(head, fullLine, meta, &cursor, loc)
			if rec != nil {
				recs = append(recs, *rec)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
	}

	cursor.Size = size
	cursor.ModifiedNanos = modNanos
	cursor.Offset = committed
	return s.Store.SaveLatencyBatch(ctx, cursor, recs, resetSession)
}

// readLatencyLine keeps at most maxBytes of a line in memory while skipping
// arbitrary-length payloads (e.g., megabyte tool stdout dumps) in O(1) space.
func readLatencyLine(reader *bufio.Reader, maxBytes int) ([]byte, int64, bool, bool, error) {
	var head []byte
	var consumed int64
	truncated := false
	for {
		frag, err := reader.ReadSlice('\n')
		consumed += int64(len(frag))
		if !truncated {
			if len(head)+len(frag) <= maxBytes {
				head = append(head, frag...)
			} else {
				rem := maxBytes - len(head)
				if rem > 0 {
					head = append(head, frag[:rem]...)
				}
				truncated = true
			}
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF {
			if consumed == 0 {
				return nil, 0, false, false, io.EOF
			}
			// Treat a trailing line without '\n' as incomplete so incremental appends re-read it.
			if len(frag) == 0 || frag[len(frag)-1] != '\n' {
				return nil, consumed, false, !truncated, io.EOF
			}
			return bytes.TrimSpace(head), consumed, true, !truncated, io.EOF
		}
		if err != nil {
			return nil, consumed, false, false, err
		}
		return bytes.TrimSpace(head), consumed, true, !truncated, nil
	}
}

func processLatencyLine(head []byte, fullLine bool, meta model.SessionInfo, cursor *store.LatencyCursor, loc *time.Location) *store.LatencyRecord {
	isTUR := bytes.Contains(head, []byte(`"token_usage_record"`))
	isMeta := bytes.Contains(head, []byte(`"session_meta"`))
	isTurn := bytes.Contains(head, []byte(`"turn_context"`))
	isToolOut := bytes.Contains(head, []byte(`"custom_tool_call_output"`)) ||
		bytes.Contains(head, []byte(`"function_call_output"`)) ||
		bytes.Contains(head, []byte(`"local_shell_call_output"`))
	isStart := bytes.Contains(head, []byte(`"task_started"`)) ||
		bytes.Contains(head, []byte(`"user_message"`))
	isMsg := bytes.Contains(head, []byte(`"response_item"`)) && bytes.Contains(head, []byte(`"message"`))
	if !isTUR && !isMeta && !isTurn && !isToolOut && !isStart && !isMsg {
		return nil
	}

	if fullLine && (isTUR || isMeta || isTurn) {
		var r latencyMetaRecord
		if json.Unmarshal(head, &r) == nil {
			switch r.Type {
			case "session_meta":
				cand := firstNonEmpty(r.Payload.ID, r.Payload.SessionID)
				if cursor.SessionID == "" {
					cursor.SessionID = firstNonEmpty(cand, meta.SessionID)
				} else if cand != "" && cand != cursor.SessionID {
					return nil
				}
				cursor.ProjectPath = firstNonEmpty(r.Payload.Cwd, cursor.ProjectPath, meta.ProjectPath)
				cursor.Source = firstNonEmpty(r.Payload.Originator, rawText(r.Payload.Source), r.Payload.ThreadSource, cursor.Source, meta.Source)
				cursor.AgentType = model.ClassifyAgent(cursor.Source, rawText(r.Payload.Source), r.Payload.ThreadSource, meta.ThreadSource)
				return nil
			case "turn_context":
				cursor.Model = firstNonEmpty(r.Payload.Model, cursor.Model, meta.Model)
				cursor.ProjectPath = firstNonEmpty(r.Payload.Cwd, cursor.ProjectPath, meta.ProjectPath)
				return nil
			case "token_usage_record":
				if cursor.SessionID == "" && r.Payload.ThreadID != "" {
					cursor.SessionID = r.Payload.ThreadID
				}
				if r.Payload.ThreadID != "" && cursor.SessionID != "" && r.Payload.ThreadID != cursor.SessionID {
					return nil
				}
				at, err := parseTimestamp(r.Timestamp)
				if err != nil {
					return nil
				}
				modelName := firstNonEmpty(r.Payload.Model, cursor.Model, meta.Model)
				if modelName != "" {
					cursor.Model = modelName
				}
				startNanos := cursor.ReqStartNanos
				cursor.ReqStartNanos = 0
				if startNanos <= 0 || r.Payload.ResponseID == "" || r.Payload.ThreadID == "" {
					return nil
				}
				apiMs := (at.UnixNano() - startNanos) / int64(time.Millisecond)
				if apiMs <= 0 || apiMs > store.LatencyMaxAPIMs {
					return nil
				}
				u := r.Payload.Usage.usage()
				localDate := at.In(loc).Format("2006-01-02")
				return &store.LatencyRecord{
					SessionID:       r.Payload.ThreadID,
					ResponseID:      r.Payload.ResponseID,
					TurnID:          r.Payload.TurnID,
					Model:           modelName,
					Source:          firstNonEmpty(cursor.Source, meta.Source, meta.ThreadSource),
					AgentType:       firstNonEmpty(cursor.AgentType, meta.AgentType, "main"),
					ProjectPath:     firstNonEmpty(cursor.ProjectPath, meta.ProjectPath),
					UsageAt:         at.Unix(),
					LocalDate:       localDate,
					APIMs:           apiMs,
					OutputTokens:    u.Output,
					ReasoningTokens: u.ReasoningOutput,
					InputTokens:     u.Input,
					CachedTokens:    u.CachedInput,
				}
			}
		}
	}

	// For potentially huge lines (tool output dumps, user prompts with pasted logs),
	// extract top-level "timestamp", "type", "payload.type", and optional "role" from the head slice.
	payloadIdx := bytes.Index(head, []byte(`"payload"`))
	if payloadIdx < 0 {
		return nil
	}
	envHead := head[:payloadIdx]
	tsStr := extractJSONStringField(envHead, `"timestamp"`)
	topType := extractJSONStringField(envHead, `"type"`)
	if tsStr == "" || topType == "" {
		return nil
	}
	pHead := head[payloadIdx:]
	if len(pHead) > 1024 {
		pHead = pHead[:1024]
	}
	subType := extractJSONStringField(pHead, `"type"`)
	isTrigger := false
	switch topType {
	case "response_item":
		if subType == "custom_tool_call_output" || subType == "function_call_output" || subType == "local_shell_call_output" {
			isTrigger = true
		} else if subType == "message" && extractJSONStringField(pHead, `"role"`) == "user" {
			isTrigger = true
		}
	case "event_msg":
		if subType == "task_started" || subType == "user_message" {
			isTrigger = true
		}
	}
	if !isTrigger {
		return nil
	}
	at, err := parseTimestamp(tsStr)
	if err != nil {
		return nil
	}
	cursor.ReqStartNanos = at.UnixNano()
	return nil
}

func extractJSONStringField(src []byte, keyLiteral string) string {
	key := []byte(keyLiteral)
	idx := bytes.Index(src, key)
	if idx < 0 {
		return ""
	}
	i := idx + len(key)
	for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
		i++
	}
	if i >= len(src) || src[i] != ':' {
		return ""
	}
	i++
	for i < len(src) && (src[i] == ' ' || src[i] == '\t') {
		i++
	}
	if i >= len(src) || src[i] != '"' {
		return ""
	}
	i++
	start := i
	for i < len(src) {
		if src[i] == '\\' {
			i += 2
			continue
		}
		if src[i] == '"' {
			return string(src[start:i])
		}
		i++
	}
	return ""
}
