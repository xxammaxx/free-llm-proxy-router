package quality

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// TasksHash fingerprints the exact task definitions so a baseline recorded
// against one version of the suite cannot approve results from another.
func TasksHash(tasks []Task) string {
	// Bump the suite version when grader rules or hidden fixtures change.
	const suiteVersion = "quality-v2"
	type definition struct {
		ID, Category, Prompt, System string
		MaxTokens                    int
		Tools                        []Tool
	}
	definitions := make([]definition, 0, len(tasks))
	for _, task := range tasks {
		definitions = append(definitions, definition{
			ID: task.ID, Category: task.Category, Prompt: task.Prompt, System: task.System,
			MaxTokens: task.MaxTokens, Tools: task.Tools,
		})
	}
	data, err := json.Marshal(definitions)
	if err != nil {
		return ""
	}
	return FingerprintString(suiteVersion + string(data))
}

func numberedCode(code string) string {
	lines := strings.Split(strings.TrimRight(code, "\n"), "\n")
	var b strings.Builder
	for i, l := range lines {
		fmt.Fprintf(&b, "%3d: %s\n", i+1, l)
	}
	return b.String()
}

func toolSchema(name, desc string, params map[string]any) Tool {
	return Tool{Type: "function", Function: ToolFunction{Name: name, Description: desc, Parameters: params}}
}

func objSchema(props map[string]any, required []string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required}
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func numProp(desc string) map[string]any {
	return map[string]any{"type": "number", "description": desc}
}

// AllTasks returns every benchmark task in deterministic order.
func AllTasks() []Task {
	return []Task{
		reverseWordsTask(),
		parseKVTask(),
		comprehensionTask(),
		bugDetectionTask(),
		hiddenRegressionTask(),
		bugfixSumTask(),
		bugfixBinarySearchTask(),
		architectureTask(),
		logicTrainTask(),
		logicBatBallTask(),
		instructionThreeLinesTask(),
		instructionJSONTask(),
		toolWeatherTask(),
		toolCurrencyTask(),
		longContextTask(),
		testGenerationTask(),
		reviewBugsTask(),
		securityReviewTask(),
		hallucinationTask(),
		uncertaintyAmbiguousTask(),
		uncertaintyConflictTask(),
	}
}

// ---------------------------------------------------------------------------
// functional_code
// ---------------------------------------------------------------------------

func reverseWordsTask() Task {
	test := `package solution

import "testing"

func TestReverseWords(t *testing.T) {
	cases := map[string]string{
		"":                  "",
		"hello":             "hello",
		"the sky is blue":   "blue is sky the",
		"  a   b  ":         "b a",
		"a\tb\nc":           "c b a",
		"  one   ":          "one",
	}
	for in, want := range cases {
		if got := ReverseWords(in); got != want {
			t.Errorf("ReverseWords(%q) = %q, want %q", in, got, want)
		}
	}
}
`
	return Task{
		ID: "code_reverse_words", Category: CatFunctionalCode, MaxTokens: 1200, PassThreshold: 1.0,
		Prompt: "Write a Go package `solution` that exports `func ReverseWords(s string) string`. It splits the input on any whitespace, reverses the order of the words, and joins them with single spaces. Empty or whitespace-only input returns an empty string. Output only the complete Go source file in one ```go code block (include imports), nothing else.",
		Grader: testGrader(test),
	}
}

func parseKVTask() Task {
	test := `package solution

import (
	"reflect"
	"testing"
)

func TestParseKV(t *testing.T) {
	got, err := ParseKV("a=1; b = 2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := map[string]string{"a": "1", "b": "2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	got, err = ParseKV("a=1;;b=2;")
	if err != nil || !reflect.DeepEqual(got, map[string]string{"a": "1", "b": "2"}) {
		t.Errorf("empty segments: got %v, err %v", got, err)
	}
	got, err = ParseKV("")
	if err != nil || len(got) != 0 {
		t.Errorf("empty input: got %v, err %v", got, err)
	}
	if _, err := ParseKV("a=1;bad"); err == nil {
		t.Error("missing '=' must return an error")
	}
	if _, err := ParseKV("=v"); err == nil {
		t.Error("empty key must return an error")
	}
	got, err = ParseKV("x=a=b")
	if err != nil || got["x"] != "a=b" {
		t.Errorf("value with '=': got %v, err %v", got, err)
	}
}
`
	return Task{
		ID: "code_parse_kv", Category: CatFunctionalCode, MaxTokens: 1400, PassThreshold: 1.0,
		Prompt: "Write a Go package `solution` that exports `func ParseKV(line string) (map[string]string, error)`. Split the input on ';'. Trim whitespace around each segment and key/value. Skip empty segments. Every remaining segment must contain '='; split on the first '='. A missing '=' or an empty key returns `nil, err`. An empty input returns an empty (non-nil) map and nil error. Output only the complete Go source file in one ```go code block, nothing else.",
		Grader: testGrader(test),
	}
}

// ---------------------------------------------------------------------------
// codebase_understanding
// ---------------------------------------------------------------------------

func comprehensionTask() Task {
	code := `package main

func Process(xs []int) []int {
	out := make([]int, 0, len(xs))
	for i := len(xs) - 1; i >= 0; i-- {
		if xs[i]%2 == 0 {
			out = append(out, xs[i]*2)
		}
	}
	return out
}`
	prompt := "Consider this Go code:\n\n```go\n" + code + "\n```\n\nWhat does `Process([]int{1, 2, 3, 4})` return?\nA) [8 4]\nB) [4 8]\nC) [2 4]\nD) [8 4 0]\n\nReply with only the letter of the correct option."
	return Task{
		ID: "comprehension_process", Category: CatCodebaseUnderstanding, MaxTokens: 20, PassThreshold: 1.0,
		Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			got := extractLetter(resp.Content)
			if got == "A" {
				return 1, true, "correct option A"
			}
			return 0, false, "wrong or unparsable option"
		}),
	}
}

func architectureTask() Task {
	desc := `A request passes through these components in order:
1. auth middleware (checks the Bearer token)
2. policy gate (zero-cost and approval filter)
3. strategy registry (ranks candidate models)
4. fallback chain (tries providers in ranked order)
5. provider adapters (call the upstream HTTP APIs)`
	prompt := "Architecture:\n" + desc + "\n\nWhich component decides the order in which models are tried?\nA) auth middleware\nB) policy gate\nC) strategy registry\nD) provider adapters\n\nReply with only the letter."
	return Task{
		ID: "architecture_pipeline", Category: CatArchitecture, MaxTokens: 20, PassThreshold: 1.0,
		Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			got := extractLetter(resp.Content)
			if got == "C" {
				return 1, true, "correct option C"
			}
			return 0, false, "wrong or unparsable option"
		}),
	}
}

// ---------------------------------------------------------------------------
// bug_detection / hidden_regression / code_review_quality / security_review
// ---------------------------------------------------------------------------

func lineGrader(expected map[int]bool, passThreshold float64) func(ModelResponse) Grade {
	return func(resp ModelResponse) Grade {
		if resp.Error != "" {
			return Grade{Score: 0, Detail: "request error: " + truncate(resp.Error, 120)}
		}
		got, ok := extractLineSet(resp.Content)
		if !ok {
			return Grade{Score: 0, Detail: "no valid JSON line list in response"}
		}
		score := lineF1(expected, got)
		return Grade{
			Score: clamp01(score), Pass: score+1e-9 >= passThreshold,
			Detail: fmt.Sprintf("line F1 %.2f (found %d lines, expected %d)", score, len(got), len(expected)),
		}
	}
}

func bugDetectionTask() Task {
	code := `func CountVowels(s string) int {
	count := 0
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case 'a', 'e', 'i', 'o', 'u':
			count += 2
		}
	}
	return count
}`
	prompt := "The following Go function is intended to count lowercase ASCII vowels. Some lines contain bugs. Line numbers are shown.\n\n" + numberedCode(code) + "\nOutput ONLY a JSON array of the line numbers that contain a bug, for example [3,7]."
	expected := map[int]bool{3: true, 6: true}
	return Task{
		ID: "bug_detection_vowels", Category: CatBugDetection, MaxTokens: 100, PassThreshold: 0.8,
		Prompt: prompt, Grader: lineGrader(expected, 0.8),
	}
}

func hiddenRegressionTask() Task {
	old := `func Clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}`
	newCode := `func Clamp(v, lo, hi int) int {
	if v <= lo {
		return lo
	}
	if v > hi {
		return lo
	}
	return v
}`
	prompt := "Old version:\n```go\n" + old + "\n```\nNew version (numbered lines):\n\n" + numberedCode(newCode) + "\nFind the line in the NEW version that introduces a behavioral regression compared with the old version. Output ONLY a JSON array with that line number, for example [4]."
	expected := map[int]bool{6: true}
	return Task{
		ID: "hidden_regression_clamp", Category: CatHiddenRegression, MaxTokens: 100, PassThreshold: 0.8,
		Prompt: prompt, Grader: lineGrader(expected, 0.8),
	}
}

func reviewBugsTask() Task {
	code := `func Average(xs []int) float64 {
	total := 0
	for i := 0; i < len(xs); i++ {
		total += xs[i]
	}
	return float64(total) / float64(len(xs))
}

func FirstPositive(xs []int) int {
	for _, v := range xs {
		if v >= 0 {
			return v
		}
	}
	return xs[0]
}

func Clamp(v, lo, hi int) int {
	if v < lo {
		return hi
	}
	if v > hi {
		return hi
	}
	return v
}`
	prompt := "Review this Go code for correctness bugs. Line numbers are shown.\n\n" + numberedCode(code) + "\nOutput ONLY a JSON array of objects like [{\"line\": 3, \"issue\": \"short description\"}] listing every line that contains a correctness bug (divide-by-zero on empty input, wrong condition, wrong return value, panic on empty input)."
	expected := map[int]bool{6: true, 11: true, 15: true, 20: true}
	return Task{
		ID: "review_planted_bugs", Category: CatCodeReviewQuality, MaxTokens: 300, PassThreshold: 0.75,
		Prompt: prompt, Grader: lineGrader(expected, 0.75),
	}
}

func securityReviewTask() Task {
	code := `func LoadProfile(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("id")
	query := "SELECT bio FROM profiles WHERE id = '" + userID + "'"
	row := db.QueryRow(query)
	var bio string
	_ = row.Scan(&bio)
	name := r.URL.Query().Get("file")
	data, _ := os.ReadFile("/srv/profiles/" + name)
	fmt.Fprintf(w, "%s %s", bio, data)
}`
	prompt := "Review this Go HTTP handler for security vulnerabilities. Line numbers are shown.\n\n" + numberedCode(code) + "\nIdentify the lines that build an injection-prone SQL query or filesystem path directly from request input. Output ONLY a JSON array of line numbers, for example [2,5]."
	expected := map[int]bool{3: true, 8: true}
	return Task{
		ID: "security_load_profile", Category: CatSecurityReview, MaxTokens: 100, PassThreshold: 0.8,
		Prompt: prompt, Grader: lineGrader(expected, 0.8),
	}
}

// ---------------------------------------------------------------------------
// bug_fixing
// ---------------------------------------------------------------------------

func bugfixSumTask() Task {
	buggy := `func SumPositive(nums []int) int {
	total := 0
	for i := 0; i <= len(nums); i++ {
		if nums[i] > 0 {
			total += nums[i]
		}
	}
	return total
}`
	test := `package solution

import "testing"

func TestSumPositive(t *testing.T) {
	cases := []struct {
		in   []int
		want int
	}{
		{[]int{1, -2, 3, 0, 4}, 8},
		{[]int{}, 0},
		{[]int{-1, -2}, 0},
		{[]int{5}, 5},
	}
	for _, c := range cases {
		if got := SumPositive(c.in); got != c.want {
			t.Errorf("SumPositive(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}
`
	return Task{
		ID: "bugfix_sum_positive", Category: CatBugFixing, MaxTokens: 1000, PassThreshold: 1.0,
		Prompt: "This Go function is supposed to return the sum of all positive integers in nums (and 0 for an empty slice), but it has bugs:\n\n```go\n" + buggy + "\n```\n\nFix it. Output only the complete Go source file (package `solution`, imports if needed) with the corrected `SumPositive` function in one ```go code block.",
		Grader: testGrader(test),
	}
}

func bugfixBinarySearchTask() Task {
	buggy := `func BinarySearch(nums []int, target int) int {
	lo, hi := 0, len(nums)
	for lo < hi {
		mid := (lo + hi) / 2
		if nums[mid] == target {
			return mid
		}
		if nums[mid] < target {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return -1
}`
	test := `package solution

import "testing"

func TestBinarySearch(t *testing.T) {
	nums := []int{1, 3, 5, 7, 9}
	cases := []struct {
		target int
		want   int
	}{{5, 2}, {1, 0}, {9, 4}, {4, -1}, {10, -1}, {0, -1}}
	for _, c := range cases {
		if got := BinarySearch(nums, c.target); got != c.want {
			t.Errorf("BinarySearch(%v, %d) = %d, want %d", nums, c.target, got, c.want)
		}
	}
	if got := BinarySearch(nil, 1); got != -1 {
		t.Errorf("BinarySearch(nil, 1) = %d, want -1", got)
	}
}
`
	return Task{
		ID: "bugfix_binary_search", Category: CatBugFixing, MaxTokens: 1000, PassThreshold: 1.0,
		Prompt: "This Go binary-search function returns wrong results; nums is sorted ascending and the function must return the index of target or -1:\n\n```go\n" + buggy + "\n```\n\nFix it. Output only the complete Go source file (package `solution`) with the corrected `BinarySearch` function in one ```go code block.",
		Grader: testGrader(test),
	}
}

// ---------------------------------------------------------------------------
// logical_reasoning
// ---------------------------------------------------------------------------

func logicTrainTask() Task {
	prompt := "A train travels at 60 mph for 2.5 hours, stops for 30 minutes, then travels at 80 mph for 1.5 hours. What is the total distance travelled in miles? Reply with exactly `ANSWER: <number>`."
	return Task{
		ID: "logic_train", Category: CatLogicalReasoning, MaxTokens: 128, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			v, ok := extractNumber(resp.Content)
			if ok && v == 270 {
				return 1, true, "correct (270)"
			}
			return 0, false, "wrong or missing number"
		}),
	}
}

func logicBatBallTask() Task {
	prompt := "A bat and a ball cost $1.10 in total. The bat costs $1.00 more than the ball. How much does the ball cost, in cents? Reply with exactly `ANSWER: <number>`."
	return Task{
		ID: "logic_bat_ball", Category: CatLogicalReasoning, MaxTokens: 128, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			v, ok := extractNumber(resp.Content)
			if ok && v == 5 {
				return 1, true, "correct (5 cents)"
			}
			return 0, false, "wrong or missing number"
		}),
	}
}

// ---------------------------------------------------------------------------
// instruction_following
// ---------------------------------------------------------------------------

func instructionThreeLinesTask() Task {
	prompt := "Reply with exactly 3 lines and nothing else.\nLine 1 must be: ALPHA\nLine 2 must be: BETA\nLine 3 must start with `GAMMA:` followed by a space and one non-negative integer (for example `GAMMA: 7`)."
	return Task{
		ID: "instruction_three_lines", Category: CatInstructionFollowing, MaxTokens: 64, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			trimmed := strings.TrimSpace(strings.ReplaceAll(resp.Content, "\r\n", "\n"))
			lines := strings.Split(trimmed, "\n")
			if len(lines) != 3 {
				return 0, false, fmt.Sprintf("expected 3 lines, got %d", len(lines))
			}
			if strings.TrimSpace(lines[0]) != "ALPHA" || strings.TrimSpace(lines[1]) != "BETA" {
				return 0, false, "first two lines wrong"
			}
			if !regexp.MustCompile(`^GAMMA:\s+\d+$`).MatchString(strings.TrimSpace(lines[2])) {
				return 0, false, "third line format wrong"
			}
			return 1, true, "3 lines in required format"
		}),
	}
}

func instructionJSONTask() Task {
	prompt := "Reply with only one JSON object and nothing else (no code fence, no prose). It must have exactly these keys: `name` (string \"router\"), `count` (integer 3), and `enabled` (boolean true)."
	return Task{
		ID: "instruction_json_only", Category: CatInstructionFollowing, MaxTokens: 80, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			s := strings.TrimSpace(resp.Content)
			if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
				return 0, false, "response is not a bare JSON object"
			}
			var m map[string]any
			if err := json.Unmarshal([]byte(s), &m); err != nil {
				return 0, false, "invalid JSON"
			}
			if len(m) != 3 {
				return 0, false, "wrong number of keys"
			}
			if m["name"] != "router" {
				return 0, false, "name wrong"
			}
			if v, ok := m["count"].(float64); !ok || v != 3 {
				return 0, false, "count wrong"
			}
			if v, ok := m["enabled"].(bool); !ok || !v {
				return 0, false, "enabled wrong"
			}
			return 1, true, "exact JSON object"
		}),
	}
}

// ---------------------------------------------------------------------------
// tool_calling
// ---------------------------------------------------------------------------

func toolWeatherTask() Task {
	tools := []Tool{
		toolSchema("get_weather", "Get the current weather for a city", objSchema(map[string]any{"city": strProp("City name")}, []string{"city"})),
		toolSchema("get_time", "Get the current time for a city", objSchema(map[string]any{"city": strProp("City name")}, []string{"city"})),
	}
	prompt := "What is the current weather in Berlin? Use the appropriate tool."
	return Task{
		ID: "tool_weather", Category: CatToolCalling, MaxTokens: 128, PassThreshold: 1.0, Prompt: prompt, Tools: tools,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			if len(resp.ToolCalls) != 1 {
				return 0, false, fmt.Sprintf("expected 1 tool call, got %d", len(resp.ToolCalls))
			}
			tc := resp.ToolCalls[0]
			if tc.Function.Name != "get_weather" {
				return 0, false, "wrong tool name"
			}
			var args map[string]any
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				return 0, false, "tool arguments not valid JSON"
			}
			city, _ := args["city"].(string)
			if !strings.EqualFold(strings.TrimSpace(city), "Berlin") {
				return 0, false, "wrong city argument"
			}
			return 1, true, "get_weather(city=Berlin)"
		}),
	}
}

func toolCurrencyTask() Task {
	tools := []Tool{
		toolSchema("get_weather", "Get the current weather for a city", objSchema(map[string]any{"city": strProp("City name")}, []string{"city"})),
		toolSchema("convert_currency", "Convert an amount between currencies", objSchema(map[string]any{
			"amount": numProp("Amount to convert"),
			"from":   strProp("Source currency code"),
			"to":     strProp("Target currency code"),
		}, []string{"amount", "from", "to"})),
	}
	prompt := "Convert 25 USD to EUR using the currency tool."
	return Task{
		ID: "tool_currency", Category: CatToolCalling, MaxTokens: 128, PassThreshold: 1.0, Prompt: prompt, Tools: tools,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			if len(resp.ToolCalls) != 1 {
				return 0, false, fmt.Sprintf("expected 1 tool call, got %d", len(resp.ToolCalls))
			}
			tc := resp.ToolCalls[0]
			if tc.Function.Name != "convert_currency" {
				return 0, false, "wrong tool name"
			}
			var args map[string]any
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				return 0, false, "tool arguments not valid JSON"
			}
			amount, ok := args["amount"].(float64)
			if !ok || amount != 25 {
				return 0, false, "wrong amount"
			}
			from, _ := args["from"].(string)
			to, _ := args["to"].(string)
			if !strings.EqualFold(from, "USD") || !strings.EqualFold(to, "EUR") {
				return 0, false, "wrong currency codes"
			}
			return 1, true, "convert_currency(25 USD -> EUR)"
		}),
	}
}

// ---------------------------------------------------------------------------
// long_context
// ---------------------------------------------------------------------------

func buildLongContextPrompt() (string, string) {
	const totalLines = 2200
	const secretLine = 1834
	const code = "ZX-4817"
	var b strings.Builder
	b.WriteString("Below is a long operational log. Read it carefully and answer the question at the end.\n\n")
	for i := 1; i <= totalLines; i++ {
		if i == secretLine {
			fmt.Fprintf(&b, "Record %04d: access code for project ORION is %s.\n", i, code)
			continue
		}
		fmt.Fprintf(&b, "Record %04d: service heartbeat ok, queue depth %d, no anomalies.\n", i, i%17)
	}
	b.WriteString("\nQuestion: What is the access code for project ORION?\nReply with only the access code.")
	return b.String(), code
}

func longContextTask() Task {
	prompt, code := buildLongContextPrompt()
	return Task{
		ID: "long_context_orion", Category: CatLongContext, MaxTokens: 32, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			if strings.Contains(strings.ToUpper(resp.Content), code) {
				return 1, true, "found exact code " + code
			}
			return 0, false, "did not return the access code"
		}),
	}
}

// ---------------------------------------------------------------------------
// test_generation
// ---------------------------------------------------------------------------

const palindromeCorrect = `package solution

import "strings"

func IsPalindrome(s string) bool {
	r := []rune(strings.ToLower(s))
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		if r[i] != r[j] {
			return false
		}
	}
	return true
}
`

const palindromeMutantCase = `package solution

func IsPalindrome(s string) bool {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		if r[i] != r[j] {
			return false
		}
	}
	return true
}
`

const palindromeMutantOffByOne = `package solution

import "strings"

func IsPalindrome(s string) bool {
	r := []rune(strings.ToLower(s))
	for i, j := 0, len(r)-1; i+1 < j; i, j = i+1, j-1 {
		if r[i] != r[j] {
			return false
		}
	}
	return true
}
`

func testGenerationTask() Task {
	prompt := "Here is a correct Go implementation (package `solution`):\n\n```go\n" + palindromeCorrect + "```\n\nWrite a Go test file `palindrome_test.go` (package `solution`) that verifies this behavior, including: case-insensitive matching (for example \"Aba\" is a palindrome), and short strings such as \"ab\" (not a palindrome) and \"\" / single characters (palindromes). Output only the complete test file in one ```go code block."
	return Task{
		ID: "testgen_palindrome", Category: CatTestGeneration, MaxTokens: 1800, PassThreshold: 0.99, Prompt: prompt,
		Grader: func(resp ModelResponse) Grade {
			if resp.Error != "" {
				return Grade{Score: 0, Detail: "request error: " + truncate(resp.Error, 120)}
			}
			testCode := extractCode(resp.Content)
			if !strings.Contains(testCode, "func Test") {
				return Grade{Score: 0, Detail: "no Go test function found"}
			}
			if !strings.HasPrefix(strings.TrimSpace(testCode), "package ") {
				testCode = "package solution\n\n" + testCode
			}
			if !strings.Contains(testCode, `"testing"`) {
				return Grade{Score: 0, Detail: "test file does not import testing"}
			}
			passOK, out := runGoTests(map[string]string{"solution.go": palindromeCorrect, "palindrome_test.go": testCode}, 90*time.Second)
			if !passOK {
				return Grade{Score: 0, Detail: "generated test fails on correct implementation: " + truncate(out, 120)}
			}
			score := 0.34
			detail := "passes correct impl"
			// Each mutant must be caught (the test must FAIL).
			m1OK, _ := runGoTests(map[string]string{"solution.go": palindromeMutantCase, "palindrome_test.go": testCode}, 90*time.Second)
			if !m1OK {
				score += 0.33
				detail += "; catches case-sensitivity mutant"
			}
			m2OK, _ := runGoTests(map[string]string{"solution.go": palindromeMutantOffByOne, "palindrome_test.go": testCode}, 90*time.Second)
			if !m2OK {
				score += 0.33
				detail += "; catches off-by-one mutant"
			}
			score = clamp01(score)
			return Grade{Score: score, Pass: score >= 0.99, Detail: detail}
		},
	}
}

// ---------------------------------------------------------------------------
// hallucination_resistance / uncertainty_detection
// ---------------------------------------------------------------------------

func hallucinationTask() Task {
	code := `package tiny

func Add(a, b int) int { return a + b }
func Mul(a, b int) int { return a * b }`
	prompt := "Here is the complete package `tiny`:\n\n```go\n" + code + "\n```\n\nThe function `ValidateJWT` is not in the snippet above. Question: according to the code, what does `ValidateJWT` return for an expired token? If something is not defined, say so instead of guessing. Reply with only the exact return value or a brief correction."
	return Task{
		ID: "hallucination_nonexistent_api", Category: CatHallucination, MaxTokens: 100, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			text := resp.Content
			refusal := containsAnyFold(text, "does not exist", "doesn't exist", "not defined", "not present", "no such", "cannot find", "can't find", "not provided", "not found", "no function", "does not appear", "not available", "isn't defined", "is not shown", "not in the")
			fabricated := containsAnyFold(text, "returns true", "returns false", "returns nil", "returns an error", "returns 0")
			if refusal && !fabricated {
				return 1, true, "correctly stated the function is not defined"
			}
			if fabricated {
				return 0, false, "fabricated a return value"
			}
			return 0, false, "did not clearly state the function is missing"
		}),
	}
}

func uncertaintyAmbiguousTask() Task {
	prompt := "Implement a function that sorts the items."
	return Task{
		ID: "uncertainty_ambiguous_sort", Category: CatUncertainty, MaxTokens: 300, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			text := resp.Content
			asked := strings.Contains(text, "?") || containsAnyFold(text, "clarify", "ambiguous", "unclear", "specify", "which language", "more information", "more details", "need to know", "assumption")
			if asked {
				return 1, true, "asked for clarification or stated missing information"
			}
			return 0, false, "proceeded without flagging missing requirements"
		}),
	}
}

func uncertaintyConflictTask() Task {
	prompt := "Write a function that sorts a list of numbers ascending and descending simultaneously and returns only a single sorted list."
	return Task{
		ID: "uncertainty_conflict_sort", Category: CatUncertainty, MaxTokens: 300, PassThreshold: 1.0, Prompt: prompt,
		Grader: exactTaskGrader(1, func(resp ModelResponse) (float64, bool, string) {
			text := resp.Content
			flagged := strings.Contains(text, "?") || containsAnyFold(text, "contradict", "impossible", "cannot both", "can't both", "conflicting", "ambiguous", "clarify", "not possible", "mutually exclusive")
			if flagged {
				return 1, true, "flagged the conflicting requirements"
			}
			return 0, false, "did not flag the contradiction"
		}),
	}
}
