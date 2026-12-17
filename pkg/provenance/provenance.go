// Package provenance writes a privacy-conscious, append-only JSONL audit
// trail for every LLM-backed development action: which provider and exact
// model answered, under which approval state, for which agent/session/task,
// in which repository/worktree/commit, and why the model changed.
//
// Prompt and response content, API keys, tokens and passwords are never
// written. Free-form fields are sanitized and truncated.
package provenance

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Switch describes one model/provider change during a request.
type Switch struct {
	Time           time.Time `json:"time"`
	FromProvider   string    `json:"from_provider,omitempty"`
	FromModel      string    `json:"from_model,omitempty"`
	ToProvider     string    `json:"to_provider,omitempty"`
	ToModel        string    `json:"to_model,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	ApprovalStatus string    `json:"approval_status,omitempty"`
}

// Record is one provenance event. Omitted fields mean "not provided".
type Record struct {
	ID               string         `json:"id"`
	Type             string         `json:"type"` // inference, model_switch, code_change, test_run, review, action
	Time             time.Time      `json:"time"`
	Provider         string         `json:"provider,omitempty"`
	RequestedModel   string         `json:"requested_model,omitempty"`
	UsedModel        string         `json:"used_model,omitempty"`
	ModelID          string         `json:"model_id,omitempty"`
	ModelVersion     string         `json:"model_version,omitempty"`
	ReasoningConfig  map[string]any `json:"reasoning_config,omitempty"`
	ApprovalStatus   string         `json:"approval_status,omitempty"`
	BenchmarkRunID   string         `json:"benchmark_run_id,omitempty"`
	AgentID          string         `json:"agent_id,omitempty"`
	AgentProfile     string         `json:"agent_profile,omitempty"`
	SessionID        string         `json:"session_id,omitempty"`
	TaskID           string         `json:"task_id,omitempty"`
	ParentTaskID     string         `json:"parent_task_id,omitempty"`
	Repository       string         `json:"repository,omitempty"`
	Worktree         string         `json:"worktree,omitempty"`
	Files            []string       `json:"files,omitempty"`
	Commit           string         `json:"commit,omitempty"`
	ToolCalls        []string       `json:"tool_calls,omitempty"`
	TestResults      []string       `json:"test_results,omitempty"`
	ReviewerResults  []string       `json:"reviewer_results,omitempty"`
	ModelSwitches    []Switch       `json:"model_switches,omitempty"`
	SwitchReason     string         `json:"switch_reason,omitempty"`
	StatusCode       int            `json:"status_code,omitempty"`
	Outcome          string         `json:"outcome,omitempty"`
	DurationMs       int64          `json:"duration_ms,omitempty"`
	PromptTokens     int            `json:"prompt_tokens,omitempty"`
	CompletionTokens int            `json:"completion_tokens,omitempty"`
	Error            string         `json:"error,omitempty"`
	Client           string         `json:"client,omitempty"`
	Metadata         map[string]any `json:"metadata,omitempty"`
}

// Logger appends records as JSON lines with size-based rotation.
type Logger struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	f        *os.File
	size     int64
}

// DefaultMaxBytes is the size at which provenance.jsonl rotates to .1.
const DefaultMaxBytes int64 = 20 << 20

// Open opens (creating if needed) a provenance log. Empty path disables
// logging and returns a usable no-op logger.
func Open(path string, maxBytes int64) (*Logger, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	l := &Logger{path: expandHome(path), maxBytes: maxBytes}
	if strings.TrimSpace(path) == "" {
		return l, nil
	}
	if err := l.openFile(); err != nil {
		return nil, err
	}
	return l, nil
}

func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func (l *Logger) openFile() error {
	if l.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return fmt.Errorf("creating provenance dir: %w", err)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("opening provenance log: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f = f
	l.size = st.Size()
	return nil
}

// Enabled reports whether records are written to disk.
func (l *Logger) Enabled() bool {
	return l != nil && l.path != "" && l.f != nil
}

// Close closes the underlying file.
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// Path returns the log file path (empty when disabled).
func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Write appends one sanitized record.
func (l *Logger) Write(rec Record) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	rec = SanitizeRecord(rec)
	if rec.ID == "" {
		rec.ID = newID()
	}
	if rec.Time.IsZero() {
		rec.Time = time.Now().UTC()
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if l.size > 0 && l.size+int64(len(line)) > l.maxBytes {
		if err := l.rotateLocked(); err != nil {
			return err
		}
	}
	n, err := l.f.Write(line)
	l.size += int64(n)
	return err
}

func (l *Logger) rotateLocked() error {
	l.f.Close()
	l.f = nil
	_ = os.Rename(l.path, l.path+".1")
	return l.openFile()
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// ---------------------------------------------------------------------------
// Sanitization: never persist credentials or unbounded free text.
// ---------------------------------------------------------------------------

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-~+/=]+`),
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{8,}`),
	regexp.MustCompile(`\bgsk_[A-Za-z0-9_\-]{8,}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{8,}`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{8,}`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9\-]{8,}`),
	regexp.MustCompile(`(?i)(api[_-]?key|token|password|secret)\s*[:=]\s*\S+`),
}

// Sanitize removes credential-like substrings and truncates long text.
func Sanitize(s string, max int) string {
	if max <= 0 {
		max = 200
	}
	out := strings.TrimSpace(s)
	for _, re := range secretPatterns {
		out = re.ReplaceAllString(out, "[redacted]")
	}
	// Newlines could forge extra fields in reports; collapse them.
	out = strings.ReplaceAll(out, "\n", " ")
	out = strings.ReplaceAll(out, "\r", " ")
	if r := []rune(out); len(r) > max {
		out = string(r[:max]) + "…"
	}
	return out
}

// SanitizeRecord applies sanitization and length limits to every free-form
// field so a careless caller cannot leak secrets or bloat the log.
func SanitizeRecord(r Record) Record {
	r.ID = Sanitize(r.ID, 64)
	r.Type = Sanitize(r.Type, 40)
	r.Provider = Sanitize(r.Provider, 80)
	r.RequestedModel = Sanitize(r.RequestedModel, 160)
	r.UsedModel = Sanitize(r.UsedModel, 160)
	r.ModelID = Sanitize(r.ModelID, 160)
	r.ModelVersion = Sanitize(r.ModelVersion, 80)
	r.ApprovalStatus = Sanitize(r.ApprovalStatus, 40)
	r.BenchmarkRunID = Sanitize(r.BenchmarkRunID, 120)
	r.AgentID = Sanitize(r.AgentID, 120)
	r.AgentProfile = Sanitize(r.AgentProfile, 120)
	r.SessionID = Sanitize(r.SessionID, 120)
	r.TaskID = Sanitize(r.TaskID, 120)
	r.ParentTaskID = Sanitize(r.ParentTaskID, 120)
	r.Repository = Sanitize(r.Repository, 200)
	r.Worktree = Sanitize(r.Worktree, 240)
	r.Commit = Sanitize(r.Commit, 80)
	r.SwitchReason = Sanitize(r.SwitchReason, 200)
	r.Outcome = Sanitize(r.Outcome, 60)
	r.Error = Sanitize(r.Error, 240)
	r.Client = Sanitize(r.Client, 120)
	r.Files = sanitizeSlice(r.Files, 200, 200)
	r.ToolCalls = sanitizeSlice(r.ToolCalls, 120, 80)
	r.TestResults = sanitizeSlice(r.TestResults, 100, 200)
	r.ReviewerResults = sanitizeSlice(r.ReviewerResults, 100, 200)
	for i := range r.ModelSwitches {
		sw := &r.ModelSwitches[i]
		sw.FromProvider = Sanitize(sw.FromProvider, 80)
		sw.FromModel = Sanitize(sw.FromModel, 160)
		sw.ToProvider = Sanitize(sw.ToProvider, 80)
		sw.ToModel = Sanitize(sw.ToModel, 160)
		sw.Reason = Sanitize(sw.Reason, 160)
		sw.ApprovalStatus = Sanitize(sw.ApprovalStatus, 40)
	}
	return r
}

func sanitizeSlice(in []string, maxItems, maxLen int) []string {
	if len(in) == 0 {
		return nil
	}
	if len(in) > maxItems {
		in = in[:maxItems]
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, Sanitize(s, maxLen))
	}
	return out
}

// Headers used by harnesses to attach provenance to an inference request.
const (
	HeaderAgentID      = "X-Agent-Id"
	HeaderAgentProfile = "X-Agent-Profile"
	HeaderSessionID    = "X-Session-Id"
	HeaderTaskID       = "X-Task-Id"
	HeaderParentTaskID = "X-Parent-Task-Id"
	HeaderRepository   = "X-Repository"
	HeaderWorktree     = "X-Git-Worktree"
	HeaderCommit       = "X-Commit"
	HeaderToolCall     = "X-Tool-Call"
)

// ContextFromRequest extracts provenance identity headers from an incoming
// inference request. Headers are untrusted client input; values are sanitized.
func ContextFromRequest(r *http.Request) Record {
	if r == nil {
		return Record{}
	}
	get := func(name string) string { return Sanitize(r.Header.Get(name), 200) }
	return Record{
		AgentID:      get(HeaderAgentID),
		AgentProfile: get(HeaderAgentProfile),
		SessionID:    get(HeaderSessionID),
		TaskID:       get(HeaderTaskID),
		ParentTaskID: get(HeaderParentTaskID),
		Repository:   get(HeaderRepository),
		Worktree:     get(HeaderWorktree),
		Commit:       get(HeaderCommit),
		Client:       Sanitize(r.UserAgent(), 120),
	}
}

// ReadRecent returns up to limit newest records, optionally filtered. The
// returned slice is chronological (oldest first) so callers can tail it.
func ReadRecent(path string, limit int, filter func(Record) bool) ([]Record, error) {
	if limit <= 0 {
		limit = 100
	}
	f, err := os.Open(expandHome(path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Record{}, nil
		}
		return nil, err
	}
	defer f.Close()
	var records []Record
	sc := bufio.NewScanner(f)
	// Provenance lines can carry several KB of metadata.
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue // skip a corrupt line rather than losing the log
		}
		if filter != nil && !filter(rec) {
			continue
		}
		records = append(records, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(records) > limit {
		records = records[len(records)-limit:]
	}
	return records, nil
}
