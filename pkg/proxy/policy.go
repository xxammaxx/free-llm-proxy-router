package proxy

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/approval"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/provenance"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/quota"
)

// Gate holds the hard approval and zero-cost policy for one config
// generation. A nil Gate means "no gating" (used only by direct library tests
// and when both proxy.zero_cost and proxy.require_model_approval are false).
type Gate struct {
	Approval          *approval.Store
	Quota             *quota.Tracker
	ZeroCost          bool
	RequireApproval   bool
	CommercialUse     bool
	RequireNoTraining bool
}

// Strict reports whether policy filtering is active.
func (g *Gate) Strict() bool { return g != nil && (g.ZeroCost || g.RequireApproval) }

type gateVerdict struct {
	Allowed bool
	Status  approval.Status
	Reason  string
	Record  *approval.Record
}

// CheckEntry evaluates provider policy and the model approval binding.
func (g *Gate) CheckEntry(p *config.ProviderConfig, e catalog.CatalogEntry, now time.Time) gateVerdict {
	if g == nil {
		return gateVerdict{Allowed: true}
	}
	if p == nil {
		return gateVerdict{Status: approval.StatusProviderUnavailable, Reason: "provider not configured"}
	}
	verdict := approval.EvaluateProvider(p, g.ZeroCost, g.CommercialUse, g.RequireNoTraining)
	if !verdict.Allowed {
		return gateVerdict{Status: verdict.Status, Reason: verdict.Reason}
	}
	if approval.IsDynamicRouterModel(e.ModelID) && g.Strict() {
		return gateVerdict{
			Status: approval.StatusUntested,
			Reason: "dynamic router model: the actual model that answers is not verifiable",
		}
	}
	if g.ZeroCost {
		if !e.IsFree || e.TierType == "credit" {
			return gateVerdict{Status: approval.StatusCostRisk, Reason: "catalog entry is not explicitly free"}
		}
		if p.ID == "openrouter" || p.ID == "kilo-gateway" {
			prices, _ := e.Metadata["pricing"].(map[string]any)
			if !strings.HasSuffix(e.ModelID, ":free") || strings.HasPrefix(e.ModelID, "~") || !approval.ExplicitFreePrices(prices) {
				return gateVerdict{Status: approval.StatusCostRisk, Reason: "gateway requires an explicit :free model with zero prices"}
			}
			if e.LastVerifiedAt.IsZero() || e.LastVerifiedAt.After(now) || now.Sub(e.LastVerifiedAt) > 24*time.Hour {
				return gateVerdict{Status: approval.StatusRevalidationRequired, Reason: "gateway catalog pricing must be refreshed"}
			}
		}
	}
	if g.RequireApproval {
		if g.Approval == nil {
			return gateVerdict{Status: approval.StatusUntested, Reason: "approval store not initialized"}
		}
		eff := g.Approval.ResolveAt(approval.BindingFor(*p, e), now)
		if !eff.AllowsUse() {
			reason := eff.Reason
			if reason == "" {
				reason = "model is not approved"
			}
			return gateVerdict{Status: eff.Status, Reason: reason, Record: eff.Record}
		}
		return gateVerdict{Allowed: true, Status: eff.Status, Reason: eff.Reason, Record: eff.Record}
	}
	return gateVerdict{Allowed: true, Status: approval.StatusPassed, Reason: "approval gate disabled"}
}

// ErrNoApprovedModels is returned when every free candidate is blocked by the
// zero-cost/approval policy. The server maps it to a controlled 503 pause.
var ErrNoApprovedModels = errors.New("no approved zero-cost models are available")

// GateBlockedError carries the dominant block reason for API responses.
type GateBlockedError struct {
	Candidates int
	Blocked    int
	Status     approval.Status
	Reason     string
	ResetAt    time.Time
}

func (e *GateBlockedError) Error() string {
	if e == nil {
		return ErrNoApprovedModels.Error()
	}
	msg := fmt.Sprintf("%s: %d of %d free models blocked", ErrNoApprovedModels.Error(), e.Blocked, e.Candidates)
	if e.Status != "" {
		msg += fmt.Sprintf(" (last status %s: %s)", e.Status, e.Reason)
	}
	return msg
}

func (e *GateBlockedError) Unwrap() error { return ErrNoApprovedModels }

// Trace collects provenance information for one incoming request across the
// fallback chain. Safe for concurrent use in parallel strategies.
type Trace struct {
	mu sync.Mutex

	ID             string
	Context        provenance.Record
	RequestedModel string
	Reasoning      map[string]any

	usedProvider     string
	usedModel        string
	modelVersion     string
	approvalStatus   string
	benchmarkRunID   string
	promptTokens     int
	completionTokens int
	switches         []provenance.Switch
	attempts         int
	blockedCount     int
	blockedSummary   []string
	lastAttempt      *traceAttempt
	mismatch         string
	outcome          string

	started    time.Time
	statusCode int
	errMsg     string
	finished   bool
	logged     bool
}

type traceAttempt struct {
	provider, model, outcome, reason string
	status                           int
}

func newRequestTrace(id string, ctx provenance.Record, requestedModel string, reasoning map[string]any) *Trace {
	return &Trace{ID: id, Context: ctx, RequestedModel: requestedModel, Reasoning: reasoning, started: time.Now()}
}

// Finish records the final outcome of the request for provenance logging.
func (t *Trace) Finish(outcome string, statusCode int, errMsg string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.outcome = outcome
	t.statusCode = statusCode
	t.errMsg = errMsg
	t.finished = true
	t.mu.Unlock()
}

// SuccessHeaders returns response headers that make the actually used model
// and approval state verifiable by the client.
func (t *Trace) SuccessHeaders() map[string]string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	h := map[string]string{}
	if t.usedProvider != "" {
		h["X-Used-Provider"] = t.usedProvider
	}
	if t.usedModel != "" {
		h["X-Used-Model"] = t.usedModel
	}
	if t.approvalStatus != "" {
		h["X-Approval-Status"] = t.approvalStatus
	}
	if t.ID != "" {
		h["X-Request-Id"] = t.ID
	}
	return h
}

func (t *Trace) flushRecord(statusCode int, errMsg string) provenance.Record {
	rec := t.BuildProvenance()
	t.mu.Lock()
	rec.StatusCode = statusCode
	if errMsg != "" {
		rec.Error = errMsg
	} else {
		rec.Error = t.errMsg
	}
	rec.DurationMs = time.Since(t.started).Milliseconds()
	if rec.Outcome == "" {
		rec.Outcome = "completed"
	}
	t.logged = true
	t.mu.Unlock()
	return rec
}

// AddBlocked records a candidate excluded by the approval/zero-cost gate.
func (t *Trace) AddBlocked(providerID, modelID string, status approval.Status, reason string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.blockedCount++
	if len(t.blockedSummary) < 8 {
		t.blockedSummary = append(t.blockedSummary, fmt.Sprintf("%s/%s:%s:%s", providerID, modelID, status, reason))
	}
}

func (t *Trace) blockedTotal() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.blockedCount
}

// BeginAttempt records a model switch when the chain moves to another model.
func (t *Trace) BeginAttempt(providerID, modelID string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lastAttempt != nil && (t.lastAttempt.provider != providerID || t.lastAttempt.model != modelID) {
		t.switches = append(t.switches, provenance.Switch{
			Time:           time.Now().UTC(),
			FromProvider:   t.lastAttempt.provider,
			FromModel:      t.lastAttempt.model,
			ToProvider:     providerID,
			ToModel:        modelID,
			Reason:         t.lastAttempt.reason,
			ApprovalStatus: string(approval.StatusPassed),
		})
	}
}

// EndAttempt records the outcome of one upstream attempt.
func (t *Trace) EndAttempt(providerID, modelID, outcome, reason string, status int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.attempts++
	t.lastAttempt = &traceAttempt{provider: providerID, model: modelID, outcome: outcome, reason: reason, status: status}
}

// MarkSuccess records the final provider/model that served the request.
func (t *Trace) markSuccess(providerID, requestedModel, approvalStatus, benchmarkRunID, modelVersion string, body map[string]any, resp *Response) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.usedProvider = providerID
	t.Reasoning = extractReasoningConfig(body)
	usage := responseUsage(resp)
	t.promptTokens = usage.PromptTokens
	t.completionTokens = usage.CompletionTokens
	usedModel := resp.UsedModel
	t.usedModel = usedModel
	if t.usedModel == "" {
		t.usedModel = requestedModel
	}
	if usedModel != "" && requestedModel != "" && usedModel != requestedModel {
		t.mismatch = fmt.Sprintf("requested %s but provider returned %s", requestedModel, usedModel)
	}
	t.approvalStatus = approvalStatus
	t.benchmarkRunID = benchmarkRunID
	t.modelVersion = modelVersion
}

func (t *Trace) SetOutcome(outcome string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.outcome = outcome
	t.mu.Unlock()
}

// BuildProvenance assembles the audit record for this request. It contains
// no prompt or response content, only identity, model, approval and outcome.
func (t *Trace) BuildProvenance() provenance.Record {
	if t == nil {
		return provenance.Record{Type: "inference"}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := provenance.Record{
		ID:               t.ID,
		Type:             "inference",
		Time:             time.Now().UTC(),
		Provider:         t.usedProvider,
		RequestedModel:   t.RequestedModel,
		UsedModel:        t.usedModel,
		ModelVersion:     t.modelVersion,
		ReasoningConfig:  t.Reasoning,
		ApprovalStatus:   t.approvalStatus,
		BenchmarkRunID:   t.benchmarkRunID,
		PromptTokens:     t.promptTokens,
		CompletionTokens: t.completionTokens,
		Outcome:          t.outcome,
		ModelSwitches:    append([]provenance.Switch(nil), t.switches...),
		SwitchReason:     t.mismatch,
	}
	c := t.Context
	rec.AgentID = c.AgentID
	rec.AgentProfile = c.AgentProfile
	rec.SessionID = c.SessionID
	rec.TaskID = c.TaskID
	rec.ParentTaskID = c.ParentTaskID
	rec.Repository = c.Repository
	rec.Worktree = c.Worktree
	rec.Commit = c.Commit
	rec.Client = c.Client
	if t.usedModel != "" {
		rec.ModelID = t.usedModel
	} else {
		rec.ModelID = t.RequestedModel
	}
	if t.attempts > 0 || t.blockedCount > 0 {
		rec.Metadata = map[string]any{
			"upstream_attempts": t.attempts,
			"blocked_models":    t.blockedCount,
		}
		if len(t.blockedSummary) > 0 {
			rec.Metadata["blocked_examples"] = append([]string(nil), t.blockedSummary...)
		}
	}
	return rec
}

func (t *Trace) setUsage(usage completionUsage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.promptTokens = usage.PromptTokens
	t.completionTokens = usage.CompletionTokens
}

type completionUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

func responseUsage(resp *Response) completionUsage {
	var parsed struct {
		Usage completionUsage `json:"usage"`
	}
	if resp != nil && len(resp.Body) > 0 {
		_ = json.Unmarshal(resp.Body, &parsed)
	}
	return parsed.Usage
}

func responseUsageTokens(resp *Response) int64 {
	usage := responseUsage(resp)
	if usage.TotalTokens > 0 {
		return int64(usage.TotalTokens)
	}
	return int64(usage.PromptTokens + usage.CompletionTokens)
}

func estimateOutputTokens(body map[string]any, limits config.FreeLimitsConfig) int64 {
	if body != nil {
		if v, ok := toInt(body["max_tokens"]); ok && v > 0 {
			return int64(v)
		}
	}
	if limits.MaxOutputTokens > 0 {
		return int64(limits.MaxOutputTokens)
	}
	return 1024
}

// strictChatBody forwards standard chat inputs and drops client-controlled
// billing, model routing and inference settings.
func strictChatBody(body map[string]any) map[string]any {
	out := make(map[string]any, len(body))
	for _, key := range []string{
		"model", "messages", "stream", "stream_options", "max_tokens", "response_format",
		"tools", "tool_choice", "parallel_tool_calls",
	} {
		if value, ok := body[key]; ok {
			out[key] = value
		}
	}
	return out
}

// Provider-executed tools can carry separate fees. The router accepts
// function definitions for execution by the client.
func unsupportedStrictTools(body map[string]any) string {
	raw := body["tools"]
	if raw == nil {
		return ""
	}
	tools, ok := raw.([]any)
	if !ok {
		return "tools must be a list of client-executed functions"
	}
	for _, rawTool := range tools {
		tool, ok := rawTool.(map[string]any)
		if !ok || tool["type"] != "function" {
			return "provider-executed tools are unavailable in strict mode"
		}
	}
	return ""
}

func applyApprovalOverrides(body map[string]any, rec *approval.Record) {
	if rec == nil || len(rec.Overrides) == 0 || body == nil {
		return
	}
	for _, key := range []string{"reasoning_effort", "reasoning", "thinking", "temperature", "top_p"} {
		if value, ok := rec.Overrides[key]; ok {
			body[key] = value
		}
	}
}

// buildPolicyResources opens (or reuses) the approval store, quota ledger and
// provenance log for a configuration. Fail-closed: an unreadable approval
// store or quota ledger stops startup/reload instead of silently disabling
// the gate.
func buildPolicyResources(cfg *config.Config, prev *configState) (*Gate, *provenance.Logger, error) {
	active := cfg.Proxy.ZeroCost || cfg.Proxy.RequireModelApproval

	apPath := cfg.Proxy.ApprovalPath
	if apPath == "" && cfg.Proxy.RequireModelApproval {
		apPath = config.StateFilePath("approvals.json")
	}
	var store *approval.Store
	if prev != nil && prev.gate != nil && prev.gate.Approval != nil && prev.gate.Approval.Path() == config.ExpandHome(apPath) {
		store = prev.gate.Approval
	} else {
		var err error
		store, err = approval.Open(apPath)
		if err != nil {
			return nil, nil, fmt.Errorf("approval store: %w", err)
		}
	}

	qp := cfg.Proxy.QuotaPath
	if qp == "" && active {
		qp = config.StateFilePath("quota.json")
	}
	var qt *quota.Tracker
	if prev != nil && prev.gate != nil && prev.gate.Quota != nil && prev.gate.Quota.Path() == config.ExpandHome(qp) {
		qt = prev.gate.Quota
	} else {
		var err error
		qt, err = quota.Open(qp)
		if err != nil {
			return nil, nil, fmt.Errorf("quota ledger: %w", err)
		}
	}

	pp := cfg.Proxy.ProvenancePath
	if pp == "" && active {
		pp = config.StateFilePath("provenance.jsonl")
	}
	var plog *provenance.Logger
	if prev != nil && prev.provenance != nil && prev.provenance.Path() == config.ExpandHome(pp) {
		plog = prev.provenance
	} else {
		var err error
		plog, err = provenance.Open(pp, provenance.DefaultMaxBytes)
		if err != nil {
			return nil, nil, fmt.Errorf("provenance log: %w", err)
		}
		if prev != nil && prev.provenance != nil {
			prev.provenance.Close()
		}
	}

	gate := &Gate{
		Approval:          store,
		Quota:             qt,
		ZeroCost:          cfg.Proxy.ZeroCost,
		RequireApproval:   cfg.Proxy.RequireModelApproval,
		CommercialUse:     cfg.Proxy.CommercialUse,
		RequireNoTraining: cfg.Proxy.RequireNoTraining,
	}
	return gate, plog, nil
}

// Approved returns the approval store of the running configuration (nil when
// the gate is disabled and no store was opened).
func (s *Server) Approved() *approval.Store {
	if st := s.conf.Load(); st != nil && st.gate != nil {
		return st.gate.Approval
	}
	return nil
}

// QuotaLedger returns the quota tracker of the running configuration.
func (s *Server) QuotaLedger() *quota.Tracker {
	if st := s.conf.Load(); st != nil && st.gate != nil {
		return st.gate.Quota
	}
	return nil
}

// Provenance returns the provenance logger of the running configuration.
func (s *Server) Provenance() *provenance.Logger {
	if st := s.conf.Load(); st != nil {
		return st.provenance
	}
	return nil
}

// strictPolicy reports whether policy filtering is active on this chain.
func (fc *FallbackChain) strictPolicy() bool { return fc.Gate != nil && fc.Gate.Strict() }

// providerConfig returns the configured provider by ID, including disabled
// providers and providers with missing keys, so the gate can explain why they
// are blocked.
func (fc *FallbackChain) providerConfig(id string) *config.ProviderConfig {
	for i := range fc.Cfg.Providers {
		if fc.Cfg.Providers[i].ID == id {
			return &fc.Cfg.Providers[i]
		}
	}
	return nil
}

// catalogEntry finds the catalog entry for provider/model, falling back to a
// minimal synthesized entry (whose fingerprint will not match a stored
// approval, which is the safe default).
func (fc *FallbackChain) catalogEntry(providerID, modelID string) catalog.CatalogEntry {
	if fc.Catalog != nil {
		if e := fc.Catalog.Find(providerID, modelID); e != nil {
			return *e
		}
	}
	for _, e := range fc.Free {
		if e.ProviderID == providerID && e.ModelID == modelID {
			return e
		}
	}
	return catalog.CatalogEntry{ProviderID: providerID, ModelID: modelID}
}

func statusRank(s approval.Status) int {
	switch s {
	case approval.StatusProviderUnavailable:
		return 6
	case approval.StatusCostRisk:
		return 5
	case approval.StatusTOSRestricted:
		return 4
	case approval.StatusRevalidationRequired:
		return 3
	case approval.StatusFailed:
		return 3
	case approval.StatusQuotaExhausted:
		return 2
	case approval.StatusBenchmarkRunning, approval.StatusReferenceBlocked:
		return 2
	case approval.StatusUntested:
		return 1
	}
	return 0
}

func outcomeName(o outcome) string {
	switch o {
	case outSuccess:
		return "success"
	case outEmpty:
		return "empty_completion"
	case outModelFail:
		return "model_failed"
	case outProviderFail:
		return "provider_failed"
	case outSkipModel:
		return "skipped_model"
	case outSkipProvider:
		return "skipped_provider"
	}
	return "unknown"
}

func attemptReason(res attemptResult) string {
	if res.blocked {
		if res.blockReason != "" {
			return res.blockReason
		}
		return "blocked by policy"
	}
	if res.resp != nil && res.resp.StatusCode != 0 && res.outcome != outSuccess {
		return fmt.Sprintf("HTTP %d", res.resp.StatusCode)
	}
	switch res.outcome {
	case outEmpty:
		return "empty completion"
	case outSkipModel:
		return "cooldown or quota"
	case outSkipProvider:
		return "provider unavailable"
	}
	return ""
}

func responseStatus(resp *Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

// markTraceSuccess records the final provider/model of a successful attempt.
func (fc *FallbackChain) markTraceSuccess(res attemptResult, providerID, modelID string, body map[string]any) {
	if fc.Trace == nil || res.outcome != outSuccess || res.resp == nil {
		return
	}
	status, bench, version := "", "", ""
	if fc.Gate != nil {
		entry := fc.catalogEntry(providerID, modelID)
		version = approval.ModelVersion(entry)
		v := fc.Gate.CheckEntry(fc.providerConfig(providerID), entry, time.Now())
		status = string(v.Status)
		if v.Record != nil {
			bench = v.Record.BenchmarkRunID
		}
	}
	fc.Trace.markSuccess(providerID, modelID, status, bench, version, body, res.resp)
}

// modelVerdict evaluates a specific catalog entry through the gate. Used by
// the direct-model route and admin API.
func (g *Gate) modelVerdict(cfg *config.Config, e catalog.CatalogEntry, now time.Time) gateVerdict {
	var p *config.ProviderConfig
	for i := range cfg.Providers {
		if cfg.Providers[i].ID == e.ProviderID {
			p = &cfg.Providers[i]
			break
		}
	}
	return g.CheckEntry(p, e, now)
}

func newTraceID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("req-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// extractReasoningConfig keeps only small scalar inference settings from the
// request body for provenance. Prompt and message content are never copied.
func extractReasoningConfig(raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, k := range []string{"reasoning_effort", "reasoning", "thinking", "temperature", "top_p", "max_tokens"} {
		v, ok := raw[k]
		if !ok {
			continue
		}
		switch val := v.(type) {
		case string:
			if len(val) > 40 {
				val = val[:40]
			}
			out[k] = val
		case float64, int, bool:
			out[k] = val
		case map[string]any:
			// e.g. reasoning: {"effort": "high", "max_tokens": 4096}: keep
			// only small scalar children.
			sub := map[string]any{}
			for sk, sv := range val {
				switch sc := sv.(type) {
				case string:
					if len(sc) > 40 {
						sc = sc[:40]
					}
					sub[sk] = sc
				case float64, int, bool:
					sub[sk] = sc
				}
			}
			if len(sub) > 0 {
				out[k] = sub
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// flushTrace writes the provenance record for a finished request. It never
// logs Authorization headers or request/response bodies.
func (s *Server) flushTrace(conf *configState, trace *Trace) {
	if conf == nil || conf.provenance == nil || trace == nil || !conf.provenance.Enabled() {
		return
	}
	trace.mu.Lock()
	already := trace.logged
	finished := trace.finished
	status := trace.statusCode
	errMsg := trace.errMsg
	outcome := trace.outcome
	trace.mu.Unlock()
	if already {
		return
	}
	if !finished {
		outcome = "aborted"
		if status == 0 {
			status = 499
		}
		trace.Finish(outcome, status, errMsg)
	}
	rec := trace.flushRecord(status, errMsg)
	if err := conf.provenance.Write(rec); err != nil {
		log.Printf("provenance: write failed: %v", err)
	}
}
