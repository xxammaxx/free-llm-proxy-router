package proxy

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/approval"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/provenance"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/ratelimit"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/reliability"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/strategy"
)

type gateFixture struct {
	srv      *Server
	cfg      *config.Config
	provider config.ProviderConfig
	entry    catalog.CatalogEntry
	upstream *httptest.Server
	path     string
	lastBody atomic.Value
	calls    atomic.Int64
	dir      string
}

func newGateFixture(t *testing.T, approve bool, tweak func(*config.ProviderConfig, *catalog.CatalogEntry)) *gateFixture {
	t.Helper()
	f := &gateFixture{dir: t.TempDir()}
	f.path = filepath.Join(f.dir, "approvals.json")
	f.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		var payload struct{ Model string }
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			f.lastBody.Store(string(b))
			_ = json.Unmarshal(b, &payload)
		}
		if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"model\":"+strconv.Quote(payload.Model)+",\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
			io.WriteString(w, "data: {\"model\":"+strconv.Quote(payload.Model)+",\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2,\"total_tokens\":7}}\n\n")
			io.WriteString(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"model":`+strconv.Quote(payload.Model)+`,"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`)
	}))
	t.Cleanup(f.upstream.Close)

	f.provider = config.ProviderConfig{
		ID: "mock", BaseURL: f.upstream.URL, Enabled: true, TierType: "free",
		BillingMode: "free_api", ZeroCostVerified: true,
		TOSAutomatedUse: "allowed", TOSCommercialUse: "allowed", TrainsOnInputs: "no",
	}
	f.entry = catalog.CatalogEntry{
		ProviderID: "mock", ModelID: "mock-model", IsFree: true, TierType: "free",
		ContextWindow: 8192, Metadata: map[string]any{"tool_call": true},
	}
	if tweak != nil {
		tweak(&f.provider, &f.entry)
	}
	f.cfg = &config.Config{
		Providers: []config.ProviderConfig{f.provider},
		Fallback:  config.FallbackConfig{MaxAttempts: 3},
	}
	f.cfg.Proxy = config.ProxyConfig{
		Strategy: "adaptive", CacheTTL: 0,
		ZeroCost: true, RequireModelApproval: true,
		CommercialUse: true, RequireNoTraining: true,
		ApprovalPath:    f.path,
		QuotaPath:       filepath.Join(f.dir, "quota.json"),
		ProvenancePath:  filepath.Join(f.dir, "provenance.jsonl"),
		BenchmarksDir:   filepath.Join(f.dir, "benchmarks"),
		OpenActionsPath: filepath.Join(f.dir, "open-actions.json"),
	}
	if approve {
		store, err := approval.Open(f.path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Put(approval.Record{
			Binding: approval.BindingFor(f.provider, f.entry), Status: approval.StatusPassed,
			Reason: "test benchmark passed", Evidence: "bench:test", BenchmarkRunID: "test-run-1",
			ReferenceModel: "gpt-5.6-luna",
		}, "test"); err != nil {
			t.Fatal(err)
		}
	}
	f.start()
	return f
}

func (f *gateFixture) start() {
	f.startWithCatalog(&catalog.Catalog{Entries: []catalog.CatalogEntry{f.entry}})
}

func (f *gateFixture) startWithCatalog(cat *catalog.Catalog) {
	cfg := *f.cfg
	rl, rel := ratelimit.NewGlobalTracker(), reliability.New()
	reg := strategy.NewRegistry(rel, rl, "", "", 3, 5, strategy.LongContextOptions{})
	s, err := NewServer(&cfg, cat, reg, rl, nil, rel)
	if err != nil {
		panic(err)
	}
	f.srv = s
}

func (f *gateFixture) post(t *testing.T, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.srv.handleChatCompletions(rec, req)
	return rec
}

func TestGateBlocksUnapprovedModelAndLogsProvenance(t *testing.T) {
	f := newGateFixture(t, false, nil)
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"capital of France?"}]}`, map[string]string{
		"X-Agent-Id": "agent-test", "X-Session-Id": "sess-1", "X-Task-Id": "task-9", "X-Repository": "org/repo",
	})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "no_approved_models") {
		t.Fatalf("expected no_approved_models code: %s", rec.Body.String())
	}
	if f.calls.Load() != 0 {
		t.Fatalf("upstream must not be called for blocked model, calls=%d", f.calls.Load())
	}
	if rec.Header().Get("X-Proxy-Blocked") != "true" {
		t.Fatalf("missing X-Proxy-Blocked header")
	}
	recs, err := provenance.ReadRecent(filepath.Join(f.dir, "provenance.jsonl"), 10, nil)
	if err != nil || len(recs) != 1 {
		t.Fatalf("provenance records = %d, err=%v", len(recs), err)
	}
	p := recs[0]
	if p.AgentID != "agent-test" || p.SessionID != "sess-1" || p.TaskID != "task-9" || p.Repository != "org/repo" {
		t.Fatalf("provenance identity missing: %+v", p)
	}
	if p.Outcome != "no_approved_models" || p.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("provenance outcome wrong: %+v", p)
	}
	if strings.Contains(strings.ToLower(p.Error), "capital") {
		t.Fatal("prompt content leaked into provenance")
	}

	// A direct request for the unapproved model is rejected explicitly with 403.
	rec = f.post(t, `{"model":"mock-model","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("direct blocked model status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "model_not_approved") {
		t.Fatalf("expected model_not_approved: %s", rec.Body.String())
	}
}

func TestGateApprovedModelServesWithHeadersAndTrace(t *testing.T) {
	f := newGateFixture(t, true, nil)
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"a secret prompt sentence"}]}`, map[string]string{
		"X-Agent-Id": "agent-2", "X-Session-Id": "sess-2", "X-Task-Id": "task-2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Used-Model") != "mock-model" || rec.Header().Get("X-Used-Provider") != "mock" ||
		rec.Header().Get("X-Approval-Status") != "QUALIFIED" || rec.Header().Get("X-Request-Id") == "" {
		t.Fatalf("verifiability headers missing: %v", rec.Header())
	}
	recs, _ := provenance.ReadRecent(filepath.Join(f.dir, "provenance.jsonl"), 5, nil)
	if len(recs) != 1 || recs[0].Outcome != "success" || recs[0].ApprovalStatus != "QUALIFIED" ||
		recs[0].BenchmarkRunID != "test-run-1" || recs[0].UsedModel != "mock-model" {
		t.Fatalf("provenance trace wrong: %+v", recs)
	}
	data, _ := os.ReadFile(filepath.Join(f.dir, "provenance.jsonl"))
	if strings.Contains(string(data), "secret prompt sentence") {
		t.Fatal("prompt content leaked into provenance file")
	}

	// Streaming response also carries the verifiability headers.
	rec = f.post(t, `{"model":"auto","stream":true,"messages":[{"role":"user","content":"hi"}]}`, map[string]string{
		"X-Agent-Id": "agent-2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("stream status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Used-Model") != "mock-model" || rec.Header().Get("X-Approval-Status") != "QUALIFIED" {
		t.Fatalf("stream headers missing: %v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), "data:") {
		t.Fatalf("expected SSE body: %s", rec.Body.String())
	}
}

func TestGateRevalidatesOnCatalogChange(t *testing.T) {
	f := newGateFixture(t, true, nil)
	changed := f.entry
	changed.ContextWindow = 4096 // provider silently changed the model metadata
	f.startWithCatalog(&catalog.Catalog{Entries: []catalog.CatalogEntry{changed}})
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Blocked-Status") != "REVALIDATION_REQUIRED" {
		t.Fatalf("X-Blocked-Status = %q, want REVALIDATION_REQUIRED", rec.Header().Get("X-Blocked-Status"))
	}
	if f.calls.Load() != 0 {
		t.Fatal("upstream called despite revalidation requirement")
	}
}

func TestGateBlocksDynamicRouterModel(t *testing.T) {
	f := newGateFixture(t, false, func(p *config.ProviderConfig, e *catalog.CatalogEntry) {
		e.ModelID = "kilo-auto/free"
	})
	// Even a (misplaced) PASSED record must not open a dynamic router model.
	store, _ := approval.Open(f.path)
	_, _ = store.Put(approval.Record{
		Binding: approval.BindingFor(f.provider, f.entry), Status: approval.StatusPassed,
		Evidence: "x", BenchmarkRunID: "x", ReferenceModel: "x",
	}, "test")
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "dynamic router") {
		t.Fatalf("expected dynamic router rejection: %s", rec.Body.String())
	}
	if f.calls.Load() != 0 {
		t.Fatal("upstream called for dynamic router model")
	}
}

func TestGateProviderPolicy(t *testing.T) {
	cases := []struct {
		name   string
		tweak  func(*config.ProviderConfig, *catalog.CatalogEntry)
		status string
	}{
		{"cost risk credit", func(p *config.ProviderConfig, _ *catalog.CatalogEntry) { p.BillingMode = "credit" }, "COST_RISK"},
		{"tos restricted", func(p *config.ProviderConfig, _ *catalog.CatalogEntry) { p.TOSAutomatedUse = "unknown" }, "TOS_RESTRICTED"},
		{"training unknown", func(p *config.ProviderConfig, _ *catalog.CatalogEntry) { p.TrainsOnInputs = "unknown" }, "TOS_RESTRICTED"},
		{"missing key", func(p *config.ProviderConfig, _ *catalog.CatalogEntry) { p.APIKeyEnv = "MISSING_TEST_KEY_XYZ" }, "PROVIDER_UNAVAILABLE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newGateFixture(t, true, tc.tweak)
			rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("X-Blocked-Status"); got != tc.status {
				t.Fatalf("X-Blocked-Status = %q, want %q", got, tc.status)
			}
			if f.calls.Load() != 0 {
				t.Fatal("upstream called despite provider policy block")
			}
		})
	}
}

func TestQuotaExhaustionBlocksAndMarksApproval(t *testing.T) {
	f := newGateFixture(t, true, func(p *config.ProviderConfig, _ *catalog.CatalogEntry) {
		p.FreeLimits = config.FreeLimitsConfig{RequestsPerDay: 1, QuotaScope: "provider"}
	})
	body := `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`
	if rec := f.post(t, body, nil); rec.Code != http.StatusOK {
		t.Fatalf("first request status = %d body=%s", rec.Code, rec.Body.String())
	}
	rec := f.post(t, body, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("second request status = %d, want 503 (quota pause); body=%s", rec.Code, rec.Body.String())
	}
	if f.calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1", f.calls.Load())
	}
	store, _ := approval.Open(f.path)
	recApproval, ok := store.Get("mock", "mock-model")
	if !ok || recApproval.Status != approval.StatusQuotaExhausted || recApproval.QuotaResetAt == nil {
		t.Fatalf("approval status after quota exhaustion = %+v", recApproval)
	}
	if recApproval.ResumeStatus != approval.StatusPassed {
		t.Fatalf("resume status = %q", recApproval.ResumeStatus)
	}
}

func TestApprovalOverridesAppliedToUpstreamBody(t *testing.T) {
	f := newGateFixture(t, false, nil)
	store, _ := approval.Open(f.path)
	_, err := store.Put(approval.Record{
		Binding: approval.BindingFor(f.provider, f.entry), Status: approval.StatusPassed,
		Evidence: "x", BenchmarkRunID: "x", ReferenceModel: "x",
		Overrides: map[string]any{"reasoning_effort": "high"},
	}, "test")
	if err != nil {
		t.Fatal(err)
	}
	f.start()
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(f.lastBody.Load().(string)), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["reasoning_effort"] != "high" {
		t.Fatalf("approved override not applied: %v", sent["reasoning_effort"])
	}
}

func TestStrictModeDisablesOpenRouterHiddenRouting(t *testing.T) {
	f := newGateFixture(t, true, func(p *config.ProviderConfig, e *catalog.CatalogEntry) {
		p.ID = "openrouter"
		e.ProviderID = "openrouter"
		e.ModelID = "or-model:free"
		e.Metadata["pricing"] = map[string]any{"prompt": "0", "completion": "0"}
		e.LastVerifiedAt = time.Now().Add(-time.Minute)
	})
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(f.lastBody.Load().(string)), &sent); err != nil {
		t.Fatal(err)
	}
	if _, hasModels := sent["models"]; hasModels {
		t.Fatalf("strict mode must not use OpenRouter's hidden models[] fallback: %v", sent)
	}
	if sent["model"] != "or-model:free" {
		t.Fatalf("upstream model = %v, want or-model:free", sent["model"])
	}
}

func TestAdminAPIAndUI(t *testing.T) {
	f := newGateFixture(t, true, nil)
	f.cfg.Providers[0].APIKey = "sk-supersecret-api-key-value"
	f.start()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/status", f.srv.handleAPIStatus)
	mux.HandleFunc("/api/v1/providers", f.srv.handleAPIProviders)
	mux.HandleFunc("/api/v1/models", f.srv.handleAPIModels)
	mux.HandleFunc("/api/v1/approvals", f.srv.handleAPIApprovals)
	mux.HandleFunc("/api/v1/approvals/history", f.srv.handleAPIApprovalHistory)
	mux.HandleFunc("/api/v1/quotas", f.srv.handleAPIQuotas)
	mux.HandleFunc("/api/v1/benchmarks", f.srv.handleAPIBenchmarks)
	mux.HandleFunc("/api/v1/provenance", f.srv.handleAPIProvenance)
	mux.HandleFunc("/api/v1/provenance/actions", f.srv.handleAPIProvenanceActions)
	mux.HandleFunc("/api/v1/errors", f.srv.handleAPIErrors)
	mux.HandleFunc("/api/v1/agents", f.srv.handleAPIAgents)
	mux.HandleFunc("/api/v1/open-actions", f.srv.handleAPIOpenActions)
	mux.HandleFunc("/ui", f.srv.handleUI)
	api := httptest.NewServer(mux)
	defer api.Close()

	get := func(path string) (int, string) {
		resp, err := http.Get(api.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	post := func(path, body string) (int, string) {
		resp, err := http.Post(api.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	if code, body := get("/api/v1/status"); code != 200 || !strings.Contains(body, `"zero_cost":true`) || !strings.Contains(body, `"approved":1`) {
		t.Fatalf("status endpoint: %d %s", code, body)
	}
	if code, body := get("/api/v1/providers"); code != 200 || strings.Contains(body, "sk-supersecret-api-key-value") {
		t.Fatalf("providers endpoint leaked secret or failed: %d %s", code, body)
	}
	if code, body := get("/api/v1/models"); code != 200 || !strings.Contains(body, "approval_status") || !strings.Contains(body, "QUALIFIED") {
		t.Fatalf("models endpoint: %d %s", code, body)
	}
	if code, body := get("/ui"); code != 200 || !strings.Contains(body, "Free LLM Router") {
		t.Fatalf("ui endpoint: %d", code)
	}
	// PASSED without evidence must be rejected.
	bad := `{"provider_id":"mock","model_id":"other","status":"QUALIFIED"}`
	if code, body := post("/api/v1/approvals", bad); code != http.StatusBadRequest {
		t.Fatalf("incomplete PASSED approval accepted: %d %s", code, body)
	}
	valid := `{"provider_id":"mock","model_id":"mock-model","base_url":"` + f.upstream.URL + `","model_fingerprint":"` + approval.FingerprintCatalogEntry(f.entry) + `","inference_config":"` + approval.InferenceConfigFingerprint(f.provider) + `","status":"QUALIFIED","reason":"rechecked","evidence":"bench:api","benchmark_run_id":"run-api","reference_model":"gpt-5.6-luna"}`
	if code, body := post("/api/v1/approvals", valid); code != http.StatusCreated {
		t.Fatalf("valid approval rejected: %d %s", code, body)
	}
	// Action provenance requires identity and model binding.
	if code, _ := post("/api/v1/provenance/actions", `{"type":"code_change","agent_id":"a"}`); code != http.StatusBadRequest {
		t.Fatalf("incomplete code_change accepted: %d", code)
	}
	action := `{"type":"code_change","agent_id":"agent-7","provider":"mock","model_id":"mock-model","repository":"org/repo","commit":"abc123","files":["pkg/x.go"],"test_results":["go test: pass"]}`
	if code, body := post("/api/v1/provenance/actions", action); code != http.StatusCreated || !strings.Contains(body, `"approval_status":"QUALIFIED"`) {
		t.Fatalf("valid action rejected: %d %s", code, body)
	}
	if code, body := get("/api/v1/provenance?limit=10"); code != 200 || !strings.Contains(body, "agent-7") {
		t.Fatalf("provenance endpoint: %d %s", code, body)
	}
	if code, body := get("/api/v1/agents"); code != 200 || !strings.Contains(body, "agent-7") {
		t.Fatalf("agents endpoint: %d %s", code, body)
	}
	if code, body := get("/api/v1/quotas"); code != 200 || !strings.Contains(body, `"remaining"`) {
		t.Fatalf("quotas endpoint: %d %s", code, body)
	}
	if code, body := get("/api/v1/approvals"); code != 200 || !strings.Contains(body, "rechecked") {
		t.Fatalf("approvals endpoint: %d %s", code, body)
	}
	// Open actions file.
	oa := `{"actions":[{"id":"unlock-keys","title":"Unlock DocVault","status":"open","required_for":"provider keys"}]}`
	if err := os.WriteFile(filepath.Join(f.dir, "open-actions.json"), []byte(oa), 0o600); err != nil {
		t.Fatal(err)
	}
	f.cfg.Proxy.OpenActionsPath = filepath.Join(f.dir, "open-actions.json")
	f.start()
	if code, body := get("/api/v1/open-actions"); code != 200 || !strings.Contains(body, "unlock-keys") {
		t.Fatalf("open-actions endpoint: %d %s", code, body)
	}
	_ = bytes.MinRead
	_ = time.Second
}

func TestStrictGatewayCatalogRequiresCurrentZeroPrices(t *testing.T) {
	f := newGateFixture(t, true, func(p *config.ProviderConfig, e *catalog.CatalogEntry) {
		p.ID = "kilo-gateway"
		e.ProviderID = p.ID
		e.ModelID = "vendor/model:free"
		e.Metadata["pricing"] = map[string]any{"prompt": "0", "completion": "0"}
		e.LastVerifiedAt = time.Now().Add(-25 * time.Hour)
	})
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("X-Blocked-Status") != string(approval.StatusRevalidationRequired) {
		t.Fatalf("expired gateway verification did not block: %d %s", rec.Code, rec.Body.String())
	}

	f.entry.LastVerifiedAt = time.Now().Add(-time.Minute)
	f.entry.Metadata["pricing"].(map[string]any)["completion"] = "0.01"
	f.start()
	rec = f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("X-Blocked-Status") != string(approval.StatusCostRisk) || f.calls.Load() != 0 {
		t.Fatalf("changed gateway pricing did not block: %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnreadableApprovalsPreventPreviouslyQualifiedRouting(t *testing.T) {
	f := newGateFixture(t, true, nil)
	if err := os.WriteFile(f.path, []byte("incomplete"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := f.post(t, `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "approval_store_unavailable") || f.calls.Load() != 0 {
		t.Fatalf("unreadable approval store did not block: %d %s", rec.Code, rec.Body.String())
	}
}

func TestApprovalDisabledDoesNotClaimQualification(t *testing.T) {
	f := newGateFixture(t, false, nil)
	f.cfg.Proxy.RequireModelApproval = false
	f.start()
	rec := f.post(t, `{"model":"mock-model","messages":[{"role":"user","content":"hi"}]}`, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Approval-Status") != string(approval.StatusUntested) {
		t.Fatalf("diagnostic routing must not claim qualification: %d %s", rec.Code, rec.Body.String())
	}
}

func TestExplicitStrictRouteDoesNotFallBackAfterFailure(t *testing.T) {
	f := newGateFixture(t, true, func(p *config.ProviderConfig, _ *catalog.CatalogEntry) {
		p.FreeLimits.RequestsPerDay = 1
	})
	request := `{"model":"mock-model","messages":[{"role":"user","content":"hi"}]}`
	if rec := f.post(t, request, nil); rec.Code != http.StatusOK {
		t.Fatalf("first request failed: %d %s", rec.Code, rec.Body.String())
	}
	rec := f.post(t, request, nil)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "requested_model_unavailable") || f.calls.Load() != 1 {
		t.Fatalf("strict explicit route was not paused: %d %s", rec.Code, rec.Body.String())
	}
}
