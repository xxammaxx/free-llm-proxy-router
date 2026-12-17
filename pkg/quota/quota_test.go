package quota

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
)

func TestNextReset(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)
	if got := NextReset(now, 0, "daily"); !got.Equal(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("daily reset: %v", got)
	}
	if got := NextReset(now, 12, "daily"); !got.Equal(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("daily reset before hour: %v", got)
	}
	if got := NextReset(now, 0, "weekly"); !got.Equal(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekly reset (next Monday): %v", got)
	}
	if got := NextReset(now, 0, "monthly"); !got.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("monthly reset: %v", got)
	}
}

func TestReserveLimitsAndRollover(t *testing.T) {
	limits := config.FreeLimitsConfig{RequestsPerDay: 2, TokensPerDay: 100, ResetUTCHour: 0}
	tr, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	r1 := tr.Reserve("groq", "m1", limits, 40, now)
	if !r1.Allowed || r1.ReservedTokens != 40 {
		t.Fatalf("first reserve failed: %+v", r1)
	}
	tr.Settle("groq", "m1", limits, 40, 30) // actual usage 30
	if rem := tr.Remaining("groq", "m1", limits, now); rem.RequestsRemain != 1 || rem.TokensRemain != 70 {
		t.Fatalf("unexpected remaining after settle: %+v", rem)
	}
	if r2 := tr.Reserve("groq", "m1", limits, 30, now); !r2.Allowed {
		t.Fatalf("second reserve failed: %+v", r2)
	}
	if r3 := tr.Reserve("groq", "m1", limits, 10, now); r3.Allowed {
		t.Fatal("third reserve must hit request limit")
	}
	// Another model shares the provider-scoped bucket.
	if r4 := tr.Reserve("groq", "m2", limits, 10, now); r4.Allowed {
		t.Fatal("provider-scoped bucket must block m2 too")
	}
	// After reset the quota is available again.
	nextDay := time.Date(2026, 12, 18, 0, 0, 1, 0, time.UTC)
	if r5 := tr.Reserve("groq", "m1", limits, 10, nextDay); !r5.Allowed {
		t.Fatal("quota must roll over after reset")
	}
	// Token limit blocks before request limit.
	limits2 := config.FreeLimitsConfig{RequestsPerDay: 10, TokensPerDay: 50, QuotaScope: "model"}
	if r := tr.Reserve("p", "m", limits2, 60, now); r.Allowed {
		t.Fatal("token reservation exceeding budget must be blocked")
	}
	if r := tr.Reserve("p", "m", limits2, 20, now); !r.Allowed {
		t.Fatal("within-budget reservation must pass")
	}
	// Release only returns tokens, request stays counted.
	tr.Release("p", "m", limits2, 20)
	if rem := tr.Remaining("p", "m", limits2, now); rem.RequestsUsed != 1 || rem.TokensUsed != 0 {
		t.Fatalf("release accounting wrong: %+v", rem)
	}
	// Model scope allows a second model independently.
	if r := tr.Reserve("p", "m2", limits2, 20, now); !r.Allowed {
		t.Fatal("model-scoped quota must be independent")
	}
}

func TestPersistence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "quota.json")
	tr, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	limits := config.FreeLimitsConfig{RequestsPerDay: 5, TokensPerDay: 1000}
	now := time.Now().UTC()
	tr.Reserve("groq", "m1", limits, 100, now)
	tr.Settle("groq", "m1", limits, 100, 80)
	if err := tr.Flush(); err != nil {
		t.Fatal(err)
	}
	tr2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	rem := tr2.Remaining("groq", "m1", limits, now)
	if rem.RequestsUsed != 1 || rem.TokensUsed != 80 {
		t.Fatalf("persisted usage wrong: %+v", rem)
	}
}
