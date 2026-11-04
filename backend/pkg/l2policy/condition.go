// Package l2policy contains the versioned, pure L2 routing rules shared by the
// control plane and the Agent. It never reads sampled addresses or network state.
package l2policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrInvalid = errors.New("invalid L2 policy")

const ExpressionVersion uint32 = 1

// Context is exclusively administrator-maintained L1 metadata. / U-065.
type Context struct {
	AreaID     string   `json:"area_id"`
	IsOverseas bool     `json:"is_overseas"`
	Labels     []string `json:"labels"`
}

type Expression struct {
	Version uint32    `json:"version"`
	Match   Condition `json:"match"`
}

// Condition is a closed union: exactly one operation must be present.
type Condition struct {
	AreaID     *AreaMatch  `json:"area_id,omitempty"`
	IsOverseas *bool       `json:"is_overseas,omitempty"`
	Labels     *LabelMatch `json:"labels,omitempty"`
	All        []Condition `json:"all,omitempty"`
	Any        []Condition `json:"any,omitempty"`
}
type AreaMatch struct {
	Eq *string  `json:"eq,omitempty"`
	In []string `json:"in,omitempty"`
}
type LabelMatch struct {
	Any []string `json:"any,omitempty"`
	All []string `json:"all,omitempty"`
}

func ValidID(s string) bool {
	n, err := strconv.ParseUint(s, 10, 63)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == s
}

// NormalizeLabels implements trim, exact deduplication and deterministic order.
// Case is significant; an empty label is invalid rather than a wildcard. / U-065.
func NormalizeLabels(labels []string) ([]string, error) {
	out := make([]string, 0, len(labels))
	seen := map[string]bool{}
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" || !utf8.ValidString(label) || strings.IndexFunc(label, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
			return nil, ErrInvalid
		}
		if !seen[label] {
			out = append(out, label)
			seen[label] = true
		}
	}
	slices.Sort(out)
	return out, nil
}

func (c Context) Validate() error {
	labels, err := NormalizeLabels(c.Labels)
	if !ValidID(c.AreaID) || c.Labels == nil || err != nil || len(labels) != len(c.Labels) {
		return ErrInvalid
	}
	for _, label := range c.Labels {
		if strings.TrimSpace(label) != label {
			return ErrInvalid
		}
	}
	return nil
}

// StrictJSON rejects unknown/duplicate fields, null at any depth and trailing JSON.
func StrictJSON(raw []byte, into any) error {
	if !utf8.Valid(raw) {
		return ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	var scan func(int) error
	scan = func(depth int) error {
		if depth > 64 {
			return ErrInvalid
		}
		t, err := d.Token()
		if err != nil || t == nil {
			return ErrInvalid
		}
		delim, ok := t.(json.Delim)
		if !ok {
			return nil
		}
		if delim != '{' && delim != '[' {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				key, e := d.Token()
				name, valid := key.(string)
				if e != nil || !valid || seen[name] {
					return ErrInvalid
				}
				seen[name] = true
			}
			if scan(depth+1) != nil {
				return ErrInvalid
			}
		}
		_, err = d.Token()
		return err
	}
	if scan(0) != nil || exactFields(raw, reflect.TypeOf(into)) != nil {
		return ErrInvalid
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(into) != nil {
		return ErrInvalid
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return ErrInvalid
	}
	return nil
}

// encoding/json accepts case-insensitive field names; the versioned DSL does
// not. Resolve the declared JSON names, including flattened embedded structs.
func exactFields(raw []byte, t reflect.Type) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == reflect.TypeFor[json.RawMessage]() {
		return nil
	}
	switch t.Kind() {
	case reflect.Struct:
		allowed := map[string]reflect.Type{}
		var add func(reflect.Type)
		add = func(st reflect.Type) {
			for i := 0; i < st.NumField(); i++ {
				f := st.Field(i)
				if !f.IsExported() {
					continue
				}
				tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				if tag == "-" {
					continue
				}
				if f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct {
					add(f.Type)
					continue
				}
				if tag == "" {
					tag = f.Name
				}
				allowed[tag] = f.Type
			}
		}
		add(t)
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			return ErrInvalid
		}
		for name, value := range fields {
			ft, ok := allowed[name]
			if !ok || exactFields(value, ft) != nil {
				return ErrInvalid
			}
		}
	case reflect.Slice, reflect.Array:
		var values []json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			return ErrInvalid
		}
		for _, value := range values {
			if exactFields(value, t.Elem()) != nil {
				return ErrInvalid
			}
		}
	case reflect.Map:
		var values map[string]json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			return ErrInvalid
		}
		for _, value := range values {
			if exactFields(value, t.Elem()) != nil {
				return ErrInvalid
			}
		}
	}
	return nil
}

func ParseExpression(raw []byte) (Expression, error) {
	var out Expression
	if StrictJSON(raw, &out) != nil || out.Validate() != nil {
		return Expression{}, ErrInvalid
	}
	return out, nil
}

func CanonicalExpression(raw []byte) (string, error) {
	v, err := ParseExpression(raw)
	if err != nil {
		return "", err
	}
	canonical, err := json.Marshal(v)
	return string(canonical), err
}

func (e Expression) Validate() error {
	if e.Version != ExpressionVersion {
		return ErrInvalid
	}
	count := 0
	return e.Match.validate(0, &count)
}

func (c Condition) validate(depth int, count *int) error {
	*count++
	if depth > 16 || *count > 256 {
		return ErrInvalid
	}
	n := 0
	if c.AreaID != nil {
		n++
		a := c.AreaID
		if (a.Eq == nil) == (a.In == nil) {
			return ErrInvalid
		}
		if a.Eq != nil && !ValidID(*a.Eq) {
			return ErrInvalid
		}
		if a.In != nil {
			if len(a.In) == 0 {
				return ErrInvalid
			}
			seen := map[string]bool{}
			for _, id := range a.In {
				if !ValidID(id) || seen[id] {
					return ErrInvalid
				}
				seen[id] = true
			}
		}
	}
	if c.IsOverseas != nil {
		n++
	}
	if c.Labels != nil {
		n++
		l := c.Labels
		if (l.Any == nil) == (l.All == nil) {
			return ErrInvalid
		}
		values := l.Any
		if l.All != nil {
			values = l.All
		}
		normalized, err := NormalizeLabels(values)
		if err != nil || len(values) == 0 || len(normalized) != len(values) {
			return ErrInvalid
		}
		for _, value := range values {
			if strings.TrimSpace(value) != value {
				return ErrInvalid
			}
		}
	}
	for _, list := range [][]Condition{c.All, c.Any} {
		if list == nil {
			continue
		}
		n++
		if len(list) == 0 {
			return ErrInvalid
		}
		for _, child := range list {
			if child.validate(depth+1, count) != nil {
				return ErrInvalid
			}
		}
	}
	if n != 1 {
		return ErrInvalid
	}
	return nil
}

// Matches is valid only for a validated expression and context. / U-065.
func (e Expression) Matches(ctx Context) (bool, error) {
	if e.Validate() != nil || ctx.Validate() != nil {
		return false, ErrInvalid
	}
	return e.Match.matches(ctx), nil
}

func (c Condition) matches(ctx Context) bool {
	switch {
	case c.AreaID != nil:
		if c.AreaID.Eq != nil {
			return ctx.AreaID == *c.AreaID.Eq
		}
		return slices.Contains(c.AreaID.In, ctx.AreaID)
	case c.IsOverseas != nil:
		return ctx.IsOverseas == *c.IsOverseas
	case c.Labels != nil:
		if c.Labels.Any != nil {
			for _, label := range c.Labels.Any {
				if slices.Contains(ctx.Labels, label) {
					return true
				}
			}
			return false
		}
		for _, label := range c.Labels.All {
			if !slices.Contains(ctx.Labels, label) {
				return false
			}
		}
		return true
	case c.All != nil:
		for _, child := range c.All {
			if !child.matches(ctx) {
				return false
			}
		}
		return true
	default:
		for _, child := range c.Any {
			if child.matches(ctx) {
				return true
			}
		}
		return false
	}
}

// AreaIDs returns every explicit area reference, for transactional FK guards.
func (e Expression) AreaIDs() []string {
	seen := map[string]bool{}
	var visit func(Condition)
	visit = func(c Condition) {
		if c.AreaID != nil {
			if c.AreaID.Eq != nil {
				seen[*c.AreaID.Eq] = true
			}
			for _, id := range c.AreaID.In {
				seen[id] = true
			}
		}
		for _, child := range c.All {
			visit(child)
		}
		for _, child := range c.Any {
			visit(child)
		}
	}
	visit(e.Match)
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.SortFunc(out, compareID)
	return out
}

func BuiltinOverseas() Expression {
	v := true
	return Expression{Version: ExpressionVersion, Match: Condition{IsOverseas: &v}}
}

func compareID(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}
