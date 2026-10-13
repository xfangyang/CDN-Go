package licenseproto

import (
	"bytes"
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"unicode/utf8"
)

// CanonicalGrant 解析后按协议重新编码；不会更改数组顺序或 Unicode。 / CanonicalGrant preserves array order and Unicode code points.
func CanonicalGrant(raw []byte) ([]byte, error) {
	g, err := DecodeGrant(raw)
	if err != nil {
		return nil, err
	}
	return g.Canonical()
}

// Canonical 输出排序键、无空白的 v1 JSON。 / Canonical emits sorted keys without insignificant whitespace.
func (g Grant) Canonical() ([]byte, error) {
	if err := g.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(g)
	if err != nil || len(raw) > MaxDocumentBytes {
		return nil, ErrInvalid
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, ErrInvalid
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out bytes.Buffer
	out.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			out.WriteByte(',')
		}
		// All field names are fixed ASCII identifiers. / 字段名是固定 ASCII 标识。
		out.WriteString(`"` + key + `":`)
		out.Write(fields[key])
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func strictObject(raw []byte, required []string) (map[string]json.RawMessage, error) {
	if len(raw) > MaxDocumentBytes || !utf8.Valid(raw) || !json.Valid(raw) || !validSurrogates(raw) {
		return nil, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := strictValue(d, 0); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, ErrInvalid
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != len(required) {
		return nil, ErrInvalid
	}
	for _, key := range required {
		if _, ok := fields[key]; !ok {
			return nil, ErrInvalid
		}
	}
	return fields, nil
}

func strictValue(d *json.Decoder, depth int) error {
	if depth > 4 {
		return ErrInvalid
	}
	token, err := d.Token()
	if err != nil {
		return ErrInvalid
	}
	switch value := token.(type) {
	case string:
		return nil
	case json.Number:
		if !decimalPattern.MatchString(string(value)) {
			return ErrInvalid
		}
		return nil
	case json.Delim:
		if value != '{' && value != '[' {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for d.More() {
			if value == '{' {
				key, err := d.Token()
				if err != nil {
					return ErrInvalid
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return ErrInvalid
				}
				seen[name] = true
			}
			if err := strictValue(d, depth+1); err != nil {
				return err
			}
		}
		_, err := d.Token()
		if err != nil {
			return ErrInvalid
		}
		return nil
	default: // No v1 field accepts null or booleans. / v1 无 null 或布尔字段。
		return ErrInvalid
	}
}

// encoding/json replaces unpaired surrogates; reject them before decoding. / 拒绝静默替换孤立代理项。
func validSurrogates(raw []byte) bool {
	inString := false
	for i := 0; i < len(raw); i++ {
		if raw[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		n, err := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if n >= 0xdc00 && n <= 0xdfff {
			return false
		}
		if n < 0xd800 || n > 0xdbff {
			continue
		}
		if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
			return false
		}
		low, err := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
		if err != nil || low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}
