package provenance

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeRedactsSecrets(t *testing.T) {
	in := "Authorization: Bearer abc.def-123 sk-1234567890abcdef gsk_abcdefghijk AIzaSyABCDEFGHIJKLMNOP gh p_1234567890 password=hunter2"
	out := Sanitize(in, 500)
	for _, bad := range []string{"abc.def-123", "sk-1234567890abcdef", "gsk_abcdefghijk", "AIzaSyABCDEFGHIJKLMNOP", "hunter2"} {
		if strings.Contains(out, bad) {
			t.Fatalf("secret %q leaked in %q", bad, out)
		}
	}
	if !strings.Contains(out, "[redacted]") {
		t.Fatalf("expected redaction marker in %q", out)
	}
	long := strings.Repeat("x", 1000)
	if got := Sanitize(long, 50); len([]rune(got)) != 51 {
		t.Fatalf("expected truncation to 51 runes, got %d", len([]rune(got)))
	}
}

func TestLoggerWriteReadAndRotate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "provenance.jsonl")
	l, err := Open(path, 300)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if !l.Enabled() {
		t.Fatal("logger should be enabled")
	}
	rec := Record{
		Type: "inference", Provider: "groq", ModelID: "llama-3.3-70b-versatile",
		UsedModel: "llama-3.3-70b-versatile", ApprovalStatus: "PASSED",
		AgentID: "agent-1", SessionID: "sess-1", TaskID: "task-1",
		Repository: "org/repo", Commit: "abc123",
		Files: []string{"main.go"}, SwitchReason: "429 token=secretvalue",
	}
	for i := 0; i < 5; i++ {
		if err := l.Write(rec); err != nil {
			t.Fatal(err)
		}
	}
	// Rotation keeps the current file bounded and moves older lines to .1.
	if _, err := filepath.Glob(path + ".1"); err != nil {
		t.Fatal(err)
	}
	recs, err := ReadRecent(path, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) == 0 || recs[0].AgentID != "agent-1" || recs[0].ID == "" {
		t.Fatalf("unexpected records: %+v", recs)
	}
	if strings.Contains(recs[0].SwitchReason, "secretvalue") {
		t.Fatal("secret leaked into persisted record")
	}
	// Filter works.
	if got, _ := ReadRecent(path, 100, func(r Record) bool { return r.Provider == "other" }); len(got) != 0 {
		t.Fatal("filter should exclude records")
	}
}

func TestDisabledLoggerAndMissingFile(t *testing.T) {
	l, err := Open("", 0)
	if err != nil || l.Enabled() {
		t.Fatal("empty path must disable logger")
	}
	if err := l.Write(Record{Type: "inference"}); err != nil {
		t.Fatal("disabled logger must be a no-op")
	}
	recs, err := ReadRecent(filepath.Join(t.TempDir(), "absent.jsonl"), 10, nil)
	if err != nil || len(recs) != 0 {
		t.Fatalf("missing file must return empty slice: %v %v", recs, err)
	}
}

func TestContextFromRequest(t *testing.T) {
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.Header.Set(HeaderAgentID, "agent-x")
	r.Header.Set(HeaderSessionID, "session-y")
	r.Header.Set(HeaderTaskID, "task-z")
	r.Header.Set(HeaderRepository, "org/repo")
	r.Header.Set(HeaderCommit, "deadbeef")
	r.Header.Set("User-Agent", "test-harness/1.0")
	rec := ContextFromRequest(r)
	if rec.AgentID != "agent-x" || rec.SessionID != "session-y" || rec.TaskID != "task-z" ||
		rec.Repository != "org/repo" || rec.Commit != "deadbeef" || rec.Client != "test-harness/1.0" {
		t.Fatalf("headers not extracted: %+v", rec)
	}
}
