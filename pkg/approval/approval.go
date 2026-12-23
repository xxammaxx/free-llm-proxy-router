// Package approval implements the persistent model approval gate and the
// zero-cost / terms-of-service provider policy.
//
// A model may only be used when a PASSED record exists for the exact
// combination of provider, model ID, model version/fingerprint, base URL and
// inference configuration that was benchmarked. Every other state blocks use.
package approval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
)

// Status is the persistent approval state of a model binding.
type Status string

const (
	StatusUntested             Status = "UNTESTED"
	StatusBenchmarkRunning     Status = "BENCHMARK_RUNNING"
	StatusFailed               Status = "REJECTED"
	StatusPassed               Status = "QUALIFIED"
	StatusReferenceBlocked     Status = "REFERENCE_BLOCKED"
	StatusRevalidationRequired Status = "REVALIDATION_REQUIRED"
	StatusQuotaExhausted       Status = "QUOTA_EXHAUSTED"
	StatusProviderUnavailable  Status = "PROVIDER_UNAVAILABLE"
	StatusTOSRestricted        Status = "TOS_RESTRICTED"
	StatusCostRisk             Status = "COST_RISK"
)

// AllStatuses is the complete list of valid states, in lifecycle order.
var AllStatuses = []Status{
	StatusUntested, StatusBenchmarkRunning, StatusFailed, StatusPassed, StatusReferenceBlocked,
	StatusRevalidationRequired, StatusQuotaExhausted, StatusProviderUnavailable,
	StatusTOSRestricted, StatusCostRisk,
}

// UnmarshalJSON also accepts status values used by earlier router versions.
func (s *Status) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	switch value {
	case "FAILED":
		*s = StatusFailed
	case "PASSED":
		*s = StatusPassed
	default:
		*s = Status(value)
	}
	return nil
}

// Valid reports whether s is a defined state.
func (s Status) Valid() bool {
	for _, v := range AllStatuses {
		if s == v {
			return true
		}
	}
	return false
}

// AllowsUse reports whether the state permits regular routing. Only PASSED
// allows use. QUOTA_EXHAUSTED is resolved to its resume state by Store before
// this is consulted.
func (s Status) AllowsUse() bool { return s == StatusPassed }

// Binding identifies the exact provider/model configuration an approval is
// bound to. A change to any field invalidates the approval.
type Binding struct {
	ProviderID       string `json:"provider_id"`
	ModelID          string `json:"model_id"`
	BaseURL          string `json:"base_url,omitempty"`
	ModelVersion     string `json:"model_version,omitempty"`
	ModelFingerprint string `json:"model_fingerprint,omitempty"`
	InferenceConfig  string `json:"inference_config,omitempty"`
}

// Key returns the stable map key "provider/model".
func (b Binding) Key() string { return b.ProviderID + "/" + b.ModelID }

// Validate checks that the required identity fields are present.
func (b Binding) Validate() error {
	if strings.TrimSpace(b.ProviderID) == "" || strings.TrimSpace(b.ModelID) == "" {
		return fmt.Errorf("provider_id and model_id are required")
	}
	return nil
}

// Compatible reports whether an approved record for `approved` still applies
// to the current binding `current`. It returns a short reason on mismatch.
func Compatible(approved, current Binding) (bool, string) {
	if approved.ProviderID != current.ProviderID || approved.ModelID != current.ModelID {
		return false, "provider or model id changed"
	}
	if strings.TrimRight(approved.BaseURL, "/") != strings.TrimRight(current.BaseURL, "/") {
		return false, "provider base_url changed"
	}
	if approved.ModelVersion != current.ModelVersion {
		return false, "model version changed"
	}
	if approved.ModelFingerprint != current.ModelFingerprint {
		return false, "catalog fingerprint changed"
	}
	if approved.InferenceConfig != current.InferenceConfig {
		return false, "inference configuration changed"
	}
	return true, ""
}

// ModelVersion extracts an explicit version/snapshot identifier from catalog
// metadata when the provider exposes one. Empty means "no version published".
func ModelVersion(e catalog.CatalogEntry) string {
	for _, key := range []string{"version", "model_version", "snapshot", "revision"} {
		if v, ok := e.Metadata[key]; ok {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				return s
			}
		}
	}
	return ""
}

// FingerprintCatalogEntry returns a deterministic hash of the catalog fields
// that determine model identity and cost. A provider quietly swapping a model
// behind the same ID changes context window, tool support or pricing metadata
// and invalidates the approval.
func FingerprintCatalogEntry(e catalog.CatalogEntry) string {
	meta := make(map[string]any, len(e.Metadata))
	for k, v := range e.Metadata {
		switch k {
		case "last_updated", "discovered_at", "fetched_at":
			continue
		}
		meta[k] = v
	}
	payload := map[string]any{
		"provider_id":    e.ProviderID,
		"model_id":       e.ModelID,
		"is_free":        e.IsFree,
		"tier_type":      e.TierType,
		"context_window": e.ContextWindow,
		"metadata":       meta,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// InferenceConfigFingerprint hashes the provider-level settings that change
// what the model actually receives (service tier, provider-native fallback).
// Provider base URL, model id and fingerprint are separate binding fields.
func InferenceConfigFingerprint(p config.ProviderConfig) string {
	payload := map[string]any{
		"service_tier":            p.NativeFeatures.ServiceTier,
		"native_fallback_enabled": p.NativeFeatures.NativeFallbackEnabled,
		"free_router_model":       p.NativeFeatures.FreeRouterModel,
		"billing_mode":            p.BillingMode,
		"privacy":                 p.TrainsOnInputs,
		"data_retention":          p.DataRetention,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// BindingFor builds the current binding for a provider/model pair.
func BindingFor(p config.ProviderConfig, e catalog.CatalogEntry) Binding {
	return Binding{
		ProviderID:       p.ID,
		ModelID:          e.ModelID,
		BaseURL:          strings.TrimRight(p.BaseURL, "/"),
		ModelVersion:     ModelVersion(e),
		ModelFingerprint: FingerprintCatalogEntry(e),
		InferenceConfig:  InferenceConfigFingerprint(p),
	}
}

// ExplicitFreePrices accepts only catalog prices that include both token
// directions and quote zero for every advertised charge.
func ExplicitFreePrices(prices map[string]any) bool {
	if prices["prompt"] == nil || prices["completion"] == nil {
		return false
	}
	for _, value := range prices {
		switch price := value.(type) {
		case string:
			if zero, err := strconv.ParseFloat(price, 64); err != nil || zero != 0 {
				return false
			}
		case float64:
			if price != 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// EvaluateFreeModel applies the catalog checks shared by routing and
// qualification. A model's price and identity must be specific to the route.
func EvaluateFreeModel(entry catalog.CatalogEntry, now time.Time) ProviderVerdict {
	if IsDynamicRouterModel(entry.ModelID) {
		return ProviderVerdict{Status: StatusUntested, Reason: "dynamic router model has no fixed identity"}
	}
	if !entry.IsFree || strings.EqualFold(entry.TierType, "credit") {
		return ProviderVerdict{Status: StatusCostRisk, Reason: "catalog entry is not explicitly free"}
	}
	if entry.NeedsReverification {
		return ProviderVerdict{Status: StatusRevalidationRequired, Reason: "catalog entry needs revalidation"}
	}
	if entry.ProviderID == "openrouter" || entry.ProviderID == "kilo-gateway" {
		prices, _ := entry.Metadata["pricing"].(map[string]any)
		if !strings.HasSuffix(entry.ModelID, ":free") || strings.HasPrefix(entry.ModelID, "~") || !ExplicitFreePrices(prices) {
			return ProviderVerdict{Status: StatusCostRisk, Reason: "gateway requires an explicit :free model with zero prices"}
		}
		if entry.LastVerifiedAt.IsZero() || entry.LastVerifiedAt.After(now) || now.Sub(entry.LastVerifiedAt) > 24*time.Hour {
			return ProviderVerdict{Status: StatusRevalidationRequired, Reason: "gateway catalog pricing must be refreshed"}
		}
	}
	return ProviderVerdict{Allowed: true}
}

// IsDynamicRouterModel reports whether a model ID is a provider-side router
// that chooses the actual model itself. Such models must not be used for
// development work in strict mode: the model that actually answered is not
// verifiable and could be unapproved.
func IsDynamicRouterModel(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	switch m {
	case "auto", "free", "openrouter/free", "openrouter/auto", "kilo-auto/free",
		"kilocode/auto", "kilocode/free":
		return true
	}
	if strings.HasSuffix(m, "/auto") || strings.HasSuffix(m, "/free") ||
		strings.HasSuffix(m, "-auto") || strings.HasSuffix(m, ":auto") {
		// Models such as "openrouter/free" and vendor auto routers.
		if strings.Contains(m, "auto") || strings.HasSuffix(m, "/free") {
			return true
		}
	}
	return false
}

// ProviderVerdict is the zero-cost / terms result for one provider.
type ProviderVerdict struct {
	Allowed bool
	Status  Status
	Reason  string
}

// EvaluateProvider applies the hard zero-cost, terms and privacy rules.
// When zeroCost is false only enablement and credentials are checked.
func EvaluateProvider(p *config.ProviderConfig, zeroCost, commercialUse, requireNoTraining bool) ProviderVerdict {
	if p == nil || !p.Enabled {
		return ProviderVerdict{Status: StatusProviderUnavailable, Reason: "provider disabled"}
	}
	if p.MissingKey() {
		return ProviderVerdict{Status: StatusProviderUnavailable, Reason: "missing credentials (api_key_env " + p.APIKeyEnv + " is empty)"}
	}
	if !zeroCost {
		return ProviderVerdict{Allowed: true}
	}
	mode := strings.ToLower(strings.TrimSpace(p.BillingMode))
	switch mode {
	case "free_api", "free_keyless", "local":
		// allowed billing class
	case "credit", "paid":
		return ProviderVerdict{Status: StatusCostRisk, Reason: "billing mode " + mode + " can incur charges"}
	default:
		return ProviderVerdict{Status: StatusCostRisk, Reason: "billing mode not verified as zero-cost"}
	}
	if strings.EqualFold(p.TierType, "credit") {
		return ProviderVerdict{Status: StatusCostRisk, Reason: "credit-based tier can incur charges"}
	}
	if !p.ZeroCostVerified {
		return ProviderVerdict{Status: StatusCostRisk, Reason: "zero-cost status not verified against official documentation"}
	}
	if p.RequiresPaymentMethod {
		return ProviderVerdict{Status: StatusCostRisk, Reason: "provider requires a payment method"}
	}
	if p.AutoTopUp {
		return ProviderVerdict{Status: StatusCostRisk, Reason: "provider can auto top up credit"}
	}
	if !strings.EqualFold(p.TOSAutomatedUse, "allowed") {
		return ProviderVerdict{Status: StatusTOSRestricted, Reason: "automated API use not confirmed as allowed by the provider terms"}
	}
	if commercialUse && !strings.EqualFold(p.TOSCommercialUse, "allowed") {
		return ProviderVerdict{Status: StatusTOSRestricted, Reason: "commercial use not confirmed as allowed by the provider terms"}
	}
	if requireNoTraining && !strings.EqualFold(p.TrainsOnInputs, "no") {
		return ProviderVerdict{Status: StatusTOSRestricted, Reason: "input data may be used for model training"}
	}
	return ProviderVerdict{Allowed: true}
}

// Record is one persistent approval entry.
type Record struct {
	Binding
	Status         Status             `json:"status"`
	Reason         string             `json:"reason,omitempty"`
	Evidence       string             `json:"evidence,omitempty"`
	BenchmarkRunID string             `json:"benchmark_run_id,omitempty"`
	ReferenceModel string             `json:"reference_model,omitempty"`
	Scores         map[string]float64 `json:"scores,omitempty"`
	// Overrides are injected into the upstream request body for this model so
	// production inference matches the benchmarked configuration.
	Overrides map[string]any `json:"inference_overrides,omitempty"`
	// ResumeStatus is the state returned to once QuotaResetAt passes while
	// the record is QUOTA_EXHAUSTED (default PASSED).
	ResumeStatus Status     `json:"resume_status,omitempty"`
	QuotaResetAt *time.Time `json:"quota_reset_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
	UpdatedBy    string     `json:"updated_by,omitempty"`
}

// Effective is the resolved status of a binding at a point in time.
type Effective struct {
	Record *Record
	Status Status
	Reason string
}

// AllowsUse reports whether routing may use the binding.
func (e Effective) AllowsUse() bool { return e.Status.AllowsUse() }

func (s *Store) resolve(b Binding, now time.Time) Effective {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.records[b.Key()]
	if !ok {
		return Effective{Status: StatusUntested, Reason: "no approval record for this provider/model"}
	}
	rc := rec
	if ok, why := Compatible(rec.Binding, b); !ok {
		return Effective{Record: &rc, Status: StatusRevalidationRequired, Reason: why}
	}
	if rec.Status == StatusQuotaExhausted && rec.QuotaResetAt != nil && !now.Before(*rec.QuotaResetAt) {
		resume := rec.ResumeStatus
		if resume == "" || !resume.Valid() {
			resume = StatusRevalidationRequired
		}
		return Effective{Record: &rc, Status: resume, Reason: "quota window renewed"}
	}
	return Effective{Record: &rc, Status: rec.Status, Reason: rec.Reason}
}
