package approval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Event is one append-only status change in the approval store.
type Event struct {
	Time       time.Time `json:"time"`
	ProviderID string    `json:"provider_id"`
	ModelID    string    `json:"model_id"`
	From       Status    `json:"from,omitempty"`
	To         Status    `json:"to"`
	Reason     string    `json:"reason,omitempty"`
	Actor      string    `json:"actor,omitempty"`
	Evidence   string    `json:"evidence,omitempty"`
}

// storeFile is the JSON file format of the approval store.
type storeFile struct {
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
	Records   []Record  `json:"records"`
	History   []Event   `json:"history,omitempty"`
}

const maxHistory = 2000

// Store holds approval records and persists them atomically as JSON.
// Its zero value is not usable; use Open or NewMemory.
type Store struct {
	mu       sync.RWMutex
	path     string
	persist  bool
	records  map[string]Record
	history  []Event
	lastMod  time.Time
	lastSize int64
}

// Open loads an approval store from path. A missing file starts an empty
// store that is created on the first write. Empty path creates a memory-only
// store (used by tests and by routers with the gate disabled).
func Open(path string) (*Store, error) {
	s := &Store{
		path:    expandHome(path),
		persist: strings.TrimSpace(path) != "",
		records: make(map[string]Record),
	}
	if s.persist {
		if err := s.loadLocked(); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return s, nil
}

// NewMemory creates an in-memory store.
func NewMemory() *Store {
	return &Store{records: make(map[string]Record)}
}

// Path returns the backing file path (empty for a memory store).
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func (s *Store) loadLocked() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return os.ErrNotExist
		}
		return fmt.Errorf("reading approval store %s: %w", s.path, err)
	}
	var f storeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("parsing approval store %s: %w", s.path, err)
	}
	recs := make(map[string]Record, len(f.Records))
	for _, r := range f.Records {
		if err := r.Validate(); err != nil {
			return fmt.Errorf("approval store %s: %w", s.path, err)
		}
		if !r.Status.Valid() {
			return fmt.Errorf("approval store %s: record %s has invalid status %q", s.path, r.Key(), r.Status)
		}
		recs[r.Key()] = r
	}
	s.records = recs
	s.history = f.History
	if st, err := os.Stat(s.path); err == nil {
		s.lastMod = st.ModTime()
		s.lastSize = st.Size()
	}
	return nil
}

// ReloadIfChanged reloads the file if another process (CLI, benchmark runner)
// modified it since the last read. A malformed file is rejected and the
// in-memory state is kept, so a bad edit cannot open the gate.
func (s *Store) ReloadIfChanged() error {
	if s == nil || !s.persist {
		return nil
	}
	st, err := os.Stat(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	s.mu.RLock()
	same := st.ModTime().Equal(s.lastMod) && st.Size() == s.lastSize
	s.mu.RUnlock()
	if same {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return err
	}
	return nil
}

func (s *Store) saveLocked() error {
	if !s.persist {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("creating approval store dir: %w", err)
	}
	f := storeFile{Version: 1, UpdatedAt: time.Now().UTC(), History: s.history}
	for _, r := range s.records {
		f.Records = append(f.Records, r)
	}
	sort.Slice(f.Records, func(i, j int) bool {
		ki, kj := f.Records[i].Key(), f.Records[j].Key()
		if ki != kj {
			return ki < kj
		}
		return f.Records[i].InferenceConfig < f.Records[j].InferenceConfig
	})
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding approval store: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("writing approval store: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("replacing approval store: %w", err)
	}
	if st, err := os.Stat(s.path); err == nil {
		s.lastMod = st.ModTime()
		s.lastSize = st.Size()
	}
	return nil
}

// Snapshot returns all records sorted by key.
func (s *Store) Snapshot() []Record {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Record, 0, len(s.records))
	for _, r := range s.records {
		// Resolve QUOTA_EXHAUSTED timers for display.
		if r.Status == StatusQuotaExhausted && r.QuotaResetAt != nil && !time.Now().Before(*r.QuotaResetAt) {
			if r.ResumeStatus != "" && r.ResumeStatus.Valid() {
				r.Status = r.ResumeStatus
			} else {
				r.Status = StatusRevalidationRequired
			}
			r.Reason = "quota window renewed"
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ProviderID != out[j].ProviderID {
			return out[i].ProviderID < out[j].ProviderID
		}
		return out[i].ModelID < out[j].ModelID
	})
	return out
}

// History returns up to limit most recent events (all if limit <= 0), newest last.
func (s *Store) History(limit int) []Event {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	h := s.history
	if limit > 0 && len(h) > limit {
		h = h[len(h)-limit:]
	}
	out := make([]Event, len(h))
	copy(out, h)
	return out
}

// Get returns the stored record for provider/model, if any.
func (s *Store) Get(providerID, modelID string) (Record, bool) {
	if s == nil {
		return Record{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[providerID+"/"+modelID]
	return r, ok
}

// Resolve returns the effective status of a binding at the current time.
func (s *Store) Resolve(b Binding) Effective {
	return s.resolve(b, time.Now())
}

// ResolveAt returns the effective status at a specific time.
func (s *Store) ResolveAt(b Binding, now time.Time) Effective {
	return s.resolve(b, now)
}

// Put stores a full record (used by the benchmark runner and CLI). Fields not
// supplied by the caller keep the previous record's values. The status change
// is appended to the history.
func (s *Store) Put(rec Record, actor string) (Record, error) {
	if s == nil {
		return Record{}, fmt.Errorf("nil approval store")
	}
	if err := rec.Validate(); err != nil {
		return Record{}, err
	}
	if !rec.Status.Valid() {
		return Record{}, fmt.Errorf("invalid approval status %q", rec.Status)
	}
	if s.persist {
		if err := s.ReloadIfChanged(); err != nil {
			return Record{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := rec.Key()
	old, hadOld := s.records[key]
	from := Status("")
	if hadOld {
		from = old.Status
		// Keep the previous full binding only for fields the new record
		// leaves empty (e.g. CLI status-only updates).
		if rec.BaseURL == "" {
			rec.BaseURL = old.BaseURL
		}
		if rec.ModelVersion == "" {
			rec.ModelVersion = old.ModelVersion
		}
		if rec.ModelFingerprint == "" {
			rec.ModelFingerprint = old.ModelFingerprint
		}
		if rec.InferenceConfig == "" {
			rec.InferenceConfig = old.InferenceConfig
		}
		if rec.Reason == "" {
			rec.Reason = old.Reason
		}
		if rec.Evidence == "" {
			rec.Evidence = old.Evidence
		}
		if rec.BenchmarkRunID == "" {
			rec.BenchmarkRunID = old.BenchmarkRunID
		}
		if rec.ReferenceModel == "" {
			rec.ReferenceModel = old.ReferenceModel
		}
		if rec.Scores == nil {
			rec.Scores = old.Scores
		}
		if rec.Overrides == nil {
			rec.Overrides = old.Overrides
		}
	}
	rec.UpdatedAt = time.Now().UTC()
	rec.UpdatedBy = actor
	s.records[key] = rec
	s.history = append(s.history, Event{
		Time: rec.UpdatedAt, ProviderID: rec.ProviderID, ModelID: rec.ModelID,
		From: from, To: rec.Status, Reason: rec.Reason, Actor: actor, Evidence: rec.Evidence,
	})
	if len(s.history) > maxHistory {
		s.history = s.history[len(s.history)-maxHistory:]
	}
	if err := s.saveLocked(); err != nil {
		if hadOld {
			s.records[key] = old
		} else {
			delete(s.records, key)
		}
		s.history = s.history[:len(s.history)-1]
		return Record{}, err
	}
	return rec, nil
}

// SetStatus changes only the status of an existing (or new) record and
// preserves its benchmark binding and scores.
func (s *Store) SetStatus(providerID, modelID string, status Status, reason, evidence, actor string) (Record, error) {
	if s == nil {
		return Record{}, fmt.Errorf("nil approval store")
	}
	rec, ok := s.Get(providerID, modelID)
	if !ok {
		return Record{}, fmt.Errorf("no approval record for %s/%s; create one with a binding first", providerID, modelID)
	}
	rec.Status = status
	if reason != "" {
		rec.Reason = reason
	}
	if evidence != "" {
		rec.Evidence = evidence
	}
	return s.Put(rec, actor)
}

// MarkQuotaExhausted temporarily blocks a PASSED model until resetAt and
// remembers that it resumes as PASSED.
func (s *Store) MarkQuotaExhausted(providerID, modelID string, resetAt time.Time, reason string) error {
	if s == nil {
		return nil
	}
	_, ok := s.Get(providerID, modelID)
	if !ok {
		return nil // unapproved models stay blocked anyway
	}
	s.mu.RLock()
	rec := s.records[providerID+"/"+modelID]
	s.mu.RUnlock()
	if rec.Status != StatusPassed && rec.Status != StatusQuotaExhausted {
		return nil
	}
	rec.Status = StatusQuotaExhausted
	rec.ResumeStatus = StatusPassed
	t := resetAt.UTC()
	rec.QuotaResetAt = &t
	if reason != "" {
		rec.Reason = reason
	}
	_, err := s.Put(rec, "router")
	return err
}
