package quality

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Runner calls an OpenAI-compatible endpoint and grades every task.
type Runner struct {
	Endpoint        string
	APIKey          string // never logged or persisted
	Model           string
	Provider        string
	ReasoningEffort string
	RequireModelID  bool
	Temperature     float64
	RequestTimeout  time.Duration
	Retries         int
	HTTP            *http.Client
	Headers         map[string]string
	Now             func() time.Time
}

const maxBenchResponseBytes = 4 << 20

// Run executes all tasks `runs` times and builds the report.
func (r *Runner) Run(ctx context.Context, tasks []Task, runs int) (*Report, error) {
	if strings.TrimSpace(r.Endpoint) == "" {
		return nil, errors.New("endpoint is required")
	}
	if strings.TrimSpace(r.Model) == "" {
		return nil, errors.New("model is required")
	}
	if runs < 1 {
		return nil, errors.New("runs must be >= 1")
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	rep := &Report{
		Schema: 1, ID: newReportID(now()), StartedAt: now().UTC(),
		Endpoint: sanitizeEndpoint(r.Endpoint), Provider: r.Provider, Model: r.Model,
		Reasoning: r.ReasoningEffort, RunsPerTask: runs, TasksHash: TasksHash(tasks),
		Categories: map[string]CategoryReport{},
	}
	if r.Retries < 0 {
		r.Retries = 0
	}
	for _, task := range tasks {
		tr := TaskReport{ID: task.ID, Category: task.Category, Runs: runs}
		seenDetail := map[string]bool{}
		for run := 0; run < runs; run++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			resp := r.complete(ctx, task)
			rep.PromptTokens += resp.PromptTokens
			rep.OutputTokens += resp.OutputTokens
			if resp.Error != "" {
				rep.Errors++
			}
			grade := task.Grader(resp)
			score := clamp01(grade.Score)
			tr.Scores = append(tr.Scores, score)
			tr.MeanScore += score
			if grade.Pass {
				tr.Passes++
			}
			detail := strings.TrimSpace(grade.Detail)
			if detail != "" && !seenDetail[detail] && len(tr.Details) < 3 {
				seenDetail[detail] = true
				tr.Details = append(tr.Details, detail)
			}
		}
		tr.MeanScore /= float64(runs)
		tr.PassRate = float64(tr.Passes) / float64(runs)
		tr.AllRunsPass = tr.Passes == runs
		tr.Consistent = tr.Passes == 0 || tr.Passes == runs
		rep.Tasks = append(rep.Tasks, tr)
	}
	buildCategories(rep, tasks)
	rep.FinishedAt = now().UTC()
	return rep, nil
}

func buildCategories(rep *Report, tasks []Task) {
	tasksByCat := map[string][]TaskReport{}
	allPass := 0
	consistent := 0
	for _, tr := range rep.Tasks {
		tasksByCat[tr.Category] = append(tasksByCat[tr.Category], tr)
		if tr.AllRunsPass {
			allPass++
		}
		if tr.Consistent {
			consistent++
		}
	}
	if len(rep.Tasks) > 0 {
		rep.Consistency = float64(consistent) / float64(len(rep.Tasks))
	}
	total := 0.0
	scored := 0
	for _, cat := range AllCategories {
		if cat == CatConsistency {
			score := 0.0
			if len(rep.Tasks) > 0 {
				score = float64(allPass) / float64(len(rep.Tasks))
			}
			rep.Categories[cat] = CategoryReport{Category: cat, Score: score, Tasks: len(rep.Tasks), Runs: len(rep.Tasks) * rep.RunsPerTask, Critical: true}
			total += score
			scored++
			continue
		}
		trs := tasksByCat[cat]
		score := 0.0
		runs := 0
		for _, tr := range trs {
			score += tr.MeanScore
			runs += tr.Runs
		}
		if len(trs) > 0 {
			score /= float64(len(trs))
		}
		rep.Categories[cat] = CategoryReport{Category: cat, Score: score, Tasks: len(trs), Runs: runs, Critical: true}
		total += score
		scored++
	}
	if scored > 0 {
		rep.Overall = total / float64(scored)
	}
}

func newReportID(t time.Time) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("quality-%s-%s", t.UTC().Format("20060102T150405Z"), hex.EncodeToString(b[:]))
}

func sanitizeEndpoint(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil {
		return strings.TrimRight(endpoint, "/")
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

// Complete performs one OpenAI-compatible chat-completions call.
func (r *Runner) complete(ctx context.Context, task Task) ModelResponse {
	endpoint := strings.TrimRight(r.Endpoint, "/") + "/chat/completions"
	maxTokens := task.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	messages := make([]map[string]any, 0, 2)
	if task.System != "" {
		messages = append(messages, map[string]any{"role": "system", "content": task.System})
	}
	messages = append(messages, map[string]any{"role": "user", "content": task.Prompt})
	payload := map[string]any{
		"model": r.Model, "messages": messages, "temperature": r.Temperature, "max_tokens": maxTokens,
	}
	if len(task.Tools) > 0 {
		payload["tools"] = task.Tools
	}
	if r.ReasoningEffort != "" {
		payload["reasoning_effort"] = r.ReasoningEffort
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ModelResponse{Error: "encoding request: " + err.Error()}
	}
	httpClient := r.HTTP
	if httpClient == nil {
		timeout := r.RequestTimeout
		if timeout <= 0 {
			timeout = 180 * time.Second
		}
		httpClient = &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	var last ModelResponse
	for attempt := 0; attempt <= r.Retries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(attempt) * time.Second
			select {
			case <-ctx.Done():
				return ModelResponse{Error: ctx.Err().Error()}
			case <-time.After(wait):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
		if err != nil {
			return ModelResponse{Error: "building request: " + err.Error()}
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Agent-Id", "benchmark:free-llm-bench-quality")
		req.Header.Set("X-Task-Id", task.ID)
		if r.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+r.APIKey)
		}
		for k, v := range r.Headers {
			req.Header.Set(k, v)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			last = ModelResponse{Error: "transport error: " + truncate(err.Error(), 160)}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBenchResponseBytes+1))
		resp.Body.Close()
		if readErr != nil {
			last = ModelResponse{HTTPStatus: resp.StatusCode, Error: "reading response: " + truncate(readErr.Error(), 120)}
			continue
		}
		if len(body) > maxBenchResponseBytes {
			return ModelResponse{HTTPStatus: resp.StatusCode, Error: "response exceeds 4 MB"}
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			last = ModelResponse{HTTPStatus: resp.StatusCode, Error: fmt.Sprintf("HTTP %d", resp.StatusCode)}
			// Respect Retry-After (seconds) for the next attempt when present.
			if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
				if secs, err := strconv.Atoi(ra); err == nil && secs > 0 && secs <= 10 {
					select {
					case <-ctx.Done():
						return last
					case <-time.After(time.Duration(secs) * time.Second):
					}
				}
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return ModelResponse{HTTPStatus: resp.StatusCode, Error: fmt.Sprintf("HTTP %d", resp.StatusCode)}
		}
		out := parseCompletionResponse(body)
		if r.RequireModelID && out.Error == "" && out.Model != r.Model {
			return ModelResponse{HTTPStatus: resp.StatusCode, Error: "response model differs from benchmark target"}
		}
		out.HTTPStatus = resp.StatusCode
		return out
	}
	return last
}

func parseCompletionResponse(body []byte) ModelResponse {
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          any        `json:"content"`
				ReasoningContent string     `json:"reasoning_content"`
				ToolCalls        []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ModelResponse{Error: "invalid JSON response"}
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return ModelResponse{Error: "upstream returned an error"}
	}
	if len(parsed.Choices) == 0 {
		return ModelResponse{Error: "response has no choices"}
	}
	ch := parsed.Choices[0]
	return ModelResponse{
		Model:        parsed.Model,
		Content:      contentText(ch.Message.Content),
		ToolCalls:    ch.Message.ToolCalls,
		FinishReason: ch.FinishReason,
		PromptTokens: parsed.Usage.PromptTokens,
		OutputTokens: parsed.Usage.CompletionTokens,
	}
}

func contentText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var b strings.Builder
		for _, part := range t {
			if m, ok := part.(map[string]any); ok {
				if s, ok := m["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

// WriteReport writes the report as indented JSON (mode 0600: it can contain
// model output diagnostics, never credentials).
func WriteReport(path string, rep *Report) error {
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	if path == "" {
		_, err := fmt.Println(string(data))
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

// WriteReportMarkdown writes a compact human-readable summary.
func WriteReportMarkdown(path string, rep *Report, verdict *Verdict) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Quality benchmark report `%s`\n\n", rep.ID)
	fmt.Fprintf(&b, "- Model: `%s` (provider `%s`)\n", rep.Model, rep.Provider)
	fmt.Fprintf(&b, "- Endpoint: `%s`\n", rep.Endpoint)
	fmt.Fprintf(&b, "- Started: %s\n- Finished: %s\n- Runs per task: %d\n", rep.StartedAt.Format(time.RFC3339), rep.FinishedAt.Format(time.RFC3339), rep.RunsPerTask)
	fmt.Fprintf(&b, "- Overall: **%.3f**\n- Same-outcome consistency: %.3f\n- Runs without usable response: %d\n", rep.Overall, rep.Consistency, rep.Errors)
	if verdict != nil {
		fmt.Fprintf(&b, "- Gate verdict: **%s**\n", verdict.Status)
		if verdict.Reference != "" {
			fmt.Fprintf(&b, "- Reference: %s (live baseline recorded: %v)\n", verdict.Reference, verdict.BaselineRun)
		}
		for _, r := range verdict.Reasons {
			fmt.Fprintf(&b, "  - %s\n", r)
		}
	}
	b.WriteString("\n## Categories\n\n| Category | Score | Tasks | Runs |\n|---|---:|---:|---:|\n")
	for _, cat := range AllCategories {
		cr := rep.Categories[cat]
		fmt.Fprintf(&b, "| %s | %.3f | %d | %d |\n", cat, cr.Score, cr.Tasks, cr.Runs)
	}
	b.WriteString("\n## Tasks\n\n| Task | Category | Mean score | Passes/Runs | Consistent |\n|---|---|---:|---:|---|\n")
	for _, tr := range rep.Tasks {
		fmt.Fprintf(&b, "| %s | %s | %.3f | %d/%d | %v |\n", tr.ID, tr.Category, tr.MeanScore, tr.Passes, tr.Runs, tr.Consistent)
	}
	if verdict != nil && len(verdict.Checks) > 0 {
		b.WriteString("\n## Reference comparison\n\n| Category | Candidate | Required | Reference | Passed |\n|---|---:|---:|---:|---|\n")
		for _, c := range verdict.Checks {
			fmt.Fprintf(&b, "| %s | %.3f | %.3f | %.3f | %v |\n", c.Category, c.Candidate, c.Threshold, c.Reference, c.Passed)
		}
	}
	if path == "" {
		_, err := fmt.Print(b.String())
		return err
	}
	return writeFileAtomic(path, []byte(b.String()), 0o644)
}
