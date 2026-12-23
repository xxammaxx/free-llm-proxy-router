package proxy

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/approval"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/provenance"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/quota"
)

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func apiMethod(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, m := range methods {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
		"error": map[string]any{"type": "invalid_request_error", "code": "method_not_allowed", "message": "method not allowed"},
	})
	return false
}

func queryInt(r *http.Request, name string, def, max int) int {
	v := strings.TrimSpace(r.URL.Query().Get(name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return def
	}
	if max > 0 && n > max {
		return max
	}
	return n
}

func (s *Server) handleAPIStatus(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "config not loaded"})
		return
	}
	cfg, gate := st.cfg, st.gate
	snap := s.catalog.Load()
	now := time.Now()

	providersTotal, providersEnabled, providersReady, providersMissingKey, providersAllowed := 0, 0, 0, 0, 0
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		providersTotal++
		if p.Enabled {
			providersEnabled++
			if p.MissingKey() {
				providersMissingKey++
			} else {
				providersReady++
			}
		}
		if gate != nil {
			if v := approval.EvaluateProvider(p, gate.ZeroCost, gate.CommercialUse, gate.RequireNoTraining); v.Allowed {
				providersAllowed++
			}
		}
	}

	modelStatus := map[string]int{}
	var totalFree, approvedModels int
	if snap != nil {
		totalFree = len(snap.free)
		for _, e := range snap.free {
			if gate == nil {
				modelStatus[string(approval.StatusPassed)]++
				approvedModels++
				continue
			}
			v := gate.modelVerdict(cfg, e, now)
			if v.Allowed {
				modelStatus[string(approval.StatusPassed)]++
				approvedModels++
			} else {
				status := string(v.Status)
				if status == "" {
					status = string(approval.StatusUntested)
				}
				modelStatus[status]++
			}
		}
	}

	approvalRecords := 0
	if gate != nil && gate.Approval != nil {
		approvalRecords = len(gate.Approval.Snapshot())
	}
	benchCount := 0
	if conf := st; conf != nil {
		dir := conf.benchmarksDir
		if dir == "" {
			dir = config.StateFilePath("benchmarks")
		}
		if entries, err := os.ReadDir(config.ExpandHome(dir)); err == nil {
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
					benchCount++
				}
			}
		}
	}
	openActions := []any{}
	oaPath := st.openActionsPath
	if oaPath == "" {
		oaPath = config.StateFilePath("open-actions.json")
	}
	if v, err := readOpenActions(config.ExpandHome(oaPath)); err == nil {
		openActions = v
	}
	provEnabled := map[string]bool{}
	for i := range cfg.Providers {
		if cfg.Providers[i].Enabled {
			provEnabled[cfg.Providers[i].ID] = true
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   now.UTC().Format(time.RFC3339),
		"policy": map[string]any{
			"zero_cost":              cfg.Proxy.ZeroCost,
			"require_model_approval": cfg.Proxy.RequireModelApproval,
			"commercial_use":         cfg.Proxy.CommercialUse,
			"require_no_training":    cfg.Proxy.RequireNoTraining,
			"provenance_enabled":     st.provenance != nil && st.provenance.Enabled(),
			"approval_store":         approvalPath(st),
			"quota_ledger":           quotaPath(st),
		},
		"providers": map[string]any{
			"total": providersTotal, "enabled": providersEnabled, "ready": providersReady,
			"missing_key": providersMissingKey, "policy_allowed": providersAllowed,
		},
		"models": map[string]any{
			"free_catalog": totalFree, "approved": approvedModels, "by_status": modelStatus,
		},
		"approvals":    map[string]any{"records": approvalRecords},
		"benchmarks":   map[string]any{"results": benchCount},
		"open_actions": openActions,
	})
}

func approvalPath(st *configState) string {
	if st != nil && st.gate != nil && st.gate.Approval != nil {
		return st.gate.Approval.Path()
	}
	return ""
}

func quotaPath(st *configState) string {
	if st != nil && st.gate != nil && st.gate.Quota != nil {
		return st.gate.Quota.Path()
	}
	return ""
}

func (s *Server) handleAPIProviders(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "config not loaded"})
		return
	}
	cfg, gate := st.cfg, st.gate
	now := time.Now()
	type view struct {
		ID                    string                  `json:"id"`
		Name                  string                  `json:"name,omitempty"`
		BaseURL               string                  `json:"base_url"`
		Enabled               bool                    `json:"enabled"`
		TierType              string                  `json:"tier_type,omitempty"`
		BillingMode           string                  `json:"billing_mode,omitempty"`
		ZeroCostVerified      bool                    `json:"zero_cost_verified"`
		RequiresPaymentMethod bool                    `json:"requires_payment_method"`
		AutoTopUp             bool                    `json:"auto_topup"`
		TOSAutomatedUse       string                  `json:"tos_automated_use,omitempty"`
		TOSCommercialUse      string                  `json:"tos_commercial_use,omitempty"`
		TrainsOnInputs        string                  `json:"trains_on_inputs,omitempty"`
		DataRetention         string                  `json:"data_retention,omitempty"`
		ValidationSource      string                  `json:"validation_source,omitempty"`
		ValidationDate        string                  `json:"validation_date,omitempty"`
		FreeLimits            config.FreeLimitsConfig `json:"free_limits"`
		APIKeyEnv             string                  `json:"api_key_env,omitempty"`
		HasKey                bool                    `json:"has_key"`
		KeyCount              int                     `json:"key_count"`
		PolicyAllowed         bool                    `json:"policy_allowed"`
		PolicyStatus          string                  `json:"policy_status,omitempty"`
		PolicyReason          string                  `json:"policy_reason,omitempty"`
		AvailableModels       int                     `json:"catalog_models,omitempty"`
	}
	snap := s.catalog.Load()
	modelCount := map[string]int{}
	if snap != nil {
		for _, e := range snap.free {
			modelCount[e.ProviderID]++
		}
	}
	out := make([]view, 0, len(cfg.Providers))
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		v := approval.EvaluateProvider(p, false, gate != nil && gate.CommercialUse, gate != nil && gate.RequireNoTraining)
		if gate != nil {
			v = approval.EvaluateProvider(p, gate.ZeroCost, gate.CommercialUse, gate.RequireNoTraining)
		}
		// Report missing credentials even when the policy verdict is blocked.
		// Keyless providers need no key; "has_key" is true for them.
		hasKey := len(p.AllKeys()) > 0
		if p.APIKeyEnv == "" && p.APIKey == "" {
			hasKey = true
		}
		out = append(out, view{
			ID: p.ID, Name: p.Name, BaseURL: p.BaseURL, Enabled: p.Enabled, TierType: p.TierType,
			BillingMode: p.BillingMode, ZeroCostVerified: p.ZeroCostVerified,
			RequiresPaymentMethod: p.RequiresPaymentMethod, AutoTopUp: p.AutoTopUp,
			TOSAutomatedUse: p.TOSAutomatedUse, TOSCommercialUse: p.TOSCommercialUse,
			TrainsOnInputs: p.TrainsOnInputs, DataRetention: p.DataRetention,
			ValidationSource: p.ValidationSource, ValidationDate: p.ValidationDate,
			FreeLimits: p.FreeLimits, APIKeyEnv: p.APIKeyEnv, HasKey: hasKey, KeyCount: p.NumKeys(),
			PolicyAllowed: v.Allowed, PolicyStatus: string(v.Status), PolicyReason: v.Reason,
			AvailableModels: modelCount[p.ID],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"providers": out, "time": now.UTC().Format(time.RFC3339)})
}

type apiModel struct {
	ProviderID       string         `json:"provider_id"`
	ModelID          string         `json:"model_id"`
	FullID           string         `json:"full_id"`
	ContextWindow    int            `json:"context_window,omitempty"`
	TierType         string         `json:"tier_type,omitempty"`
	IsFree           bool           `json:"is_free"`
	Approved         bool           `json:"approved"`
	ApprovalStatus   string         `json:"approval_status"`
	ApprovalReason   string         `json:"approval_reason,omitempty"`
	ModelVersion     string         `json:"model_version,omitempty"`
	ModelFingerprint string         `json:"model_fingerprint"`
	ZeroCost         bool           `json:"zero_cost"`
	DynamicRouter    bool           `json:"dynamic_router,omitempty"`
	Tools            *bool          `json:"tools,omitempty"`
	Vision           *bool          `json:"vision,omitempty"`
	BenchmarkRunID   string         `json:"benchmark_run_id,omitempty"`
	ApprovalEvidence string         `json:"approval_evidence,omitempty"`
	ApprovalUpdated  *time.Time     `json:"approval_updated_at,omitempty"`
	Overrides        map[string]any `json:"inference_overrides,omitempty"`
}

func (s *Server) handleAPIModels(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil || s.catalog.Load() == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "not ready"})
		return
	}
	cfg, gate := st.cfg, st.gate
	snap := s.catalog.Load()
	now := time.Now()
	provFilter := strings.TrimSpace(r.URL.Query().Get("provider_id"))
	statusFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
	approvedOnly := r.URL.Query().Get("approved") == "true"
	limit := queryInt(r, "limit", 0, 2000)

	out := make([]apiModel, 0)
	for _, e := range snap.free {
		if provFilter != "" && e.ProviderID != provFilter {
			continue
		}
		m := apiModel{
			ProviderID: e.ProviderID, ModelID: e.ModelID, FullID: e.ProviderID + "/" + e.ModelID,
			ContextWindow: e.ContextWindow, TierType: e.TierType, IsFree: e.IsFree,
			ModelVersion: approval.ModelVersion(e), ModelFingerprint: approval.FingerprintCatalogEntry(e),
			DynamicRouter: approval.IsDynamicRouterModel(e.ModelID),
		}
		if v, ok := e.Metadata["tool_call"].(bool); ok {
			m.Tools = &v
		}
		if v, ok := e.Metadata["vision"].(bool); ok {
			m.Vision = &v
		}
		if gate != nil {
			verdict := gate.modelVerdict(cfg, e, now)
			m.Approved = verdict.Allowed
			if verdict.Allowed {
				m.ApprovalStatus = string(approval.StatusPassed)
			} else if verdict.Status != "" {
				m.ApprovalStatus = string(verdict.Status)
			} else {
				m.ApprovalStatus = string(approval.StatusUntested)
			}
			if !verdict.Allowed {
				m.ApprovalReason = verdict.Reason
			}
			m.ZeroCost = gate.ZeroCost && verdict.Allowed
			if verdict.Record != nil {
				m.BenchmarkRunID = verdict.Record.BenchmarkRunID
				m.ApprovalEvidence = verdict.Record.Evidence
				t := verdict.Record.UpdatedAt
				m.ApprovalUpdated = &t
				m.Overrides = verdict.Record.Overrides
			}
		} else {
			m.Approved = true
			m.ApprovalStatus = string(approval.StatusPassed)
			m.ZeroCost = true
		}
		if statusFilter != "" && m.ApprovalStatus != statusFilter {
			continue
		}
		if approvedOnly && !m.Approved {
			continue
		}
		out = append(out, m)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProviderID != out[j].ProviderID {
			return out[i].ProviderID < out[j].ProviderID
		}
		return out[i].ModelID < out[j].ModelID
	})
	writeJSON(w, http.StatusOK, map[string]any{"models": out, "count": len(out)})
}

func (s *Server) handleAPIApprovals(w http.ResponseWriter, r *http.Request) {
	st := s.conf.Load()
	if st == nil || st.gate == nil || st.gate.Approval == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "approval store not available"})
		return
	}
	store := st.gate.Approval
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"records": store.Snapshot(),
			"count":   len(store.Snapshot()),
		})
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		var rec approval.Record
		if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON: " + err.Error()})
			return
		}
		if err := validateApprovalRecord(rec); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		actor := strings.TrimSpace(r.Header.Get("X-Actor"))
		if actor == "" {
			actor = "api"
		}
		saved, err := store.Put(rec, actor)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"record": saved})
	default:
		apiMethod(w, r, http.MethodGet, http.MethodPost)
	}
}

func validateApprovalRecord(rec approval.Record) error {
	if err := rec.Binding.Validate(); err != nil {
		return err
	}
	if !rec.Status.Valid() {
		return fmt.Errorf("invalid status %q", rec.Status)
	}
	if rec.Status == approval.StatusPassed {
		if rec.BaseURL == "" || rec.ModelFingerprint == "" || rec.InferenceConfig == "" {
			return fmt.Errorf("QUALIFIED requires a complete binding (base_url, model_fingerprint, inference_config)")
		}
		if rec.BenchmarkRunID == "" || rec.Evidence == "" || rec.ReferenceModel == "" {
			return fmt.Errorf("QUALIFIED requires benchmark_run_id, evidence and reference_model")
		}
	}
	return nil
}

func (s *Server) handleAPIApprovalHistory(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil || st.gate == nil || st.gate.Approval == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "approval store not available"})
		return
	}
	limit := queryInt(r, "limit", 100, 2000)
	writeJSON(w, http.StatusOK, map[string]any{"history": st.gate.Approval.History(limit)})
}

func (s *Server) handleAPIQuotas(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil || st.gate == nil || st.gate.Quota == nil {
		writeJSON(w, http.StatusOK, map[string]any{"remaining": []quota.Remaining{}, "ledger": quota.Snapshot{Version: 1}})
		return
	}
	cfg, gate := st.cfg, st.gate
	now := time.Now()
	remaining := make([]quota.Remaining, 0)
	snap := s.catalog.Load()
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		lim := p.FreeLimits
		if lim.RequestsPerDay == 0 && lim.TokensPerDay == 0 && lim.RequestsPerMinute == 0 {
			continue
		}
		scope := lim.QuotaScope
		if scope == "" {
			scope = "provider"
		}
		if strings.EqualFold(scope, "model") && snap != nil {
			for _, e := range snap.free {
				if e.ProviderID == p.ID {
					remaining = append(remaining, gate.Quota.Remaining(p.ID, e.ModelID, lim, now))
				}
			}
		} else {
			remaining = append(remaining, gate.Quota.Remaining(p.ID, "", lim, now))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"remaining": remaining,
		"ledger":    gate.Quota.Snapshot(),
		"time":      now.UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleAPIBenchmarks(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	dir := config.StateFilePath("benchmarks")
	if st != nil && st.benchmarksDir != "" {
		dir = st.benchmarksDir
	}
	dir = config.ExpandHome(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"benchmarks": []any{}, "dir": dir})
		return
	}
	type item struct {
		File       string    `json:"file"`
		ModifiedAt time.Time `json:"modified_at"`
		Size       int64     `json:"size"`
		Result     any       `json:"result,omitempty"`
		ParseError string    `json:"parse_error,omitempty"`
	}
	var items []item
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		it := item{File: e.Name(), ModifiedAt: info.ModTime().UTC(), Size: info.Size()}
		if data, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
			var parsed any
			if json.Unmarshal(data, &parsed) == nil {
				it.Result = parsed
			} else {
				it.ParseError = "invalid JSON"
			}
		}
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ModifiedAt.After(items[j].ModifiedAt) })
	if len(items) > 100 {
		items = items[:100]
	}
	writeJSON(w, http.StatusOK, map[string]any{"benchmarks": items, "dir": dir})
}

func (s *Server) handleAPIProvenance(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil || st.provenance == nil || !st.provenance.Enabled() {
		writeJSON(w, http.StatusOK, map[string]any{"records": []provenance.Record{}, "enabled": false})
		return
	}
	limit := queryInt(r, "limit", 100, 1000)
	agent := r.URL.Query().Get("agent_id")
	provider := r.URL.Query().Get("provider")
	model := r.URL.Query().Get("model")
	recs, err := provenance.ReadRecent(st.provenance.Path(), limit, func(rec provenance.Record) bool {
		if agent != "" && rec.AgentID != agent {
			return false
		}
		if provider != "" && rec.Provider != provider {
			return false
		}
		if model != "" && rec.ModelID != model && rec.UsedModel != model && rec.RequestedModel != model {
			return false
		}
		return true
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	// Newest first for clients and the UI.
	for i, j := 0, len(recs)-1; i < j; i, j = i+1, j-1 {
		recs[i], recs[j] = recs[j], recs[i]
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": recs, "enabled": true, "count": len(recs)})
}

func (s *Server) handleAPIProvenanceActions(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodPost) {
		return
	}
	st := s.conf.Load()
	if st == nil || st.provenance == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "provenance not available"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var rec provenance.Record
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON: " + err.Error()})
		return
	}
	ctx := provenance.ContextFromRequest(r)
	if rec.AgentID == "" {
		rec.AgentID = ctx.AgentID
	}
	if rec.SessionID == "" {
		rec.SessionID = ctx.SessionID
	}
	if rec.TaskID == "" {
		rec.TaskID = ctx.TaskID
	}
	if rec.ParentTaskID == "" {
		rec.ParentTaskID = ctx.ParentTaskID
	}
	if rec.Repository == "" {
		rec.Repository = ctx.Repository
	}
	if rec.Worktree == "" {
		rec.Worktree = ctx.Worktree
	}
	if rec.Commit == "" {
		rec.Commit = ctx.Commit
	}
	if rec.Type == "" {
		rec.Type = "action"
	}
	if rec.AgentID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "agent_id is required (header X-Agent-Id or body field)"})
		return
	}
	if rec.Type == "code_change" {
		if rec.Provider == "" || rec.ModelID == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "code_change requires provider and model_id"})
			return
		}
		if rec.Repository == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "code_change requires repository"})
			return
		}
		if rec.Commit == "" && len(rec.Files) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "code_change requires commit or files"})
			return
		}
	}
	rec.ID = newTraceID()
	rec.Time = time.Now().UTC()
	approvalStatus := ""
	if st.gate != nil && st.gate.Approval != nil && rec.Provider != "" && rec.ModelID != "" {
		if r0, ok := st.gate.Approval.Get(rec.Provider, rec.ModelID); ok {
			approvalStatus = string(r0.Status)
			if rec.ApprovalStatus == "" {
				rec.ApprovalStatus = approvalStatus
			}
			if rec.BenchmarkRunID == "" {
				rec.BenchmarkRunID = r0.BenchmarkRunID
			}
		}
	}
	if err := st.provenance.Write(rec); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	resp := map[string]any{"id": rec.ID, "recorded": true, "approval_status": rec.ApprovalStatus}
	if rec.Type == "code_change" && rec.ApprovalStatus != "" && rec.ApprovalStatus != string(approval.StatusPassed) {
		resp["warning"] = "model approval status is not PASSED"
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleAPIErrors(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil || st.errorLog == nil || st.errorLog.path == "" {
		writeJSON(w, http.StatusOK, map[string]any{"errors": []any{}, "enabled": false})
		return
	}
	limit := queryInt(r, "limit", 100, 500)
	lines, err := readJSONLinesTail(st.errorLog.path, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"errors": lines, "enabled": true, "count": len(lines)})
}

func readJSONLinesTail(path string, limit int) ([]map[string]any, error) {
	f, err := os.Open(config.ExpandHome(path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []map[string]any{}, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []map[string]any
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) != nil {
			continue
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	// newest first
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (s *Server) handleAPIAgents(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	if st == nil || st.provenance == nil || !st.provenance.Enabled() {
		writeJSON(w, http.StatusOK, map[string]any{"agents": []any{}, "enabled": false})
		return
	}
	recs, err := provenance.ReadRecent(st.provenance.Path(), 1000, nil)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	type agentAgg struct {
		AgentID      string          `json:"agent_id"`
		FirstSeen    time.Time       `json:"first_seen"`
		LastSeen     time.Time       `json:"last_seen"`
		Active       bool            `json:"active"`
		Requests     int             `json:"requests"`
		Sessions     map[string]bool `json:"-"`
		Tasks        map[string]bool `json:"-"`
		Repositories map[string]bool `json:"-"`
		Models       map[string]bool `json:"-"`
		SessionsList []string        `json:"sessions"`
		TasksList    []string        `json:"tasks"`
		ReposList    []string        `json:"repositories"`
		ModelsList   []string        `json:"models"`
	}
	aggs := map[string]*agentAgg{}
	for _, rec := range recs {
		id := rec.AgentID
		if id == "" {
			id = "(unattributed)"
		}
		a, ok := aggs[id]
		if !ok {
			a = &agentAgg{AgentID: id, Sessions: map[string]bool{}, Tasks: map[string]bool{}, Repositories: map[string]bool{}, Models: map[string]bool{}}
			aggs[id] = a
		}
		if a.FirstSeen.IsZero() || rec.Time.Before(a.FirstSeen) {
			a.FirstSeen = rec.Time
		}
		if rec.Time.After(a.LastSeen) {
			a.LastSeen = rec.Time
		}
		a.Requests++
		if rec.SessionID != "" {
			a.Sessions[rec.SessionID] = true
		}
		if rec.TaskID != "" {
			a.Tasks[rec.TaskID] = true
		}
		if rec.Repository != "" {
			a.Repositories[rec.Repository] = true
		}
		if rec.ModelID != "" {
			a.Models[rec.Provider+"/"+rec.ModelID] = true
		}
	}
	now := time.Now()
	out := make([]*agentAgg, 0, len(aggs))
	for _, a := range aggs {
		a.Active = now.Sub(a.LastSeen) < 15*time.Minute
		a.SessionsList = sortedKeys(a.Sessions)
		a.TasksList = sortedKeys(a.Tasks)
		a.ReposList = sortedKeys(a.Repositories)
		a.ModelsList = sortedKeys(a.Models)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	writeJSON(w, http.StatusOK, map[string]any{"agents": out, "count": len(out), "enabled": true})
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" && k != "/" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func readOpenActions(path string) ([]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []any{}, nil
		}
		return nil, err
	}
	var arr []any
	if json.Unmarshal(data, &arr) == nil {
		return arr, nil
	}
	var obj struct {
		Actions []any `json:"actions"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	if obj.Actions == nil {
		return []any{}, nil
	}
	return obj.Actions, nil
}

func (s *Server) handleAPIOpenActions(w http.ResponseWriter, r *http.Request) {
	if !apiMethod(w, r, http.MethodGet) {
		return
	}
	st := s.conf.Load()
	path := config.StateFilePath("open-actions.json")
	if st != nil && st.openActionsPath != "" {
		path = st.openActionsPath
	}
	actions, err := readOpenActions(config.ExpandHome(path))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"actions": []any{}, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": actions, "count": len(actions)})
}
