// Package quality implements the reproducible model-quality benchmark and
// the reference-model gate used by the approval system.
//
// Every task has a deterministic, machine-checkable grader. A candidate model
// must meet or exceed the recorded reference model (GPT-5.6 Luna) in every
// category; a strong average cannot compensate for a weak critical category.
package quality

import "time"

// Categories covered by the benchmark.
const (
	CatFunctionalCode        = "functional_code"
	CatCodebaseUnderstanding = "codebase_understanding"
	CatBugDetection          = "bug_detection"
	CatHiddenRegression      = "hidden_regression"
	CatBugFixing             = "bug_fixing"
	CatArchitecture          = "architecture_understanding"
	CatLogicalReasoning      = "logical_reasoning"
	CatInstructionFollowing  = "instruction_following"
	CatToolCalling           = "tool_calling"
	CatLongContext           = "long_context"
	CatTestGeneration        = "test_generation"
	CatCodeReviewQuality     = "code_review_quality"
	CatSecurityReview        = "security_review"
	CatHallucination         = "hallucination_resistance"
	CatUncertainty           = "uncertainty_detection"
	CatConsistency           = "consistency"
)

// AllCategories is the full set of scored categories.
var AllCategories = []string{
	CatFunctionalCode, CatCodebaseUnderstanding, CatBugDetection, CatHiddenRegression,
	CatBugFixing, CatArchitecture, CatLogicalReasoning, CatInstructionFollowing,
	CatToolCalling, CatLongContext, CatTestGeneration, CatCodeReviewQuality,
	CatSecurityReview, CatHallucination, CatUncertainty, CatConsistency,
}

// Tool describes an OpenAI function tool exposed for tool_calling tasks.
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction is the function half of an OpenAI tool definition.
type ToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolCall is one tool call returned by the model.
type ToolCall struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ModelResponse is the normalized answer of one benchmark run.
type ModelResponse struct {
	Model        string
	Content      string
	ToolCalls    []ToolCall
	FinishReason string
	PromptTokens int
	OutputTokens int
	HTTPStatus   int
	Error        string
}

// Grade is the deterministic result of one task grader.
type Grade struct {
	Score  float64
	Pass   bool
	Detail string
}

// Task is one reproducible benchmark task.
type Task struct {
	ID            string
	Category      string
	Prompt        string
	System        string
	Tools         []Tool
	MaxTokens     int
	PassThreshold float64
	Grader        func(ModelResponse) Grade
}

// TaskReport aggregates all runs of one task.
type TaskReport struct {
	ID          string    `json:"id"`
	Category    string    `json:"category"`
	Runs        int       `json:"runs"`
	Passes      int       `json:"passes"`
	PassRate    float64   `json:"pass_rate"`
	AllRunsPass bool      `json:"all_runs_pass"`
	Consistent  bool      `json:"consistent"`
	MeanScore   float64   `json:"mean_score"`
	Scores      []float64 `json:"scores"`
	Details     []string  `json:"details,omitempty"`
}

// CategoryReport aggregates the tasks of one category.
type CategoryReport struct {
	Category string  `json:"category"`
	Score    float64 `json:"score"`
	Tasks    int     `json:"tasks"`
	Runs     int     `json:"runs"`
	Critical bool    `json:"critical"`
}

// Report is one complete benchmark run of a candidate model.
type Report struct {
	Schema       int                       `json:"schema"`
	ID           string                    `json:"id"`
	StartedAt    time.Time                 `json:"started_at"`
	FinishedAt   time.Time                 `json:"finished_at"`
	Endpoint     string                    `json:"endpoint"`
	Provider     string                    `json:"provider,omitempty"`
	Model        string                    `json:"model"`
	Reasoning    string                    `json:"reasoning_effort,omitempty"`
	RunsPerTask  int                       `json:"runs_per_task"`
	TasksHash    string                    `json:"tasks_hash"`
	Tasks        []TaskReport              `json:"tasks"`
	Categories   map[string]CategoryReport `json:"categories"`
	Overall      float64                   `json:"overall"`
	Consistency  float64                   `json:"consistency_same_outcome"`
	PromptTokens int                       `json:"prompt_tokens,omitempty"`
	OutputTokens int                       `json:"output_tokens,omitempty"`
	Errors       int                       `json:"errors,omitempty"`
	Verdict      *Verdict                  `json:"verdict,omitempty"`
}

// ReferenceInfo identifies the reference model the benchmark compares against.
type ReferenceInfo struct {
	Name            string   `json:"name"`
	Provider        string   `json:"provider"`
	ModelID         string   `json:"model_id"`
	ReasoningConfig string   `json:"reasoning_config"`
	ContextWindow   int      `json:"context_window,omitempty"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
	Pricing         string   `json:"pricing,omitempty"`
	SourceURLs      []string `json:"source_urls,omitempty"`
	IdentifiedAt    string   `json:"identified_at,omitempty"`
	Notes           string   `json:"notes,omitempty"`
}

// CategoryBaseline stores the reference score and the required threshold.
type CategoryBaseline struct {
	ReferenceScore float64 `json:"reference_score"`
	Threshold      float64 `json:"threshold"`
	Critical       bool    `json:"critical"`
}

// Baseline binds candidate approval to a recorded reference-model run on the
// exact same tasks and grading rules.
type Baseline struct {
	Schema          int                         `json:"schema"`
	Reference       ReferenceInfo               `json:"reference"`
	LiveRunRecorded bool                        `json:"live_run_recorded"`
	RecordedAt      *time.Time                  `json:"recorded_at,omitempty"`
	RunsPerTask     int                         `json:"runs_per_task"`
	TasksHash       string                      `json:"tasks_hash,omitempty"`
	Categories      map[string]CategoryBaseline `json:"categories"`
	Overall         *float64                    `json:"overall_reference_score,omitempty"`
	Status          string                      `json:"status"`
	BlockingReason  string                      `json:"blocking_reason,omitempty"`
}

// CategoryCheck is one per-category comparison result.
type CategoryCheck struct {
	Category  string  `json:"category"`
	Candidate float64 `json:"candidate_score"`
	Threshold float64 `json:"required_threshold"`
	Reference float64 `json:"reference_score"`
	Passed    bool    `json:"passed"`
}

// Verdict is the approval recommendation of the gate.
type Verdict struct {
	Status      string          `json:"status"` // PASSED, FAILED, BLOCKED
	Reasons     []string        `json:"reasons,omitempty"`
	Checks      []CategoryCheck `json:"checks,omitempty"`
	Reference   string          `json:"reference_model,omitempty"`
	BaselineRun bool            `json:"baseline_live_run_recorded"`
}
