package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/catalog"
	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
)

func TestRescanCatalog_FailedProviderKeepsPreviousEntries(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"llama-new"}]}`))
	}))
	defer up.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer down.Close()

	path := filepath.Join(t.TempDir(), "catalog.json")
	prev := &catalog.Catalog{Version: 1, Entries: []catalog.CatalogEntry{
		{ProviderID: "cerebras", ModelID: "llama-old", IsFree: true},
		{ProviderID: "mistral", ModelID: "mistral-small", IsFree: true},
	}}
	if err := catalog.Save(prev, path); err != nil {
		t.Fatal(err)
	}

	providers := []config.ProviderConfig{
		{ID: "cerebras", BaseURL: up.URL, Enabled: true},
		{ID: "mistral", BaseURL: down.URL, Enabled: true},
	}
	if err := rescanCatalog(context.Background(), providers, path); err != nil {
		t.Fatal(err)
	}

	got, err := catalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range got.Entries {
		have[e.ProviderID+"/"+e.ModelID] = true
	}
	if !have["cerebras/llama-new"] || have["cerebras/llama-old"] {
		t.Errorf("cerebras should be replaced by the new scan: %v", have)
	}
	if !have["mistral/mistral-small"] {
		t.Errorf("mistral scan failed, its previous entries must be kept: %v", have)
	}
}

func TestRescanCatalogDropsRemovedFreeGatewayRoutes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"vendor/model:free","pricing":{"prompt":"0","completion":"0.02"}}]}`))
	}))
	defer upstream.Close()

	path := filepath.Join(t.TempDir(), "catalog.json")
	old := &catalog.Catalog{Entries: []catalog.CatalogEntry{
		{ProviderID: "kilo-gateway", ModelID: "vendor/model:free", IsFree: true},
	}}
	if err := catalog.Save(old, path); err != nil {
		t.Fatal(err)
	}
	providers := []config.ProviderConfig{{ID: "kilo-gateway", BaseURL: upstream.URL, Enabled: true}}
	if err := rescanCatalog(context.Background(), providers, path); err != nil {
		t.Fatal(err)
	}
	current, err := catalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.Entries) != 0 {
		t.Fatalf("previous pricing survived a successful scan: %+v", current.Entries)
	}
}

func TestTailnetFrontendRoutesOnlyPublicInference(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" && r.Header.Get("Authorization") != "Bearer client-token" {
			t.Error("authorization was not forwarded")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	h := tailnetHandler(target, "client-token")
	for _, test := range []struct {
		method, path, token string
		want                int
	}{
		{"GET", "/health", "", 204},
		{"GET", "/v1/models", "", 401},
		{"GET", "/v1/models", "Bearer wrong", 401},
		{"GET", "/v1/models", "Bearer client-token", 204},
		{"POST", "/v1/responses", "Bearer client-token", 204},
		{"POST", "/v1/chat/completions", "Bearer client-token", 204},
		{"GET", "/api/v1/status", "Bearer client-token", 404},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		request.Header.Set("Authorization", test.token)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, request)
		if res.Code != test.want {
			t.Errorf("%s %s: got %d, want %d", test.method, test.path, res.Code, test.want)
		}
	}
}
