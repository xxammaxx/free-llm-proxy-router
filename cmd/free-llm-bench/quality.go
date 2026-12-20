package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/approval"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/quality"
)

type qualityOptions struct {
	cfgFile         string
	endpoint        string
	model           string
	provider        string
	apiKeyEnv       string
	headers         []string
	runs            int
	reasoningEffort string
	temperature     float64
	timeout         time.Duration
	retries         int
	tasks           string
	output          string
	markdown        string
	baseline        string
	approvalStore   string
	approve         bool
	recordReference bool
	allowPaidRef    bool
	listTasks       bool
	printBaseline   bool
}

func qualityCommand() *cobra.Command {
	o := &qualityOptions{}
	cmd := &cobra.Command{
		Use:   "quality",
		Short: "Run the reproducible model-quality benchmark against the GPT-5.6 Luna reference baseline",
		Long: "Runs deterministic coding, review, tool-calling, long-context and reliability tasks over an\n" +
			"configurable OpenAI-compatible endpoint, grades them in an isolated sandbox, compares every\n" +
			"category with the recorded GPT-5.6 Luna reference baseline and optionally records the verdict\n" +
			"in the persistent approval store. API keys are read from the environment and never logged.",
		RunE: o.run,
	}
	f := cmd.Flags()
	f.StringVarP(&o.cfgFile, "config", "c", "", "proxy config file (for approval store/benchmark paths)")
	f.StringVar(&o.endpoint, "endpoint", "http://127.0.0.1:8080/v1", "OpenAI-compatible base URL to benchmark (router or isolated provider endpoint)")
	f.StringVar(&o.model, "model", "", "model ID to benchmark (required)")
	f.StringVar(&o.provider, "provider", "", "provider ID in the proxy config (required with --approve)")
	f.StringVar(&o.apiKeyEnv, "api-key-env", "BENCH_API_KEY", "environment variable holding the API key / proxy token (never pass keys on the command line)")
	f.StringArrayVar(&o.headers, "header", nil, "extra HTTP header in 'Name: value' form (repeatable)")
	f.IntVar(&o.runs, "runs", 3, "independent runs per task")
	f.StringVar(&o.reasoningEffort, "reasoning-effort", "", "reasoning_effort sent with each request (also stored as an approved model override)")
	f.Float64Var(&o.temperature, "temperature", 0, "sampling temperature for benchmark requests")
	f.DurationVar(&o.timeout, "timeout", 180*time.Second, "per-request timeout")
	f.IntVar(&o.retries, "retries", 1, "retries on 429/5xx/transport errors")
	f.StringVar(&o.tasks, "tasks", "", "comma-separated task IDs to run (default: all)")
	f.StringVarP(&o.output, "output", "o", "", "JSON report output path (default: state benchmarks dir/<report-id>.json)")
	f.StringVar(&o.markdown, "markdown", "", "optional Markdown report output path")
	f.StringVar(&o.baseline, "baseline", "", "reference baseline JSON (default: configs/quality-baseline.json, else pending baseline)")
	f.StringVar(&o.approvalStore, "approval-store", "", "approval store path override (default from config)")
	f.BoolVar(&o.approve, "approve", false, "write the verdict to the persistent approval store")
	f.BoolVar(&o.recordReference, "record-reference", false, "record this run as the live reference baseline (for GPT-5.6 Luna; paid API access required)")
	f.BoolVar(&o.allowPaidRef, "allow-paid-reference", false, "explicit confirmation that recording the reference run may call a paid API")
	f.BoolVar(&o.listTasks, "list-tasks", false, "list benchmark tasks and exit")
	f.BoolVar(&o.printBaseline, "print-baseline", false, "print the loaded reference baseline and exit")
	return cmd
}

func (o *qualityOptions) run(cmd *cobra.Command, args []string) error {
	tasks := quality.AllTasks()
	if o.tasks != "" {
		want := map[string]bool{}
		for _, id := range strings.Split(o.tasks, ",") {
			want[strings.TrimSpace(id)] = true
		}
		var filtered []quality.Task
		for _, t := range tasks {
			if want[t.ID] {
				filtered = append(filtered, t)
			}
		}
		if len(filtered) != len(want) {
			return fmt.Errorf("unknown task id in --tasks")
		}
		tasks = filtered
	}
	if o.listTasks {
		for _, t := range tasks {
			fmt.Printf("%-32s %s\n", t.ID, t.Category)
		}
		return nil
	}

	cfg, err := config.Load(o.cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	baselinePath := o.baseline
	if baselinePath == "" {
		baselinePath = config.FindDataFile("quality-baseline.json", o.cfgFile)
	}
	baseline, err := quality.LoadBaseline(baselinePath)
	if err != nil {
		return fmt.Errorf("loading baseline: %w", err)
	}

	if o.printBaseline {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(baseline)
	}

	if o.recordReference {
		if !o.allowPaidRef {
			return fmt.Errorf("refusing to record a reference baseline without --allow-paid-reference: GPT-5.6 Luna has no free tier and this call is paid")
		}
		if o.model != quality.DefaultReference().ModelID {
			return fmt.Errorf("reference baseline must be recorded with model %q (got %q)", quality.DefaultReference().ModelID, o.model)
		}
	}

	if strings.TrimSpace(o.model) == "" {
		return fmt.Errorf("--model is required")
	}

	if (o.approve || o.recordReference) && (o.tasks != "" || o.runs < 3) {
		return fmt.Errorf("qualification and reference recording require the full suite and at least three runs per task")
	}
	if o.approve && o.recordReference {
		return fmt.Errorf("run reference recording and qualification separately")
	}

	// Resolve approval binding before the run when approval bookkeeping is requested.
	var binding approval.Binding
	var store *approval.Store
	var entry catalog.CatalogEntry
	var providerCfg config.ProviderConfig
	if o.approve {
		if o.provider == "" {
			return fmt.Errorf("--provider is required with --approve")
		}
		found := false
		for i := range cfg.Providers {
			if cfg.Providers[i].ID == o.provider {
				providerCfg = cfg.Providers[i]
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("provider %q not found in config", o.provider)
		}
		cat, err := catalog.Load(config.CatalogReadPath(cfg.Catalog.Path, o.cfgFile))
		if err != nil {
			return fmt.Errorf("loading catalog: %w", err)
		}
		e := cat.Find(o.provider, o.model)
		if e == nil {
			return fmt.Errorf("model %q is not in the free catalog for provider %q; run free-llm-scan update first", o.model, o.provider)
		}
		if strings.TrimRight(o.endpoint, "/") != strings.TrimRight(providerCfg.BaseURL, "/") || len(o.headers) != 0 {
			return fmt.Errorf("qualification requires the configured provider endpoint and disallows custom headers")
		}
		if verdict := approval.EvaluateProvider(&providerCfg, true, cfg.Proxy.CommercialUse, cfg.Proxy.RequireNoTraining); !verdict.Allowed {
			return fmt.Errorf("qualification blocked: %s (%s)", verdict.Status, verdict.Reason)
		}
		if verdict := approval.EvaluateFreeModel(*e, time.Now()); !verdict.Allowed {
			return fmt.Errorf("qualification blocked: %s (%s)", verdict.Status, verdict.Reason)
		}
		entry = *e
		binding = approval.BindingFor(providerCfg, entry)
		storePath := o.approvalStore
		if storePath == "" {
			storePath = cfg.Proxy.ApprovalPath
		}
		if storePath == "" {
			storePath = config.StateFilePath("approvals.json")
		}
		store, err = approval.Open(storePath)
		if err != nil {
			return fmt.Errorf("opening approval store: %w", err)
		}
		if !baseline.LiveRunRecorded || baseline.Reference.ModelID != quality.DefaultReference().ModelID ||
			baseline.TasksHash != quality.TasksHash(tasks) || baseline.RunsPerTask < 3 {
			if _, err := store.Put(approval.Record{
				Binding: binding, Status: approval.StatusReferenceBlocked,
				Reason:         "matching GPT-5.6 Luna reference results are unavailable",
				ReferenceModel: quality.DefaultReference().ModelID,
			}, "free-llm-bench"); err != nil {
				return err
			}
			return fmt.Errorf("qualification blocked: matching GPT-5.6 Luna reference results are unavailable")
		}
		overrides := map[string]any{"temperature": o.temperature}
		if o.reasoningEffort != "" {
			overrides["reasoning_effort"] = o.reasoningEffort
		}
		if _, err := store.Put(approval.Record{
			Binding: binding, Status: approval.StatusBenchmarkRunning,
			Reason: "quality benchmark running", ReferenceModel: baseline.Reference.Name,
			Overrides: overrides,
		}, "free-llm-bench"); err != nil {
			return fmt.Errorf("marking benchmark running: %w", err)
		}
	}

	apiKey := ""
	if o.apiKeyEnv != "" {
		apiKey = os.Getenv(o.apiKeyEnv)
	}
	headers := map[string]string{}
	for _, h := range o.headers {
		parts := strings.SplitN(h, ":", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid --header %q (want 'Name: value')", h)
		}
		headers[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	if o.approve {
		apiKey = ""
		if header, value := providerCfg.ResolvedAuth(); value != "" && value != "Bearer " {
			headers[header] = value
		}
		for header, value := range providerCfg.ExtraHeaders {
			headers[header] = value
		}
	}
	runner := &quality.Runner{
		Endpoint: o.endpoint, APIKey: apiKey, Model: o.model, Provider: o.provider,
		ReasoningEffort: o.reasoningEffort, Temperature: o.temperature,
		RequestTimeout: o.timeout, Retries: o.retries, Headers: headers,
		RequireModelID: o.approve || o.recordReference,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	rep, err := runner.Run(ctx, tasks, o.runs)
	if err != nil {
		return fmt.Errorf("running benchmark: %w", err)
	}

	verdict := quality.Evaluate(rep, baseline, rep.TasksHash)
	rep.Verdict = &verdict

	benchDir := cfg.Proxy.BenchmarksDir
	if benchDir == "" {
		benchDir = config.StateFilePath("benchmarks")
	}
	jsonPath := o.output
	if jsonPath == "" {
		jsonPath = filepath.Join(benchDir, rep.ID+".json")
	}
	if err := quality.WriteReport(jsonPath, rep); err != nil {
		return fmt.Errorf("writing report: %w", err)
	}
	mdPath := o.markdown
	if mdPath == "" {
		mdPath = strings.TrimSuffix(jsonPath, ".json") + ".md"
	}
	_ = quality.WriteReportMarkdown(mdPath, rep, &verdict)

	if o.recordReference {
		if rep.Errors > 0 {
			return fmt.Errorf("reference recording blocked: %d unsuccessful benchmark requests", rep.Errors)
		}
		ref := quality.DefaultReference()
		newBase := quality.BaselineFromReport(rep, ref, rep.TasksHash)
		out := o.baseline
		if out == "" {
			out = config.StateFilePath("quality-baseline.json")
		}
		if err := quality.SaveBaseline(out, newBase); err != nil {
			return fmt.Errorf("saving baseline: %w", err)
		}
		fmt.Printf("Recorded live reference baseline for %s at %s\n", ref.Name, out)
	}

	if o.approve && store != nil {
		rec := approval.Record{
			Binding: binding, ReferenceModel: baseline.Reference.Name,
			BenchmarkRunID: rep.ID, Evidence: "quality benchmark report " + jsonPath,
			Scores: map[string]float64{},
		}
		for cat, cr := range rep.Categories {
			rec.Scores[cat] = cr.Score
		}
		rec.Overrides = map[string]any{"temperature": o.temperature}
		if o.reasoningEffort != "" {
			rec.Overrides["reasoning_effort"] = o.reasoningEffort
		}
		switch verdict.Status {
		case "PASSED":
			rec.Status = approval.StatusPassed
			rec.Reason = "quality benchmark passed against " + baseline.Reference.Name + " in every category"
		case "FAILED":
			rec.Status = approval.StatusFailed
			rec.Reason = truncateText("quality benchmark failed: "+strings.Join(verdict.Reasons, "; "), 500)
		default:
			rec.Status = approval.StatusReferenceBlocked
			rec.Reason = truncateText("benchmark completed but approval is blocked: "+strings.Join(verdict.Reasons, "; "), 500)
		}
		if _, err := store.Put(rec, "free-llm-bench"); err != nil {
			return fmt.Errorf("updating approval store: %w", err)
		}
		fmt.Printf("Approval record updated: status=%s\n", rec.Status)
	}

	fmt.Printf("Benchmark %s finished: overall=%.3f consistency=%.3f errors=%d\n", rep.ID, rep.Overall, rep.Consistency, rep.Errors)
	fmt.Printf("Gate verdict: %s\n", verdict.Status)
	for _, r := range verdict.Reasons {
		fmt.Printf("  - %s\n", r)
	}
	fmt.Printf("Report: %s\n", jsonPath)
	if baseline.Status == "pending_live_reference_run" {
		fmt.Printf("Note: %s\n", baseline.BlockingReason)
	}
	return nil
}

func truncateText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
