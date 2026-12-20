package quality

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultReference describes the model the task defines as the minimum quality
// bar. The facts were checked against official OpenAI documentation on
// 2026-12-17 (see docs/research/2026-12-17/reference-model.md).
func DefaultReference() ReferenceInfo {
	return ReferenceInfo{
		Name:            "GPT-5.6 Luna",
		Provider:        "OpenAI",
		ModelID:         "gpt-5.6-luna",
		ReasoningConfig: "reasoning_effort: none|low|medium(default)|high|xhigh|max (Artificial Analysis figures use Max)",
		ContextWindow:   1050000,
		MaxOutputTokens: 128000,
		Pricing:         "$0.20/1M input, $1.20/1M output (paid API; free tier not supported)",
		SourceURLs: []string{
			"https://developers.openai.com/api/docs/models/gpt-5.6-luna",
			"https://openai.com/index/gpt-5-6/",
			"https://openrouter.ai/openai/gpt-5.6-luna",
			"https://artificialanalysis.ai/models/gpt-5-6-luna",
		},
		IdentifiedAt: "2026-12-17",
		Notes:        "GPT-5.6 family (launched 2026-07-09), corresponds to the earlier nano tier. No dated snapshot ID is published; model ID is gpt-5.6-luna. OpenAI's rate-limit table says free tier: not supported.",
	}
}

// PendingBaseline returns a baseline that deliberately blocks approval until
// a live reference run on the identical tasks has been recorded.
func PendingBaseline() *Baseline {
	return &Baseline{
		Schema:          1,
		Reference:       DefaultReference(),
		LiveRunRecorded: false,
		Status:          "pending_live_reference_run",
		BlockingReason:  "No live reference-model run on these exact tasks has been recorded. GPT-5.6 Luna is a paid API model with no free tier; No authorized zero-cost measurement on this suite is currently available.",
		Categories:      map[string]CategoryBaseline{},
	}
}

// LoadBaseline reads a baseline JSON file. A missing file returns the pending
// baseline and no error so a fresh installation fails closed with a clear
// reason instead of crashing.
func LoadBaseline(path string) (*Baseline, error) {
	if strings.TrimSpace(path) == "" {
		return PendingBaseline(), nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return PendingBaseline(), nil
		}
		return nil, fmt.Errorf("reading baseline %s: %w", path, err)
	}
	var b Baseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("parsing baseline %s: %w", path, err)
	}
	if b.Reference.ModelID == "" {
		return nil, fmt.Errorf("baseline %s has no reference.model_id", path)
	}
	if b.Categories == nil {
		b.Categories = map[string]CategoryBaseline{}
	}
	return &b, nil
}

// SaveBaseline writes the baseline atomically.
func SaveBaseline(path string, b *Baseline) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// BaselineFromReport builds a live-recorded baseline from a reference-model
// report produced by this exact benchmark suite.
func BaselineFromReport(rep *Report, ref ReferenceInfo, tasksHash string) *Baseline {
	now := time.Now().UTC()
	b := &Baseline{
		Schema:          1,
		Reference:       ref,
		LiveRunRecorded: true,
		RecordedAt:      &now,
		RunsPerTask:     rep.RunsPerTask,
		TasksHash:       tasksHash,
		Categories:      make(map[string]CategoryBaseline, len(AllCategories)),
		Status:          "live_reference_recorded",
	}
	for _, cat := range AllCategories {
		score := 0.0
		if cr, ok := rep.Categories[cat]; ok {
			score = cr.Score
		}
		b.Categories[cat] = CategoryBaseline{
			ReferenceScore: score,
			Threshold:      score,
			Critical:       true,
		}
	}
	overall := rep.Overall
	b.Overall = &overall
	return b
}

// Evaluate compares a candidate report with the reference baseline. Every
// category is a hard gate: the candidate must reach at least the reference
// score in each one. Only a live-recorded reference baseline can approve.
func Evaluate(rep *Report, base *Baseline, tasksHash string) Verdict {
	v := Verdict{Status: "BLOCKED"}
	if base == nil {
		v.Reasons = append(v.Reasons, "no reference baseline configured")
		return v
	}
	v.Reference = base.Reference.Name
	v.BaselineRun = base.LiveRunRecorded
	if !base.LiveRunRecorded || len(base.Categories) == 0 {
		reason := base.BlockingReason
		if reason == "" {
			reason = "reference baseline has no live reference run"
		}
		v.Reasons = append(v.Reasons, reason)
		return v
	}
	if base.Reference.ModelID != DefaultReference().ModelID {
		v.Reasons = append(v.Reasons, "baseline is for a different reference model")
		return v
	}
	if base.TasksHash == "" || tasksHash == "" || base.TasksHash != tasksHash || rep.TasksHash != tasksHash {
		v.Reasons = append(v.Reasons, "benchmark task definitions changed since the reference baseline was recorded; re-record the reference run")
		return v
	}
	if rep.RunsPerTask < base.RunsPerTask || rep.RunsPerTask < 1 {
		v.Status = "FAILED"
		v.Reasons = append(v.Reasons, fmt.Sprintf("runs per task (%d) is below the reference baseline (%d)", rep.RunsPerTask, base.RunsPerTask))
		return v
	}
	if rep.Errors > 0 {
		v.Status = "FAILED"
		v.Reasons = append(v.Reasons, fmt.Sprintf("%d benchmark runs ended without a usable model response", rep.Errors))
	}
	failed := len(v.Reasons) > 0
	for _, cat := range AllCategories {
		cb, ok := base.Categories[cat]
		if !ok {
			v.Status = "FAILED"
			v.Reasons = append(v.Reasons, fmt.Sprintf("baseline has no threshold for category %s", cat))
			failed = true
			continue
		}
		cr, ok := rep.Categories[cat]
		if !ok {
			v.Status = "FAILED"
			v.Reasons = append(v.Reasons, fmt.Sprintf("candidate report has no score for category %s", cat))
			failed = true
			continue
		}
		passed := cr.Score+1e-9 >= cb.Threshold
		v.Checks = append(v.Checks, CategoryCheck{
			Category: cat, Candidate: cr.Score, Threshold: cb.Threshold,
			Reference: cb.ReferenceScore, Passed: passed,
		})
		if !passed {
			failed = true
			v.Reasons = append(v.Reasons, fmt.Sprintf("category %s: %.3f below required %.3f (reference %s %.3f)", cat, cr.Score, cb.Threshold, base.Reference.Name, cb.ReferenceScore))
		}
	}
	if base.Overall != nil && rep.Overall+1e-9 < *base.Overall {
		failed = true
		v.Reasons = append(v.Reasons, fmt.Sprintf("overall %.3f below reference %.3f", rep.Overall, *base.Overall))
	}
	if failed {
		v.Status = "FAILED"
	} else {
		v.Status = "PASSED"
	}
	return v
}
