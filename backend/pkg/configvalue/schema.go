// Package configvalue implements strict, presence-aware configuration leaves. / R-CFG-01.
package configvalue

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
)

var ErrInvalid = errors.New("CONFIG_VALUE_INVALID")
var integer = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

type Field struct {
	Path     string                      `json:"path"`
	Kind     string                      `json:"kind"`
	Default  json.RawMessage             `json:"default"`
	Min      int64                       `json:"min,omitempty"`
	Max      int64                       `json:"max,omitempty"`
	Step     int64                       `json:"step,omitempty"`
	Choices  []string                    `json:"choices,omitempty"`
	Validate func(json.RawMessage) error `json:"-"`
}
type Schema []Field

func Raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
func Number(b json.RawMessage, min, max int64) (int64, error) {
	if !integer.Match(b) {
		return 0, ErrInvalid
	}
	n, e := strconv.ParseInt(string(b), 10, 64)
	if e != nil || n < min || n > max {
		return 0, ErrInvalid
	}
	return n, nil
}
func Object(raw []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	token, e := d.Token()
	if e != nil || token != json.Delim('{') {
		return nil, ErrInvalid
	}
	out := map[string]json.RawMessage{}
	for d.More() {
		token, e = d.Token()
		if e != nil {
			return nil, ErrInvalid
		}
		key, ok := token.(string)
		if !ok {
			return nil, ErrInvalid
		}
		if _, ok = out[key]; ok {
			return nil, ErrInvalid
		}
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return nil, ErrInvalid
		}
		out[key] = v
	}
	if _, e = d.Token(); e != nil {
		return nil, ErrInvalid
	}
	var more any
	if d.Decode(&more) != io.EOF {
		return nil, ErrInvalid
	}
	return out, nil
}
func (f Field) Check(b json.RawMessage) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) || !json.Valid(b) {
		return ErrInvalid
	}
	switch f.Kind {
	case "integer":
		n, e := Number(b, f.Min, f.Max)
		if e != nil || (f.Step > 0 && n%f.Step != 0) {
			return ErrInvalid
		}
	case "boolean":
		if string(b) != "true" && string(b) != "false" {
			return ErrInvalid
		}
	case "string", "enum", "html":
		var s string
		if json.Unmarshal(b, &s) != nil || (f.Max > 0 && int64(len(s)) > f.Max) {
			return ErrInvalid
		}
		if f.Kind == "enum" && !contains(f.Choices, s) {
			return ErrInvalid
		}
	case "enum_array":
		var a []string
		if json.Unmarshal(b, &a) != nil || a == nil || len(a) == 0 {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for _, s := range a {
			if !contains(f.Choices, s) || seen[s] {
				return ErrInvalid
			}
			seen[s] = true
		}
	case "worker":
		if string(b) != `"auto"` {
			if _, e := Number(b, 1, 1024); e != nil {
				return e
			}
		}
	case "ports", "ranges": // Validation is provided by the resource contract.
	default:
		return ErrInvalid
	}
	if f.Validate != nil {
		return f.Validate(b)
	}
	return nil
}
func contains(a []string, s string) bool {
	for _, v := range a {
		if v == s {
			return true
		}
	}
	return false
}
func (s Schema) fields() map[string]Field {
	r := map[string]Field{}
	for _, f := range s {
		r[f.Path] = f
	}
	return r
}

// Flatten accepts only known objects/leaves and rejects duplicate nested keys. / R-CFG-01.
func (s Schema) Flatten(layer map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	fields := s.fields()
	out := map[string]json.RawMessage{}
	var walk func(string, map[string]json.RawMessage) error
	walk = func(prefix string, obj map[string]json.RawMessage) error {
		for k, v := range obj {
			if strings.Contains(k, ".") {
				return ErrInvalid
			}
			key := prefix + k
			if f, ok := fields[key]; ok {
				if f.Check(v) != nil {
					return ErrInvalid
				}
				out[key] = bytes.Clone(v)
				continue
			}
			known := false
			for p := range fields {
				if strings.HasPrefix(p, key+".") {
					known = true
					break
				}
			}
			if !known {
				return ErrInvalid
			}
			child, e := Object(v)
			if e != nil {
				return e
			}
			if e = walk(key+".", child); e != nil {
				return e
			}
		}
		return nil
	}
	if e := walk("", layer); e != nil {
		return nil, e
	}
	return out, nil
}
func Expand(flat map[string]json.RawMessage) map[string]json.RawMessage {
	root := map[string]any{}
	for k, v := range flat {
		parts := strings.Split(k, ".")
		obj := root
		for _, p := range parts[:len(parts)-1] {
			child, ok := obj[p].(map[string]any)
			if !ok {
				child = map[string]any{}
				obj[p] = child
			}
			obj = child
		}
		obj[parts[len(parts)-1]] = v
	}
	raw, _ := json.Marshal(root)
	out := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &out)
	return out
}
func (s Schema) Resolve(layers ...map[string]json.RawMessage) (map[string]json.RawMessage, map[string]int, error) {
	flat := map[string]json.RawMessage{}
	sources := map[string]int{}
	for _, f := range s {
		flat[f.Path] = bytes.Clone(f.Default)
		sources[f.Path] = -1
	}
	for i, layer := range layers {
		v, e := s.Flatten(layer)
		if e != nil {
			return nil, nil, e
		}
		for k, b := range v {
			flat[k] = b
			sources[k] = i
		}
	}
	return Expand(flat), sources, nil
}

// Patch replaces supplied leaves and removes explicitly named leaves; arrays are atomic. / R-CFG-01.
func (s Schema) Patch(current, values map[string]json.RawMessage, remove []string) (map[string]json.RawMessage, error) {
	flat, e := s.Flatten(current)
	if e != nil {
		return nil, e
	}
	next, e := s.Flatten(values)
	if e != nil {
		return nil, e
	}
	fields := s.fields()
	seen := map[string]bool{}
	for _, k := range remove {
		if _, ok := fields[k]; !ok || seen[k] {
			return nil, ErrInvalid
		}
		if _, ok := next[k]; ok {
			return nil, ErrInvalid
		}
		seen[k] = true
		delete(flat, k)
	}
	for k, v := range next {
		flat[k] = v
	}
	return Expand(flat), nil
}
