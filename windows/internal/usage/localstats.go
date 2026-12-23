package usage

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func readIncrementalLines(path string, offsets map[string]int64, size int64) [][]byte {
	offset := offsets[path]
	if size < offset {
		offset = 0
	}
	if size <= offset {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(f)
	if err != nil || len(data) == 0 {
		return nil
	}
	lastNL := bytes.LastIndexByte(data, '\n')
	if lastNL < 0 {
		return nil
	}
	offsets[path] = offset + int64(lastNL+1)
	return bytes.Split(data[:lastNL], []byte{'\n'})
}

func jsonInt(m map[string]any, key string) int {
	if m == nil {
		return 0
	}
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return 0
}

// --- Claude Code Local Stats ---

type ClaudeLocalStats struct {
	root    string
	offsets map[string]int64
	records map[string]UsageRecord
}

func NewClaudeLocalStats(root string) *ClaudeLocalStats {
	return &ClaudeLocalStats{
		root:    root,
		offsets: make(map[string]int64),
		records: make(map[string]UsageRecord),
	}
}

func (s *ClaudeLocalStats) Scan(now time.Time) LocalSummary {
	cutoff := now.Add(-7 * 24 * time.Hour)
	marker := []byte(`"usage"`)
	_ = filepath.WalkDir(s.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			return nil
		}
		for _, line := range readIncrementalLines(path, s.offsets, info.Size()) {
			if bytes.Contains(line, marker) {
				s.parseLine(line, cutoff)
			}
		}
		return nil
	})
	for k, r := range s.records {
		if r.Date.Before(cutoff) {
			delete(s.records, k)
		}
	}
	return SummarizeRecords(s.records, now)
}

func (s *ClaudeLocalStats) parseLine(line []byte, cutoff time.Time) {
	var obj map[string]any
	if err := json.Unmarshal(line, &obj); err != nil {
		return
	}
	if obj["type"] != "assistant" {
		return
	}
	msg, _ := obj["message"].(map[string]any)
	if msg == nil {
		return
	}
	id, _ := msg["id"].(string)
	model, _ := msg["model"].(string)
	if id == "" || model == "" || model == "<synthetic>" {
		return
	}
	u, _ := msg["usage"].(map[string]any)
	if u == nil {
		return
	}
	ts, _ := obj["timestamp"].(string)
	date := ParseISO8601(ts)
	if date == nil || date.Before(cutoff) {
		return
	}
	cc, _ := u["cache_creation"].(map[string]any)
	write5m := jsonInt(u, "cache_creation_input_tokens")
	write1h := 0
	if cc != nil {
		write5m = jsonInt(cc, "ephemeral_5m_input_tokens")
		write1h = jsonInt(cc, "ephemeral_1h_input_tokens")
	}
	s.records[id] = UsageRecord{
		Date:    *date,
		Model:   strings.ReplaceAll(model, "[1m]", ""),
		Input:   jsonInt(u, "input_tokens"),
		Output:  jsonInt(u, "output_tokens"),
		Write5m: write5m,
		Write1h: write1h,
		Read:    jsonInt(u, "cache_read_input_tokens"),
	}
}

// --- Antigravity Local Stats ---

type AntigravityLocalStats struct {
	roots   []string
	offsets map[string]int64
	records map[string]UsageRecord
}

func NewAntigravityLocalStats(roots []string) *AntigravityLocalStats {
	return &AntigravityLocalStats{
		roots:   roots,
		offsets: make(map[string]int64),
		records: make(map[string]UsageRecord),
	}
}

func (s *AntigravityLocalStats) Scan(now time.Time) LocalSummary {
	cutoff := now.Add(-7 * 24 * time.Hour)
	marker := []byte(`"input_tokens"`)
	for _, root := range s.roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			p := filepath.Join(root, e.Name(), ".system_generated", "logs", "transcript.jsonl")
			info, err := os.Stat(p)
			if err != nil || info.ModTime().Before(cutoff) {
				continue
			}
			for _, line := range readIncrementalLines(p, s.offsets, info.Size()) {
				if bytes.Contains(line, marker) {
					s.parseLine(line, e.Name(), cutoff)
				}
			}
		}
	}
	for k, r := range s.records {
		if r.Date.Before(cutoff) {
			delete(s.records, k)
		}
	}
	return SummarizeRecords(s.records, now)
}

func normalizeAgModel(raw string) string {
	for _, suf := range []string{"-none", "-low", "-medium", "-high", "-xhigh", "-max"} {
		if strings.HasSuffix(raw, suf) {
			return strings.TrimSuffix(raw, suf)
		}
	}
	return raw
}

func (s *AntigravityLocalStats) parseLine(line []byte, convID string, cutoff time.Time) {
	var obj map[string]any
	if err := json.Unmarshal(line, &obj); err != nil {
		return
	}
	rawModel, _ := obj["model"].(string)
	ts, _ := obj["created_at"].(string)
	if rawModel == "" || ts == "" {
		return
	}
	date := ParseISO8601(ts)
	if date == nil || date.Before(cutoff) {
		return
	}
	input := jsonInt(obj, "input_tokens")
	output := jsonInt(obj, "output_tokens")
	read := jsonInt(obj, "cache_read_tokens")
	write := jsonInt(obj, "cache_write_tokens")
	if input+output+read+write <= 0 {
		return
	}
	step := -1
	if v, ok := obj["step_index"].(float64); ok {
		step = int(v)
	}
	key := convID + ":" + string(rune(step)) + ":" + ts
	if step >= 0 {
		key = convID + ":" + strconvItoa(step) + ":" + ts
	}
	s.records[key] = UsageRecord{
		Date:    *date,
		Model:   normalizeAgModel(rawModel),
		Input:   input,
		Output:  output,
		Write5m: write,
		Read:    read,
	}
}

func strconvItoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}

// --- Codex Local Stats ---

type CodexLocalStats struct {
	roots           []string
	offsets         map[string]int64
	lastModelByFile map[string]string
	records         map[string]UsageRecord
}

func NewCodexLocalStats(roots []string) *CodexLocalStats {
	return &CodexLocalStats{
		roots:           roots,
		offsets:         make(map[string]int64),
		lastModelByFile: make(map[string]string),
		records:         make(map[string]UsageRecord),
	}
}

func (s *CodexLocalStats) Scan(now time.Time) LocalSummary {
	cutoff := now.Add(-7 * 24 * time.Hour)
	turnMarker := []byte(`"turn_context"`)
	usageMarker := []byte(`"token_usage_record"`)
	for _, root := range s.roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
				return nil
			}
			info, err := d.Info()
			if err != nil || info.ModTime().Before(cutoff) {
				return nil
			}
			if info.Size() < s.offsets[path] {
				delete(s.lastModelByFile, path)
			}
			for _, line := range readIncrementalLines(path, s.offsets, info.Size()) {
				if bytes.Contains(line, turnMarker) {
					s.parseTurnContext(line, path)
				} else if bytes.Contains(line, usageMarker) {
					s.parseUsageRecord(line, path, cutoff)
				}
			}
			return nil
		})
	}
	for k, r := range s.records {
		if r.Date.Before(cutoff) {
			delete(s.records, k)
		}
	}
	return SummarizeRecords(s.records, now)
}

func (s *CodexLocalStats) parseTurnContext(line []byte, path string) {
	var obj map[string]any
	if err := json.Unmarshal(line, &obj); err != nil {
		return
	}
	if obj["type"] != "turn_context" {
		return
	}
	payload, _ := obj["payload"].(map[string]any)
	if payload == nil {
		return
	}
	if model, _ := payload["model"].(string); model != "" {
		s.lastModelByFile[path] = model
	}
}

func (s *CodexLocalStats) parseUsageRecord(line []byte, path string, cutoff time.Time) {
	var obj map[string]any
	if err := json.Unmarshal(line, &obj); err != nil {
		return
	}
	if obj["type"] != "token_usage_record" {
		return
	}
	payload, _ := obj["payload"].(map[string]any)
	if payload == nil {
		return
	}
	u, _ := payload["usage"].(map[string]any)
	if u == nil {
		return
	}
	ts, _ := obj["timestamp"].(string)
	date := ParseISO8601(ts)
	if date == nil || date.Before(cutoff) {
		return
	}
	rawInput := jsonInt(u, "input_tokens")
	cachedRead := jsonInt(u, "cached_input_tokens")
	cacheWrite := jsonInt(u, "cache_write_input_tokens")
	uncachedInput := rawInput - cachedRead - cacheWrite
	if uncachedInput < 0 {
		uncachedInput = 0
	}
	output := jsonInt(u, "output_tokens")
	if uncachedInput+cachedRead+cacheWrite+output <= 0 {
		return
	}
	id, _ := payload["response_id"].(string)
	if id == "" {
		turnID, _ := payload["turn_id"].(string)
		if turnID == "" {
			turnID = path
		}
		id = turnID + ":" + strconvItoa(jsonInt(obj, "ordinal"))
	}
	model, _ := payload["model"].(string)
	if model == "" {
		model = s.lastModelByFile[path]
	}
	if model == "" {
		model = "codex"
	}
	s.records[id] = UsageRecord{
		Date:    *date,
		Model:   model,
		Input:   uncachedInput,
		Output:  output,
		Write5m: cacheWrite,
		Read:    cachedRead,
	}
}

// --- Gemini Web Local Stats (JSONL synced from browser extension) ---

type GeminiWebStore struct {
	mu          sync.Mutex
	filePath    string
	records     map[string]UsageRecord
	rateLimited map[string]time.Time
	loaded      bool
}

func NewGeminiWebStore(filePath string) *GeminiWebStore {
	return &GeminiWebStore{
		filePath:    filePath,
		records:     make(map[string]UsageRecord),
		rateLimited: make(map[string]time.Time),
	}
}

func (g *GeminiWebStore) Load() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
}

func (g *GeminiWebStore) loadLocked() {
	if g.loaded {
		return
	}
	g.loaded = true
	data, err := os.ReadFile(g.filePath)
	if err != nil {
		return
	}
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var ev GeminiWebEvent
		if err := json.Unmarshal(line, &ev); err != nil || ev.ID == "" {
			continue
		}
		g.applyEventLocked(ev)
	}
}

func (g *GeminiWebStore) applyEventLocked(ev GeminiWebEvent) bool {
	if _, exists := g.records[ev.ID]; exists {
		return false
	}
	t := ParseISO8601(ev.Timestamp)
	if t == nil {
		now := time.Now()
		t = &now
	}
	model := strings.TrimSpace(ev.Model)
	if model == "" {
		model = "gemini-web"
	}
	g.records[ev.ID] = UsageRecord{
		Date:   *t,
		Model:  model,
		Input:  maxInt(0, ev.InputTokens),
		Output: maxInt(0, ev.OutputTokens),
	}
	if ev.RateLimited {
		g.rateLimited[ev.ID] = *t
	}
	return true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// Ingest appends new deduplicated events to the JSONL file and returns how many were newly added.
func (g *GeminiWebStore) Ingest(events []GeminiWebEvent) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()

	var newlyAdded []GeminiWebEvent
	for _, ev := range events {
		if ev.ID == "" {
			continue
		}
		if g.applyEventLocked(ev) {
			newlyAdded = append(newlyAdded, ev)
		}
	}
	if len(newlyAdded) == 0 {
		return 0, nil
	}
	if err := os.MkdirAll(filepath.Dir(g.filePath), 0o700); err != nil {
		return len(newlyAdded), err
	}
	f, err := os.OpenFile(g.filePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return len(newlyAdded), err
	}
	defer f.Close()
	for _, ev := range newlyAdded {
		b, err := json.Marshal(ev)
		if err != nil {
			continue
		}
		_, _ = f.Write(append(b, '\n'))
	}
	return len(newlyAdded), nil
}

func (g *GeminiWebStore) Summary(now time.Time) LocalSummary {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.loadLocked()
	cutoff := now.Add(-7 * 24 * time.Hour)
	for k, r := range g.records {
		if r.Date.Before(cutoff) {
			delete(g.records, k)
		}
	}
	rlCount := 0
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for k, t := range g.rateLimited {
		if t.Before(cutoff) {
			delete(g.rateLimited, k)
			continue
		}
		if !t.Before(startOfToday) {
			rlCount++
		}
	}
	sum := SummarizeRecords(g.records, now)
	sum.RateLimited = rlCount
	return sum
}
