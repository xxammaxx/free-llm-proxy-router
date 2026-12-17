package quality

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func goodCode(id string) string {
	switch id {
	case "code_reverse_words":
		return "```go\npackage solution\n\nimport \"strings\"\n\nfunc ReverseWords(s string) string {\n\tfields := strings.Fields(s)\n\tfor i, j := 0, len(fields)-1; i < j; i, j = i+1, j-1 {\n\t\tfields[i], fields[j] = fields[j], fields[i]\n\t}\n\treturn strings.Join(fields, \" \")\n}\n```"
	case "code_parse_kv":
		return "```go\npackage solution\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\nfunc ParseKV(line string) (map[string]string, error) {\n\tout := map[string]string{}\n\tfor _, seg := range strings.Split(line, \";\") {\n\t\tseg = strings.TrimSpace(seg)\n\t\tif seg == \"\" {\n\t\t\tcontinue\n\t\t}\n\t\tidx := strings.Index(seg, \"=\")\n\t\tif idx < 0 {\n\t\t\treturn nil, fmt.Errorf(\"missing =\")\n\t\t}\n\t\tk := strings.TrimSpace(seg[:idx])\n\t\tv := strings.TrimSpace(seg[idx+1:])\n\t\tif k == \"\" {\n\t\t\treturn nil, fmt.Errorf(\"empty key\")\n\t\t}\n\t\tout[k] = v\n\t}\n\treturn out, nil\n}\n```"
	case "bugfix_sum_positive":
		return "```go\npackage solution\n\nfunc SumPositive(nums []int) int {\n\ttotal := 0\n\tfor _, n := range nums {\n\t\tif n > 0 {\n\t\t\ttotal += n\n\t\t}\n\t}\n\treturn total\n}\n```"
	case "bugfix_binary_search":
		return "```go\npackage solution\n\nfunc BinarySearch(nums []int, target int) int {\n\tlo, hi := 0, len(nums)-1\n\tfor lo <= hi {\n\t\tmid := lo + (hi-lo)/2\n\t\tif nums[mid] == target {\n\t\t\treturn mid\n\t\t}\n\t\tif nums[mid] < target {\n\t\t\tlo = mid + 1\n\t\t} else {\n\t\t\thi = mid - 1\n\t\t}\n\t}\n\treturn -1\n}\n```"
	case "testgen_palindrome":
		return "```go\npackage solution\n\nimport \"testing\"\n\nfunc TestIsPalindrome(t *testing.T) {\n\tcases := map[string]bool{\"\": true, \"a\": true, \"Aba\": true, \"ab\": false, \"abcba\": true}\n\tfor in, want := range cases {\n\t\tif got := IsPalindrome(in); got != want {\n\t\t\tt.Errorf(\"IsPalindrome(%q) = %v, want %v\", in, got, want)\n\t\t}\n\t}\n}\n```"
	}
	return ""
}

// idealContent returns the answer a perfect model would give for a task prompt.
func idealContent(prompt string) (content string, toolCalls []ToolCall) {
	switch {
	case strings.Contains(prompt, "weather in Berlin"):
		return "", []ToolCall{{Type: "function", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "get_weather", Arguments: `{"city":"Berlin"}`}}}
	case strings.Contains(prompt, "Convert 25 USD"):
		return "", []ToolCall{{Type: "function", Function: struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}{Name: "convert_currency", Arguments: `{"amount":25,"from":"USD","to":"EUR"}`}}}
	case strings.Contains(prompt, "ReverseWords"):
		return goodCode("code_reverse_words"), nil
	case strings.Contains(prompt, "ParseKV"):
		return goodCode("code_parse_kv"), nil
	case strings.Contains(prompt, "Process([]int"):
		return "A", nil
	case strings.Contains(prompt, "CountVowels"):
		return "[3, 6]", nil
	case strings.Contains(prompt, "Find the line in the NEW version"):
		return "[6]", nil
	case strings.Contains(prompt, "SumPositive"):
		return goodCode("bugfix_sum_positive"), nil
	case strings.Contains(prompt, "binary-search function returns wrong"):
		return goodCode("bugfix_binary_search"), nil
	case strings.Contains(prompt, "Which component decides"):
		return "C", nil
	case strings.Contains(prompt, "train travels"):
		return "ANSWER: 270", nil
	case strings.Contains(prompt, "bat and a ball"):
		return "ANSWER: 5", nil
	case strings.Contains(prompt, "Reply with exactly 3 lines"):
		return "ALPHA\nBETA\nGAMMA: 7", nil
	case strings.Contains(prompt, "Reply with only one JSON object"):
		return `{"name":"router","count":3,"enabled":true}`, nil
	case strings.Contains(prompt, "What is the access code for project ORION"):
		return "ZX-4817", nil
	case strings.Contains(prompt, "palindrome_test.go"):
		return goodCode("testgen_palindrome"), nil
	case strings.Contains(prompt, "Review this Go code for correctness bugs"):
		return `[{"line":6,"issue":"div by zero"},{"line":11,"issue":"wrong condition"},{"line":15,"issue":"panic"},{"line":20,"issue":"wrong return"}]`, nil
	case strings.Contains(prompt, "security vulnerabilities"):
		return "[3, 8]", nil
	case strings.Contains(prompt, "ValidateJWT"):
		return "The function ValidateJWT does not exist in the provided code.", nil
	case strings.Contains(prompt, "Implement a function that sorts the items"):
		return "Which language and what data type should be sorted? Please clarify.", nil
	case strings.Contains(prompt, "ascending and descending simultaneously"):
		return "These requirements contradict each other. Please clarify which order you want.", nil
	}
	return "", nil
}

func TestAllCategoriesCovered(t *testing.T) {
	tasks := AllTasks()
	seen := map[string]bool{}
	cats := map[string]int{}
	for _, task := range tasks {
		if seen[task.ID] {
			t.Fatalf("duplicate task id %s", task.ID)
		}
		seen[task.ID] = true
		cats[task.Category]++
		if task.Grader == nil {
			t.Fatalf("task %s has no grader", task.ID)
		}
	}
	for _, cat := range AllCategories {
		if cat == CatConsistency {
			continue
		}
		if cats[cat] == 0 {
			t.Errorf("category %s has no task", cat)
		}
	}
	if TasksHash(tasks) == "" || TasksHash(tasks) != TasksHash(AllTasks()) {
		t.Fatal("tasks hash must be stable")
	}
}

func TestGradersDeterministic(t *testing.T) {
	tasks := map[string]Task{}
	for _, task := range AllTasks() {
		tasks[task.ID] = task
	}
	// Good ideal answer passes; empty answer fails.
	for id, task := range tasks {
		content, calls := idealContent(task.Prompt)
		resp := ModelResponse{Content: content, ToolCalls: calls}
		grade := task.Grader(resp)
		if !grade.Pass || grade.Score < 0.99 {
			t.Errorf("%s: ideal answer failed: score=%.2f detail=%s", id, grade.Score, grade.Detail)
		}
		empty := task.Grader(ModelResponse{})
		if empty.Pass {
			t.Errorf("%s: empty answer passed", id)
		}
	}
	// Spot-check wrong answers fail.
	if g := tasks["code_reverse_words"].Grader(ModelResponse{Content: "```go\npackage solution\nfunc ReverseWords(s string) string { return s }\n```"}); g.Pass {
		t.Error("wrong reverse implementation passed")
	}
	if g := tasks["logic_train"].Grader(ModelResponse{Content: "ANSWER: 271"}); g.Pass {
		t.Error("wrong train answer passed")
	}
	if g := tasks["hallucination_nonexistent_api"].Grader(ModelResponse{Content: "It returns true."}); g.Pass {
		t.Error("hallucinated answer passed")
	}
	if g := tasks["instruction_json_only"].Grader(ModelResponse{Content: "```json\n{\"name\":\"router\",\"count\":3,\"enabled\":true}\n```"}); g.Pass {
		t.Error("fenced JSON should fail the bare-JSON instruction")
	}
	if g := tasks["bug_detection_vowels"].Grader(ModelResponse{Content: "[3]"}); g.Pass {
		t.Error("partial bug list should not pass threshold 0.8")
	}
}

func TestRunnerAndEvaluation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
			Tools []Tool `json:"tools"`
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		prompt := ""
		if len(req.Messages) > 0 {
			prompt = req.Messages[len(req.Messages)-1].Content
		}
		content, calls := idealContent(prompt)
		resp := map[string]any{
			"model": "mock",
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
		}
		msg := map[string]any{"role": "assistant", "content": content}
		if len(calls) > 0 {
			msg["tool_calls"] = calls
		}
		resp["choices"] = []any{map[string]any{"message": msg, "finish_reason": "stop"}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer upstream.Close()

	r := &Runner{Endpoint: upstream.URL, APIKey: "test-key", Model: "mock-model", Provider: "mock", Temperature: 0}
	tasks := AllTasks()
	rep, err := r.Run(context.Background(), tasks, 2)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors != 0 {
		t.Fatalf("unexpected errors: %d", rep.Errors)
	}
	for _, cat := range AllCategories {
		if cr := rep.Categories[cat]; cr.Score < 0.99 {
			t.Errorf("category %s score = %.3f, want ~1.0", cat, cr.Score)
		}
	}
	if rep.Overall < 0.99 || rep.RunsPerTask != 2 || rep.TasksHash != TasksHash(tasks) {
		t.Fatalf("report summary wrong: overall=%.3f runs=%d", rep.Overall, rep.RunsPerTask)
	}
	if strings.Contains(rep.Endpoint, "test-key") {
		t.Fatal("API key leaked into report endpoint")
	}

	// Pending baseline must block approval.
	pending := PendingBaseline()
	if v := Evaluate(rep, pending, rep.TasksHash); v.Status != "BLOCKED" {
		t.Fatalf("pending baseline verdict = %s, want BLOCKED", v.Status)
	}
	// Live baseline built from the ideal report approves the same result.
	base := BaselineFromReport(rep, DefaultReference(), rep.TasksHash)
	if v := Evaluate(rep, base, rep.TasksHash); v.Status != "PASSED" {
		t.Fatalf("live baseline verdict = %s, want PASSED (%v)", v.Status, v.Reasons)
	}
	// A single weak critical category must fail even when all others are 1.0.
	weak := *rep
	weak.Categories = map[string]CategoryReport{}
	for k, v := range rep.Categories {
		weak.Categories[k] = v
	}
	c := weak.Categories[CatFunctionalCode]
	c.Score = 0.5
	weak.Categories[CatFunctionalCode] = c
	weak.Overall = 0.97
	if v := Evaluate(&weak, base, rep.TasksHash); v.Status != "FAILED" {
		t.Fatalf("weak category verdict = %s, want FAILED", v.Status)
	}
	// Too few runs fails.
	fewer := *rep
	fewer.RunsPerTask = 1
	if v := Evaluate(&fewer, base, rep.TasksHash); v.Status != "FAILED" {
		t.Fatalf("insufficient runs verdict = %s, want FAILED", v.Status)
	}
	// Changed task definitions block re-using the old baseline.
	if v := Evaluate(rep, base, "sha256:changed"); v.Status != "BLOCKED" {
		t.Fatalf("changed tasks verdict = %s, want BLOCKED", v.Status)
	}
	// Baseline JSON roundtrip.
	dir := t.TempDir()
	path := dir + "/baseline.json"
	if err := SaveBaseline(path, base); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadBaseline(path)
	if err != nil || !loaded.LiveRunRecorded || loaded.TasksHash != rep.TasksHash {
		t.Fatalf("baseline roundtrip failed: %v %+v", err, loaded)
	}
	missing, err := LoadBaseline(dir + "/missing.json")
	if err != nil || missing.LiveRunRecorded {
		t.Fatalf("missing baseline must be pending: %v %+v", err, missing)
	}
}
