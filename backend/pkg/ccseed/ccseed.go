// Package ccseed carries the built-in CC rule groups. The source of truth is
// edge/seed/cc-builtin.json; go run ./tools/edgeassets copies it into
// seed_gen.go so the master binary needs no file at run time. / §9.12
package ccseed

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type Condition struct {
	Field  string   `json:"field"`
	Key    string   `json:"key,omitempty"`
	Op     string   `json:"op"`
	Values []string `json:"values,omitempty"`
}

type Matcher struct {
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Conditions []Condition `json:"conditions"`
}

type Filter struct {
	Code   string          `json:"code"`
	Name   string          `json:"name"`
	Type   string          `json:"type"`
	Params json.RawMessage `json:"params"`
}

type Rule struct {
	Matcher   string `json:"matcher"`
	Filter1   string `json:"filter1"`
	Filter2   string `json:"filter2,omitempty"`
	Action    string `json:"action"`
	MatchMode string `json:"match_mode"`
}

type Group struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Sort  int    `json:"sort"`
	Rules []Rule `json:"rules"`
}

type Seed struct {
	Version  int       `json:"version"`
	Note     string    `json:"note,omitempty"`
	Matchers []Matcher `json:"matchers"`
	Filters  []Filter  `json:"filters"`
	Groups   []Group   `json:"groups"`
}

// Builtin parses the embedded seed and checks that every rule names a known
// matcher and filter and that codes are unique.
func Builtin() (*Seed, error) { return Parse([]byte(builtinJSON)) }

func Parse(raw []byte) (*Seed, error) {
	var s Seed
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("cc seed: %w", err)
	}
	if s.Version != 1 {
		return nil, fmt.Errorf("cc seed: unsupported version %d", s.Version)
	}
	matchers, filters, groups := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, m := range s.Matchers {
		if m.Code == "" || matchers[m.Code] {
			return nil, fmt.Errorf("cc seed: bad or duplicate matcher %q", m.Code)
		}
		matchers[m.Code] = true
	}
	for _, f := range s.Filters {
		if f.Code == "" || filters[f.Code] {
			return nil, fmt.Errorf("cc seed: bad or duplicate filter %q", f.Code)
		}
		filters[f.Code] = true
	}
	for _, g := range s.Groups {
		if g.Code == "" || len(g.Code) > 32 || groups[g.Code] || len(g.Rules) == 0 {
			return nil, fmt.Errorf("cc seed: bad or duplicate group %q", g.Code)
		}
		groups[g.Code] = true
		for _, r := range g.Rules {
			if !matchers[r.Matcher] || !filters[r.Filter1] || (r.Filter2 != "" && !filters[r.Filter2]) {
				return nil, fmt.Errorf("cc seed: group %q has a rule with an unknown matcher or filter", g.Code)
			}
		}
	}
	return &s, nil
}
