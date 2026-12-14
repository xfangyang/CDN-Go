package biz

import "strings"

// MaxSiteBatchLines caps one 批量添加 request. / §9.9, M6-02
const MaxSiteBatchLines = 100

// SiteBatchLine is one parsed "domain=a.com,b.com|ip=192.0.2.1[:80],..." line.
// Err is set when the line itself is unreadable; values are checked again by Create.
type SiteBatchLine struct {
	Line    uint32
	Domains []string
	Origins []string
	Err     error
}

func splitList(v string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// ParseSiteBatch reads one site per line; blank lines and "#" comments are skipped.
func ParseSiteBatch(text string) ([]SiteBatchLine, error) {
	var out []SiteBatchLine
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		item := SiteBatchLine{Line: uint32(i + 1)}
		for _, field := range strings.Split(line, "|") {
			key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
			switch {
			case !ok:
				item.Err = SiteError("INVALID_BATCH")
			case strings.EqualFold(strings.TrimSpace(key), "domain") && item.Domains == nil:
				item.Domains = splitList(value)
			case strings.EqualFold(strings.TrimSpace(key), "ip") && item.Origins == nil:
				item.Origins = splitList(value)
			default:
				item.Err = SiteError("INVALID_BATCH")
			}
		}
		if len(item.Domains) == 0 || len(item.Origins) == 0 {
			item.Err = SiteError("INVALID_BATCH")
		}
		out = append(out, item)
	}
	if len(out) == 0 || len(out) > MaxSiteBatchLines {
		return nil, SiteError("INVALID_BATCH")
	}
	return out, nil
}
