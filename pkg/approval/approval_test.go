package approval

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
)

func sampleProvider() config.ProviderConfig {
	return config.ProviderConfig{
		ID: "groq", BaseURL: "https://api.groq.com/openai/v1", Enabled: true,
		BillingMode: "free_api", ZeroCostVerified: true,
		TOSAutomatedUse: "allowed", TOSCommercialUse: "allowed", TrainsOnInputs: "no",
		TierType: "free",
	}
}

func sampleEntry() catalog.CatalogEntry {
	return catalog.CatalogEntry{
		ProviderID: "groq", ModelID: "llama-3.3-70b-versatile", IsFree: true,
		TierType: "free", ContextWindow: 131072,
		Metadata: map[string]any{"tool_call": true, "vision": false},
	}
}

func TestStatusValidity(t *testing.T) {
	for _, s := range AllStatuses {
		if !s.Valid() {
			t.Fatalf("%s should be valid", s)
		}
		if s.AllowsUse() != (s == StatusPassed) {
			t.Fatalf("%s: AllowsUse must only be true for PASSED", s)
		}
	}
	if Status("BOGUS").Valid() {
		t.Fatal("bogus status must be invalid")
	}
}

func TestBindingCompatibility(t *testing.T) {
	p := sampleProvider()
	e := sampleEntry()
	b := BindingFor(p, e)
	if ok, why := Compatible(b, b); !ok {
		t.Fatalf("same binding must be compatible: %s", why)
	}
	changed := b
	changed.BaseURL = "https://other.example/v1"
	if ok, _ := Compatible(b, changed); ok {
		t.Fatal("base URL change must invalidate")
	}
	changed = b
	changed.ModelFingerprint = "sha256:changed"
	if ok, _ := Compatible(b, changed); ok {
		t.Fatal("fingerprint change must invalidate")
	}
	changed = b
	changed.ModelVersion = "v2"
	if ok, _ := Compatible(b, changed); ok {
		t.Fatal("version change must invalidate")
	}
	changed = b
	changed.InferenceConfig = "sha256:other"
	if ok, _ := Compatible(b, changed); ok {
		t.Fatal("inference config change must invalidate")
	}
}

func TestFingerprintChangesWithCatalog(t *testing.T) {
	e1 := sampleEntry()
	e2 := sampleEntry()
	e2.ContextWindow = 65536
	if FingerprintCatalogEntry(e1) == FingerprintCatalogEntry(e2) {
		t.Fatal("context window change must change fingerprint")
	}
	e3 := sampleEntry()
	e3.Metadata["tool_call"] = false
	if FingerprintCatalogEntry(e1) == FingerprintCatalogEntry(e3) {
		t.Fatal("metadata change must change fingerprint")
	}
	// Volatile discovery timestamps must not change the fingerprint.
	e4 := sampleEntry()
	e4.DiscoveredAt = time.Now()
	e4.Metadata["last_updated"] = time.Now().String()
	if FingerprintCatalogEntry(e1) != FingerprintCatalogEntry(e4) {
		t.Fatal("volatile fields must not change fingerprint")
	}
}

func TestDynamicRouterModels(t *testing.T) {
	for _, m := range []string{"auto", "free", "openrouter/free", "openrouter/auto", "kilo-auto/free", "vendor/auto"} {
		if !IsDynamicRouterModel(m) {
			t.Errorf("%q must be treated as dynamic router", m)
		}
	}
	for _, m := range []string{"llama-3.3-70b-versatile", "meta-llama/llama-3.3-70b-instruct:free", "z-ai/glm-5.3:free", "qwen3.6-35b-a3b"} {
		if IsDynamicRouterModel(m) {
			t.Errorf("%q must not be treated as dynamic router", m)
		}
	}
}

func TestEvaluateProviderZeroCost(t *testing.T) {
	p := sampleProvider()
	if v := EvaluateProvider(&p, true, true, true); !v.Allowed {
		t.Fatalf("valid provider blocked: %s (%s)", v.Status, v.Reason)
	}
	cases := []struct {
		name   string
		mutate func(*config.ProviderConfig)
		status Status
	}{
		{"credit billing", func(p *config.ProviderConfig) { p.BillingMode = "credit" }, StatusCostRisk},
		{"unknown billing", func(p *config.ProviderConfig) { p.BillingMode = "" }, StatusCostRisk},
		{"credit tier", func(p *config.ProviderConfig) { p.TierType = "credit" }, StatusCostRisk},
		{"unverified", func(p *config.ProviderConfig) { p.ZeroCostVerified = false }, StatusCostRisk},
		{"payment method", func(p *config.ProviderConfig) { p.RequiresPaymentMethod = true }, StatusCostRisk},
		{"auto topup", func(p *config.ProviderConfig) { p.AutoTopUp = true }, StatusCostRisk},
		{"tos automated unknown", func(p *config.ProviderConfig) { p.TOSAutomatedUse = "unknown" }, StatusTOSRestricted},
		{"tos commercial unknown", func(p *config.ProviderConfig) { p.TOSCommercialUse = "unknown" }, StatusTOSRestricted},
		{"training yes", func(p *config.ProviderConfig) { p.TrainsOnInputs = "yes" }, StatusTOSRestricted},
		{"training unknown", func(p *config.ProviderConfig) { p.TrainsOnInputs = "unknown" }, StatusTOSRestricted},
		{"missing key", func(p *config.ProviderConfig) { p.APIKeyEnv = "GROQ_API_KEY"; p.APIKey = "" }, StatusProviderUnavailable},
		{"disabled", func(p *config.ProviderConfig) { p.Enabled = false }, StatusProviderUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cp := sampleProvider()
			tc.mutate(&cp)
			if cp.APIKeyEnv == "GROQ_API_KEY" {
				t.Setenv("GROQ_API_KEY", "")
			}
			v := EvaluateProvider(&cp, true, true, true)
			if v.Allowed {
				t.Fatal("expected block")
			}
			if v.Status != tc.status {
				t.Fatalf("got status %s, want %s (%s)", v.Status, tc.status, v.Reason)
			}
		})
	}
	// Commercial use disabled allows commercial-restricted provider.
	cp := sampleProvider()
	cp.TOSCommercialUse = "restricted"
	if v := EvaluateProvider(&cp, true, false, true); !v.Allowed {
		t.Fatalf("non-commercial use should pass: %s", v.Reason)
	}
	// zero_cost=false skips billing and terms checks.
	cp = sampleProvider()
	cp.BillingMode = "paid"
	cp.ZeroCostVerified = false
	if v := EvaluateProvider(&cp, false, true, true); !v.Allowed {
		t.Fatalf("zero-cost disabled should allow: %s", v.Reason)
	}
}

func TestStoreLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "approvals.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p := sampleProvider()
	e := sampleEntry()
	b := BindingFor(p, e)

	if eff := st.Resolve(b); eff.Status != StatusUntested || eff.AllowsUse() {
		t.Fatalf("missing record must be UNTESTED, got %s", eff.Status)
	}
	rec := Record{Binding: b, Status: StatusPassed, Reason: "benchmark passed", Evidence: "bench:test", ReferenceModel: "gpt-5.6-luna (published parity)"}
	if _, err := st.Put(rec, "tester"); err != nil {
		t.Fatal(err)
	}
	if eff := st.Resolve(b); eff.Status != StatusPassed || !eff.AllowsUse() {
		t.Fatalf("expected PASSED, got %s (%s)", eff.Status, eff.Reason)
	}
	// Persisted and readable from a second store instance.
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if eff := st2.Resolve(b); eff.Status != StatusPassed {
		t.Fatalf("reloaded store lost approval: %s", eff.Status)
	}
	// Binding change is rejected as REVALIDATION_REQUIRED.
	b2 := b
	b2.ModelFingerprint = "sha256:swapped-model"
	if eff := st2.Resolve(b2); eff.Status != StatusRevalidationRequired || eff.AllowsUse() {
		t.Fatalf("changed binding must be REVALIDATION_REQUIRED, got %s", eff.Status)
	}
	// Quota exhaustion resumes as PASSED after reset.
	resetAt := time.Now().Add(time.Hour)
	if err := st2.MarkQuotaExhausted("groq", "llama-3.3-70b-versatile", resetAt, "daily quota spent"); err != nil {
		t.Fatal(err)
	}
	if eff := st2.Resolve(b); eff.Status != StatusQuotaExhausted || eff.AllowsUse() {
		t.Fatalf("expected QUOTA_EXHAUSTED, got %s", eff.Status)
	}
	if eff := st2.ResolveAt(b, resetAt.Add(time.Minute)); eff.Status != StatusPassed || !eff.AllowsUse() {
		t.Fatalf("expected PASSED after reset, got %s", eff.Status)
	}
	// External edit is picked up by ReloadIfChanged.
	rec2 := rec
	rec2.Status = StatusFailed
	rec2.Reason = "regression"
	if _, err := st.Put(rec2, "reviewer"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := st2.ReloadIfChanged(); err != nil {
		t.Fatal(err)
	}
	if eff := st2.Resolve(b); eff.Status != StatusFailed || eff.AllowsUse() {
		t.Fatalf("expected FAILED after reload, got %s", eff.Status)
	}
	// Invalid status is rejected.
	if _, err := st2.SetStatus("groq", "llama-3.3-70b-versatile", "NOPE", "", "", "x"); err == nil {
		t.Fatal("invalid status must be rejected")
	}
	// History recorded the transitions.
	h := st2.History(0)
	if len(h) < 3 {
		t.Fatalf("expected history events, got %d", len(h))
	}
	// Corrupt file must not open the gate or crash.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st2.ReloadIfChanged(); err == nil {
		t.Fatal("corrupt store must return error")
	}
	if eff := st2.Resolve(b); eff.Status != StatusFailed {
		t.Fatalf("in-memory state must be kept after corrupt reload, got %s", eff.Status)
	}
}
