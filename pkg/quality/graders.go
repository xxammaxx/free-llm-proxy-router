package quality

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var fenceRe = regexp.MustCompile("(?s)```(?:go)?\\s*\\n(.*?)```")
var letterRe = regexp.MustCompile(`(?i)\b([A-D])\b`)

// extractCode pulls the first fenced code block (preferring ```go) out of a
// model response. Without fences it returns the trimmed response.
func extractCode(content string) string {
	trimmed := strings.TrimSpace(content)
	// Prefer an explicitly tagged ```go block.
	goFence := regexp.MustCompile("(?s)```go\\s*\\n(.*?)```")
	if m := goFence.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	if m := fenceRe.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return trimmed
}

func extractAnswer(re *regexp.Regexp, content string) string {
	if m := re.FindStringSubmatch(content); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func extractLetter(content string) string {
	trimmed := strings.TrimSpace(content)
	trimmed = strings.Trim(trimmed, "`*_ \n\t")
	if len(trimmed) == 1 {
		u := strings.ToUpper(trimmed)
		if u >= "A" && u <= "D" {
			return u
		}
	}
	// "ANSWER: B" / "Answer: B" first
	ansRe := regexp.MustCompile(`(?i)answer\s*[:：]\s*\(?([A-D])\)?`)
	if m := ansRe.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	if m := letterRe.FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	if m := regexp.MustCompile(`(?m)^\s*\(?([A-D])\)?[\).:\s]`).FindStringSubmatch(trimmed); len(m) == 2 {
		return strings.ToUpper(m[1])
	}
	return ""
}

// extractNumber reads "ANSWER: <number>" or falls back to the last number.
func extractNumber(content string) (float64, bool) {
	ansRe := regexp.MustCompile(`(?i)answer\s*[:：]\s*(-?\d+(?:\.\d+)?)`)
	if m := ansRe.FindStringSubmatch(content); len(m) == 2 {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return v, true
		}
	}
	nums := regexp.MustCompile(`-?\d+(?:\.\d+)?`).FindAllString(content, -1)
	if len(nums) == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(nums[len(nums)-1], 64)
	return v, err == nil
}

// extractLineSet parses a JSON array of line numbers or objects with a "line"
// field (optionally wrapped in {"lines": [...]}). It also accepts a raw JSON
// object/array inside a fenced code block.
func extractLineSet(content string) (map[int]bool, bool) {
	s := strings.TrimSpace(content)
	if m := fenceRe.FindStringSubmatch(s); len(m) == 2 {
		s = strings.TrimSpace(m[1])
	}
	start := strings.IndexAny(s, "[{")
	end := strings.LastIndexAny(s, "]}")
	if start < 0 || end <= start {
		return nil, false
	}
	raw := s[start : end+1]
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil, false
	}
	out := map[int]bool{}
	addNum := func(f float64) { out[int(f)] = true }
	var walk func(any) bool
	walk = func(x any) bool {
		switch t := x.(type) {
		case float64:
			addNum(t)
			return true
		case []any:
			ok := false
			for _, e := range t {
				if walk(e) {
					ok = true
				}
			}
			return ok
		case map[string]any:
			for _, key := range []string{"line", "line_number", "lineno"} {
				if f, ok := t[key].(float64); ok {
					addNum(f)
					return true
				}
			}
			for _, key := range []string{"lines", "bugs", "issues", "vulnerabilities"} {
				if sub, ok := t[key]; ok {
					if walk(sub) {
						return true
					}
				}
			}
		}
		return false
	}
	if !walk(v) || len(out) == 0 {
		return nil, false
	}
	return out, true
}

func lineF1(expected, got map[int]bool) float64 {
	if len(expected) == 0 {
		return 0
	}
	if len(got) == 0 {
		return 0
	}
	hit := 0
	for k := range expected {
		if got[k] {
			hit++
		}
	}
	precision := float64(hit) / float64(len(got))
	recall := float64(hit) / float64(len(expected))
	if precision+recall == 0 {
		return 0
	}
	return 2 * precision * recall / (precision + recall)
}

func containsAnyFold(s string, subs ...string) bool {
	low := strings.ToLower(s)
	for _, sub := range subs {
		if strings.Contains(low, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// runGoTests executes model-generated code with only the Go toolchain and
// temporary fixtures mounted. A missing sandbox is a grading failure.
func runGoTests(files map[string]string, timeout time.Duration) (bool, string) {
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return false, "bubblewrap is required for executable benchmark tasks"
	}
	goEnv := exec.Command("go", "env", "GOROOT")
	goEnv.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	root, err := goEnv.Output()
	if err != nil {
		return false, "cannot locate the Go toolchain"
	}
	goRoot, err := filepath.EvalSymlinks(strings.TrimSpace(string(root)))
	if err != nil || !filepath.IsAbs(goRoot) || goRoot == "/" {
		return false, "cannot locate the Go toolchain"
	}
	dir, err := os.MkdirTemp("", "flr-quality-bench-*")
	if err != nil {
		return false, "cannot create temporary benchmark workspace"
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module benchfixture\n\ngo 1.20\n"), 0o600); err != nil {
		return false, "cannot write fixture module"
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			return false, "cannot write fixture"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bwrap,
		"--unshare-all", "--unshare-user", "--die-with-parent", "--new-session", "--disable-userns",
		"--ro-bind", goRoot, "/toolchain",
		"--bind", dir, "/workspace", "--chdir", "/workspace",
		"--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--", "/toolchain/bin/go", "test", "-vet=off", "-p=4", "./...", "-count=1")
	cmd.Env = []string{
		"PATH=/toolchain/bin", "GOROOT=/toolchain", "HOME=/tmp", "GOCACHE=/tmp/cache",
		"GOPATH=/tmp/gopath", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0",
	}
	// The generated code can write test output. Keep it out of reports.
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return false, "go test timed out"
		}
		return false, "sandboxed go test did not pass"
	}
	return true, "tests passed"
}

func testGrader(solutionTest string) func(ModelResponse) Grade {
	return func(resp ModelResponse) Grade {
		if resp.Error != "" {
			return Grade{Score: 0, Detail: "request error: " + truncate(resp.Error, 120)}
		}
		code := extractCode(resp.Content)
		if strings.TrimSpace(code) == "" || !strings.Contains(code, "func ") {
			return Grade{Score: 0, Detail: "no Go function found in response"}
		}
		ok, out := runGoTests(map[string]string{
			"solution.go":      code,
			"solution_test.go": solutionTest,
		}, 90*time.Second)
		if ok {
			return Grade{Score: 1, Pass: true, Detail: "tests passed"}
		}
		return Grade{Score: 0, Detail: "tests failed: " + truncate(out, 160)}
	}
}

func exactTaskGrader(threshold float64, fn func(ModelResponse) (float64, bool, string)) func(ModelResponse) Grade {
	return func(resp ModelResponse) Grade {
		if resp.Error != "" {
			return Grade{Score: 0, Detail: "request error: " + truncate(resp.Error, 120)}
		}
		score, pass, detail := fn(resp)
		if pass && threshold > 0 && score < threshold {
			pass = false
		}
		return Grade{Score: score, Pass: pass, Detail: detail}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

var _ = fmt.Sprintf
