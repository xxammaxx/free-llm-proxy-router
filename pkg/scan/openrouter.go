package scan

// Provider: OpenRouter
// Docs: https://openrouter.ai/docs/quickstart
//       https://openrouter.ai/docs/guides/routing/model-fallbacks
//       https://openrouter.ai/docs/guides/routing/routers/free-models-router
// Last verified: 2026-02-28
// Free tier: 50 req/day (1000 req/day with $10+ balance)
// Native features: models[] fallback array, openrouter/free router
// Auth: Authorization: Bearer (standard)
// Special headers: HTTP-Referer and X-Title required on all requests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/approval"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
)

// OpenRouterScanner discovers explicitly zero-priced variants in the
// OpenRouter and Kilo Gateway model catalogs.
type OpenRouterScanner struct {
	Client *http.Client
}

type orModel struct {
	ID                  string         `json:"id"`
	Context             int            `json:"context_length"`
	SupportedParameters []string       `json:"supported_parameters"`
	CanonicalSlug       string         `json:"canonical_slug"`
	Pricing             map[string]any `json:"pricing"`
}

type orModelsResponse struct {
	Data []orModel `json:"data"`
}

func (s *OpenRouterScanner) ScanFreeModels(ctx context.Context, cfg config.ProviderConfig) ([]catalog.CatalogEntry, error) {
	endpoint := cfg.Discovery.ModelsEndpoint
	if endpoint == "" {
		endpoint = "/models"
	}
	url := strings.TrimRight(cfg.BaseURL, "/") + endpoint

	req, err := makeRequest(ctx, url, cfg)
	if err != nil {
		return nil, err
	}

	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("openrouter models request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s models: status %d", cfg.ID, resp.StatusCode)
	}
	const maxCatalogBytes = 8 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil || len(body) > maxCatalogBytes {
		return nil, fmt.Errorf("%s model catalog could not be read within size limit", cfg.ID)
	}

	var or orModelsResponse
	if err := json.Unmarshal(body, &or); err != nil {
		return nil, fmt.Errorf("parsing openrouter models: %w", err)
	}

	var entries []catalog.CatalogEntry
	for _, m := range or.Data {
		if !strings.HasSuffix(m.ID, ":free") || strings.HasPrefix(m.ID, "~") || !approval.ExplicitFreePrices(m.Pricing) {
			continue
		}

		meta := map[string]any{"pricing": m.Pricing}
		if m.CanonicalSlug != "" {
			meta["revision"] = m.CanonicalSlug
		}
		if m.SupportedParameters != nil {
			meta["supported_parameters"] = m.SupportedParameters
		}

		entries = append(entries, catalog.CatalogEntry{
			ProviderID:     cfg.ID,
			ModelID:        m.ID,
			IsFree:         true,
			TierType:       "free",
			ContextWindow:  m.Context,
			Metadata:       meta,
			DiscoveredAt:   time.Now(),
			LastVerifiedAt: time.Now(),
		})
	}
	return entries, nil
}
