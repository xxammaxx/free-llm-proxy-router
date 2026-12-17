// Package quota tracks free-tier request and token budgets persistently per
// provider (or per model), enforces them before an upstream call, and resets
// them automatically at the provider's quota renewal time.
package quota

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kaiser-data/free-llm-proxy-router/pkg/config"
)

// Entry is the persisted usage of one quota bucket in its current period.
type Entry struct {
	ProviderID string    `json:"provider_id"`
	ModelID    string    `json:"model_id,omitempty"`
	Scope      string    `json:"scope"`
	PeriodEnd  time.Time `json:"period_end"`
	Requests   int       `json:"requests"`
	Tokens     int64     `json:"tokens"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Snapshot is the persisted quota ledger.
type Snapshot struct {
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Entries   []Entry   `json:"entries"`
}

// Path returns the backing file path (empty for a memory tracker).
func (t *Tracker) Path() string {
	if t == nil {
		return ""
	}
	return t.path
}

// Remaining describes what is left in a quota window for the API/UI.
type Remaining struct {
	ProviderID     string    `json:"provider_id"`
	ModelID        string    `json:"model_id,omitempty"`
	Scope          string    `json:"scope"`
	RequestsUsed   int       `json:"requests_used"`
	RequestsLimit  int       `json:"requests_limit"`
	RequestsRemain int       `json:"requests_remaining"` // -1 = unlimited/unknown
	TokensUsed     int64     `json:"tokens_used"`
	TokensLimit    int64     `json:"tokens_limit"`
	TokensRemain   int64     `json:"tokens_remaining"` // -1 = unlimited/unknown
	ResetAt        time.Time `json:"reset_at"`
	Exhausted      bool      `json:"exhausted"`
}

// Tracker is a persistent quota ledger safe for concurrent use.
type Tracker struct {
	mu       sync.Mutex
	path     string
	persist  bool
	entries  map[string]*Entry
	lastSave time.Time
	dirty    bool
	lastErr  error
}

// Open loads a quota ledger. A missing file starts empty. Empty path creates
// a memory-only tracker.
func Open(path string) (*Tracker, error) {
	t := &Tracker{entries: make(map[string]*Entry), path: expandHome(path), persist: strings.TrimSpace(path) != ""}
	if !t.persist {
		return t, nil
	}
	data, err := os.ReadFile(t.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return t, nil
		}
		return nil, fmt.Errorf("reading quota ledger %s: %w", t.path, err)
	}
	var s Snapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parsing quota ledger %s: %w", t.path, err)
	}
	for i := range s.Entries {
		e := s.Entries[i]
		if e.ProviderID == "" {
			continue
		}
		t.entries[bucketKey(e.ProviderID, e.ModelID, e.Scope)] = &e
	}
	return t, nil
}

func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func scopeOf(l config.FreeLimitsConfig) string {
	if strings.EqualFold(l.QuotaScope, "model") {
		return "model"
	}
	return "provider"
}

func bucketKey(providerID, modelID, scope string) string {
	if scope == "model" {
		return providerID + "/" + modelID
	}
	return providerID
}

// NextReset returns the next quota renewal at or after now for the given UTC
// hour and interval ("daily" default, "weekly", "monthly").
func NextReset(now time.Time, resetUTCHour int, interval string) time.Time {
	now = now.UTC()
	hour := resetUTCHour
	if hour < 0 || hour > 23 {
		hour = 0
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC)
	switch strings.ToLower(interval) {
	case "weekly":
		// Next Monday at hour; if today is Monday before hour, use today.
		offset := (int(time.Monday) - int(day.Weekday()) + 7) % 7
		if offset == 0 && !day.After(now) {
			offset = 7
		}
		return day.AddDate(0, 0, offset)
	case "monthly":
		first := time.Date(now.Year(), now.Month(), 1, hour, 0, 0, 0, time.UTC)
		if first.After(now) {
			return first
		}
		return first.AddDate(0, 1, 0)
	default:
		if !day.After(now) {
			day = day.AddDate(0, 0, 1)
		}
		return day
	}
}

// currentEntryLocked returns the entry for the bucket, rolling it over if the
// period has ended.
func (t *Tracker) currentEntryLocked(providerID, modelID string, limits config.FreeLimitsConfig, now time.Time) *Entry {
	scope := scopeOf(limits)
	key := bucketKey(providerID, modelID, scope)
	e, ok := t.entries[key]
	reset := NextReset(now, limits.ResetUTCHour, limits.ResetInterval)
	if !ok {
		e = &Entry{ProviderID: providerID, Scope: scope, PeriodEnd: reset}
		if scope == "model" {
			e.ModelID = modelID
		}
		t.entries[key] = e
	}
	if !now.Before(e.PeriodEnd) {
		e.PeriodEnd = reset
		e.Requests = 0
		e.Tokens = 0
		e.UpdatedAt = now.UTC()
		t.dirty = true
	}
	return e
}

// Reservation is the result of a successful budget reservation.
type Reservation struct {
	Allowed        bool
	Reason         string
	ReservedTokens int64
	ResetAt        time.Time
	RequestsUsed   int
	TokensUsed     int64
}

// Reserve checks the quota and reserves one request plus estTokens. When the
// limit is unknown (zero) the bucket is still tracked for observability.
func (t *Tracker) Reserve(providerID, modelID string, limits config.FreeLimitsConfig, estTokens int64, now time.Time) Reservation {
	if t == nil {
		return Reservation{Allowed: true}
	}
	if estTokens < 0 {
		estTokens = 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.currentEntryLocked(providerID, modelID, limits, now)
	if limits.RequestsPerDay > 0 && e.Requests+1 > limits.RequestsPerDay {
		return Reservation{Allowed: false, Reason: "daily request quota exhausted", ResetAt: e.PeriodEnd, RequestsUsed: e.Requests, TokensUsed: e.Tokens}
	}
	if limits.TokensPerDay > 0 && e.Tokens+estTokens > limits.TokensPerDay {
		return Reservation{Allowed: false, Reason: "daily token quota would be exceeded", ResetAt: e.PeriodEnd, RequestsUsed: e.Requests, TokensUsed: e.Tokens}
	}
	e.Requests++
	e.Tokens += estTokens
	e.UpdatedAt = now.UTC()
	t.dirty = true
	t.maybeSaveLocked(now)
	return Reservation{Allowed: true, ReservedTokens: estTokens, ResetAt: e.PeriodEnd, RequestsUsed: e.Requests, TokensUsed: e.Tokens}
}

// Settle replaces the reserved token estimate with actual usage. If actual is
// unknown (<=0), the conservative estimate is kept.
func (t *Tracker) Settle(providerID, modelID string, limits config.FreeLimitsConfig, reserved, actual int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	scope := scopeOf(limits)
	key := bucketKey(providerID, modelID, scope)
	e, ok := t.entries[key]
	if !ok {
		return
	}
	if actual > 0 {
		delta := actual - reserved
		e.Tokens += delta
		if e.Tokens < 0 {
			e.Tokens = 0
		}
		e.UpdatedAt = time.Now().UTC()
		t.dirty = true
		t.maybeSaveLocked(time.Now())
	}
}

// Release returns reserved tokens for a call that never reached the upstream.
// The request attempt itself remains counted.
func (t *Tracker) Release(providerID, modelID string, limits config.FreeLimitsConfig, reserved int64) {
	if t == nil || reserved <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	scope := scopeOf(limits)
	key := bucketKey(providerID, modelID, scope)
	if e, ok := t.entries[key]; ok {
		e.Tokens -= reserved
		if e.Tokens < 0 {
			e.Tokens = 0
		}
		e.UpdatedAt = time.Now().UTC()
		t.dirty = true
	}
}

// Remaining reports the effective remaining quota for a provider/model.
func (t *Tracker) Remaining(providerID, modelID string, limits config.FreeLimitsConfig, now time.Time) Remaining {
	scope := scopeOf(limits)
	reset := NextReset(now, limits.ResetUTCHour, limits.ResetInterval)
	r := Remaining{
		ProviderID: providerID, Scope: scope, ResetAt: reset,
		RequestsRemain: -1, TokensRemain: -1,
		RequestsLimit: limits.RequestsPerDay, TokensLimit: limits.TokensPerDay,
	}
	if scope == "model" {
		r.ModelID = modelID
	}
	if t == nil {
		return r
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	key := bucketKey(providerID, modelID, scope)
	if e, ok := t.entries[key]; ok && now.Before(e.PeriodEnd) {
		r.RequestsUsed = e.Requests
		r.TokensUsed = e.Tokens
		r.ResetAt = e.PeriodEnd
	}
	if limits.RequestsPerDay > 0 {
		r.RequestsRemain = limits.RequestsPerDay - r.RequestsUsed
		if r.RequestsRemain < 0 {
			r.RequestsRemain = 0
		}
	}
	if limits.TokensPerDay > 0 {
		r.TokensRemain = limits.TokensPerDay - r.TokensUsed
		if r.TokensRemain < 0 {
			r.TokensRemain = 0
		}
	}
	r.Exhausted = (limits.RequestsPerDay > 0 && r.RequestsRemain <= 0) ||
		(limits.TokensPerDay > 0 && r.TokensRemain <= 0)
	return r
}

// Snapshot returns all entries with expired periods hidden.
func (t *Tracker) Snapshot() Snapshot {
	if t == nil {
		return Snapshot{Version: 1}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s := Snapshot{Version: 1, UpdatedAt: time.Now().UTC()}
	now := time.Now()
	for _, e := range t.entries {
		if !now.Before(e.PeriodEnd) {
			continue
		}
		cp := *e
		s.Entries = append(s.Entries, cp)
	}
	return s
}

func (t *Tracker) maybeSaveLocked(now time.Time) {
	if !t.persist || !t.dirty {
		return
	}
	if now.Sub(t.lastSave) < 2*time.Second {
		return
	}
	if err := t.saveLocked(); err != nil {
		t.lastErr = err
	}
}

// Flush atomically writes the ledger to disk.
func (t *Tracker) Flush() error {
	if t == nil || !t.persist {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	err := t.saveLocked()
	if err != nil {
		t.lastErr = err
	}
	return err
}

func (t *Tracker) saveLocked() error {
	if !t.persist {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o755); err != nil {
		return fmt.Errorf("creating quota dir: %w", err)
	}
	s := Snapshot{Version: 1, UpdatedAt: time.Now().UTC()}
	for _, e := range t.entries {
		if e.Requests == 0 && e.Tokens == 0 {
			continue
		}
		s.Entries = append(s.Entries, *e)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding quota ledger: %w", err)
	}
	tmp := t.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("writing quota ledger: %w", err)
	}
	if err := os.Rename(tmp, t.path); err != nil {
		return fmt.Errorf("replacing quota ledger: %w", err)
	}
	t.dirty = false
	t.lastSave = time.Now()
	return nil
}

// LastError returns the latest persistence error, if any.
func (t *Tracker) LastError() error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastErr
}
