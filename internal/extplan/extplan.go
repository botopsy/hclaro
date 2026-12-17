// Package extplan holds plan documents made elsewhere (CI, HCP) for read-only review (M36-03).
// A record is the redacted review only: the upload is parsed with plan.Parse and its bytes are
// dropped, so nothing from it is written to disk, and nothing here can apply, cost or import.
package extplan

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"hclaro/internal/ids"
	"hclaro/internal/plan"
	"hclaro/internal/state"
	"hclaro/internal/tfpolicy"
)

const (
	// TTL matches the expiry of saved plans.
	TTL = time.Hour
	// MaxRecords bounds memory; the oldest record is replaced first.
	MaxRecords = 5
	// MaxNameLen bounds the display name taken from the uploaded file name.
	MaxNameLen = 120
)

// Record is one reviewed external plan.
type Record struct {
	ID      string
	Name    string
	Opened  time.Time
	Review  plan.Review
	Version string
}

// RefusalError is a refusal with a message safe to show.
type RefusalError struct{ Code, Message string }

func (e *RefusalError) Error() string { return e.Message }

func refuse(code, format string, args ...any) error {
	return &RefusalError{code, fmt.Sprintf(format, args...)}
}

// Store keeps records in memory. The zero value is not usable; use New.
type Store struct {
	mu      sync.Mutex
	now     func() time.Time
	records []*Record
}

func New() *Store { return &Store{now: time.Now} }

// Add parses raw (the output of `terraform show -json <planfile>`) and keeps the review.
func (s *Store) Add(name string, raw []byte) (*Record, error) {
	rec, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	rec.ID = ids.New()
	rec.Name = cleanName(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec.Opened = s.now()
	s.sweep()
	s.records = append(s.records, rec)
	if len(s.records) > MaxRecords {
		s.records = s.records[len(s.records)-MaxRecords:]
	}
	return rec, nil
}

// Parse checks that raw is a supported plan document and returns its redacted review.
func Parse(raw []byte) (*Record, error) {
	if len(raw) > state.MaxBytes {
		return nil, refuse("plan_too_large", "This file is larger than the %d MiB limit.", state.MaxBytes>>20)
	}
	var head struct {
		Format  string          `json:"format_version"`
		Version string          `json:"terraform_version"`
		Planned json.RawMessage `json:"planned_values"`
		Values  json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, refuse("not_a_plan", "This file is not JSON. Upload the output of `terraform show -json <planfile>` or `tofu show -json <planfile>`.")
	}
	switch {
	case len(head.Planned) == 0 && len(head.Values) > 0:
		return nil, refuse("state_not_plan", "This is a state document, not a plan. Upload the output of `show -json <planfile>`.")
	case len(head.Planned) == 0 || head.Format == "":
		return nil, refuse("not_a_plan", "This JSON is not a plan. Upload the output of `terraform show -json <planfile>` or `tofu show -json <planfile>`.")
	case !strings.HasPrefix(head.Format, "1."):
		return nil, refuse("unsupported_format", "Plan format version %q is not supported. Hclaro reads format 1.x.", truncate(head.Format))
	case !tfpolicy.Supported("terraform", head.Version) && !tfpolicy.Supported("tofu", head.Version):
		return nil, refuse("unsupported_engine", "This plan was made with engine version %q. Hclaro supports %s.", truncate(head.Version), tfpolicy.SupportText)
	}
	review, err := plan.Parse(raw)
	if err != nil {
		return nil, refuse("not_a_plan", "This plan could not be read: %s.", err.Error())
	}
	return &Record{Review: review, Version: head.Version}, nil
}

// Get returns a live record.
func (s *Store) Get(id string) (*Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	for _, r := range s.records {
		if r.ID == id {
			return r, true
		}
	}
	return nil, false
}

// List returns live records, newest first.
func (s *Store) List() []*Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep()
	out := make([]*Record, 0, len(s.records))
	for i := len(s.records) - 1; i >= 0; i-- {
		out = append(out, s.records[i])
	}
	return out
}

// Close drops one record; it reports whether it existed.
func (s *Store) Close(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.records {
		if r.ID == id {
			s.records = append(s.records[:i], s.records[i+1:]...)
			return true
		}
	}
	return false
}

// ExpiresAt is when the record is dropped.
func (r *Record) ExpiresAt() time.Time { return r.Opened.Add(TTL) }

func (s *Store) sweep() {
	live := s.records[:0]
	for _, r := range s.records {
		if s.now().Before(r.ExpiresAt()) {
			live = append(live, r)
		}
	}
	s.records = live
}

// cleanName keeps a base name made of printable characters, never a path.
func cleanName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > MaxNameLen {
		name = string(r[:MaxNameLen])
	}
	if name == "" {
		return "plan.json"
	}
	return name
}

func truncate(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}
