package configbundle

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
)

const MaxCompressedBytes = 64 << 20
const MaxJSONBytes = 256 << 20

func SHA256(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func ValidSHA(s string) bool {
	raw, e := hex.DecodeString(s)
	return e == nil && len(raw) == sha256.Size && hex.EncodeToString(raw) == s
}
func sectionDigests(b Bundle) (map[string]string, error) {
	sections := map[string]any{"node": b.Node, "nginx": b.Nginx, "firewall": b.Firewall, "error_pages": b.ErrorPages, "sites": b.Sites, "streams": b.Streams, "certificates": b.Certificates, "cc": b.CC, "acl": b.ACL, "waf_libraries": b.WAFLibraries, "l2": b.L2, "keys": b.Keys}
	result := map[string]string{}
	for name, v := range sections {
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		result[name] = SHA256(raw)
	}
	return result, nil
}

// Only the newly typed nested Nginx dictionary object needs normalization here.
// Keep opaque future domains closed; do not reinterpret arbitrary policy JSON. / U-043。
func canonicalNginx(b Bundle) (Bundle, error) {
	if raw, ok := b.Nginx["lua_shared_dicts"]; ok {
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return b, ErrInvalid
		}
		normalized, err := json.Marshal(values)
		if err != nil {
			return b, err
		}
		b.Nginx = maps.Clone(b.Nginx)
		b.Nginx["lua_shared_dicts"] = normalized
	}
	// Schema 2 canonicalizes only validated typed policies. Historical schema 1
	// remains byte-identical and never accepts a nonempty future collection.
	if b.SchemaVersion == L2SchemaVersion {
		b.Sites = append([]json.RawMessage{}, b.Sites...)
		for i, raw := range b.Sites {
			policy, err := ParseV2Site(raw)
			if err != nil {
				return b, err
			}
			normalized, err := json.Marshal(policy)
			if err != nil {
				return b, err
			}
			b.Sites[i] = normalized
		}
		b.Certificates = append([]json.RawMessage{}, b.Certificates...)
		for i, raw := range b.Certificates {
			certificate, err := ParseCertificate(raw)
			if err != nil {
				return b, err
			}
			normalized, err := json.Marshal(certificate)
			if err != nil {
				return b, err
			}
			b.Certificates[i] = normalized
		}
		b.Streams = append([]json.RawMessage{}, b.Streams...)
		for i, raw := range b.Streams {
			stream, err := ParseV2Stream(raw)
			if err != nil {
				return b, err
			}
			normalized, err := json.Marshal(stream)
			if err != nil {
				return b, err
			}
			b.Streams[i] = normalized
		}
	}
	return b, nil
}

// Encode is deterministic: fixed struct ordering, sorted map keys, zero gzip timestamp and no host file name.
func Encode(b Bundle) ([]byte, error) {
	if e := b.Validate(); e != nil {
		return nil, e
	}
	var e error
	b, e = canonicalNginx(b)
	if e != nil {
		return nil, e
	}
	b.Digests, e = sectionDigests(b)
	if e != nil {
		return nil, e
	}
	raw, e := json.Marshal(b)
	if e != nil || len(raw) > MaxJSONBytes {
		return nil, ErrInvalid
	}
	defer clear(raw)
	var out bytes.Buffer
	w, e := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	if e != nil {
		return nil, e
	}
	if _, e = w.Write(raw); e != nil {
		return nil, e
	}
	if e = w.Close(); e != nil {
		return nil, e
	}
	if out.Len() > MaxCompressedBytes {
		return nil, ErrInvalid
	}
	return out.Bytes(), nil
}

// Decode rejects trailing/concatenated streams, expansion bombs, unknown/duplicate fields and noncanonical JSON.
func Decode(compressed []byte) (b Bundle, err error) {
	if len(compressed) == 0 || len(compressed) > MaxCompressedBytes {
		return b, ErrInvalid
	}
	in := bytes.NewReader(compressed)
	r, e := gzip.NewReader(in)
	if e != nil {
		return b, ErrInvalid
	}
	r.Multistream(false)
	raw, e := io.ReadAll(io.LimitReader(r, MaxJSONBytes+1))
	closeErr := r.Close()
	defer clear(raw)
	if e != nil || closeErr != nil || len(raw) > MaxJSONBytes || in.Len() != 0 {
		return b, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&b) != nil || b.Validate() != nil {
		return Bundle{}, ErrInvalid
	}
	normalized, e := canonicalNginx(b)
	if e != nil {
		return b, ErrInvalid
	}
	canonical, e := json.Marshal(normalized)
	if e != nil || !bytes.Equal(canonical, raw) {
		return Bundle{}, ErrInvalid
	}
	expected, e := sectionDigests(b)
	if e != nil || !maps.Equal(expected, b.Digests) {
		return Bundle{}, ErrInvalid
	}
	return b, nil
}
