package l2policy

import (
	"crypto/sha256"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type Member struct {
	NodeID    string      `json:"node_id"`
	Weight    int         `json:"weight"`
	Condition *Expression `json:"condition,omitempty"`
}
type Candidate struct {
	NodeID string `json:"node_id"`
	Weight int    `json:"weight"`
}

// ValidateMembers rejects conflicting weights even in disjoint conditions: later
// metadata edits cannot turn a previously accepted snapshot into an ambiguity.
func ValidateMembers(members []Member) error {
	seen := map[string]int{}
	for _, member := range members {
		if !ValidID(member.NodeID) || member.Weight < 1 || member.Weight > 100 {
			return ErrInvalid
		}
		if member.Condition != nil && member.Condition.Validate() != nil {
			return ErrInvalid
		}
		if prior, ok := seen[member.NodeID]; ok && prior != member.Weight {
			return ErrInvalid
		}
		seen[member.NodeID] = member.Weight
	}
	return nil
}

// Candidates chooses the condition pool before any eligibility/health filtering.
// Its callers must not retry with unconditional members when this pool is down.
// The result is deduplicated and numerically ID-sorted. / U-065, R-L2-01.
func Candidates(members []Member, ctx Context) ([]Candidate, error) {
	if members == nil || ValidateMembers(members) != nil || ctx.Validate() != nil {
		return nil, ErrInvalid
	}
	conditional := map[string]int{}
	unconditional := map[string]int{}
	for _, member := range members {
		if member.Condition == nil {
			unconditional[member.NodeID] = member.Weight
			continue
		}
		matches, err := member.Condition.Matches(ctx)
		if err != nil {
			return nil, err
		}
		if matches {
			conditional[member.NodeID] = member.Weight
		}
	}
	pool := unconditional
	if len(conditional) > 0 {
		pool = conditional
	}
	out := make([]Candidate, 0, len(pool))
	for id, weight := range pool {
		out = append(out, Candidate{NodeID: id, Weight: weight})
	}
	slices.SortFunc(out, func(a, b Candidate) int { return compareID(a.NodeID, b.NodeID) })
	return out, nil
}

// HealthyCandidates filters a pool that has already been chosen by Candidates.
// Missing health is deliberately unavailable; it never falls through to a pool.
func HealthyCandidates(pool []Candidate, available map[string]bool) []Candidate {
	out := make([]Candidate, 0, len(pool))
	for _, candidate := range pool {
		if available[candidate.NodeID] {
			out = append(out, candidate)
		}
	}
	return out
}

func sortedCandidates(candidates []Candidate) ([]Candidate, uint64, error) {
	out := slices.Clone(candidates)
	slices.SortFunc(out, func(a, b Candidate) int { return compareID(a.NodeID, b.NodeID) })
	var total uint64
	for i, candidate := range out {
		if !ValidID(candidate.NodeID) || candidate.Weight < 1 || candidate.Weight > 100 || (i > 0 && out[i-1].NodeID == candidate.NodeID) {
			return nil, 0, ErrInvalid
		}
		total += uint64(candidate.Weight)
		if total > 1<<52 {
			return nil, 0, ErrInvalid
		}
	}
	if total == 0 {
		return nil, 0, ErrInvalid
	}
	return out, total, nil
}

// CanonicalHost removes a request Host port, lowercases DNS and removes one final
// dot. It does not decode IDNA; persisted site hosts already use ASCII/Punycode.
func CanonicalHost(host string) (string, error) {
	if host == "" || strings.TrimSpace(host) != host || strings.ContainsAny(host, "\r\n\t/\\?#@") {
		return "", ErrInvalid
	}
	if strings.Contains(host, ":") {
		h, p, err := net.SplitHostPort(host)
		if err != nil {
			return "", ErrInvalid
		}
		port, err := strconv.Atoi(p)
		if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != p {
			return "", ErrInvalid
		}
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" || len(host) > 253 {
		return "", ErrInvalid
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() == nil {
			return "", ErrInvalid
		}
		return ip.String(), nil
	}
	for _, part := range strings.Split(host, ".") {
		if part == "" || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return "", ErrInvalid
		}
		for _, c := range part {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return "", ErrInvalid
			}
		}
	}
	return host, nil
}

// URLIdentity is an unambiguous length-prefixed original request identity. Raw
// path/query bytes remain unchanged, independently of any cache IgnoreQuery.
// Exact format: len:scheme len:host len:decimal-port len:raw-uri, concatenated.
func URLIdentity(scheme, host string, port int, rawURI string) (string, error) {
	if (scheme != "http" && scheme != "https") || port < 1 || port > 65535 || rawURI == "" || rawURI[0] != '/' || strings.ContainsAny(rawURI, "\r\n\x00#") {
		return "", ErrInvalid
	}
	u, err := url.ParseRequestURI(rawURI)
	if err != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" {
		return "", ErrInvalid
	}
	host, err = CanonicalHost(host)
	if err != nil {
		return "", err
	}
	var key strings.Builder
	for _, value := range []string{scheme, host, strconv.Itoa(port), rawURI} {
		key.WriteString(strconv.Itoa(len(value)))
		key.WriteByte(':')
		key.WriteString(value)
	}
	return key.String(), nil
}

// Hash52 uses the first 13 hex digits (52 bits) of SHA-256, exactly representable
// in LuaJIT doubles. The weighted modulo selects from numerically sorted IDs.
func Hash52(key string) uint64 {
	sum := sha256.Sum256([]byte(key))
	v := uint64(0)
	for _, part := range sum[:6] {
		v = v<<8 | uint64(part)
	}
	v = v<<4 | uint64(sum[6]>>4)
	return v
}

func selectWeighted(candidates []Candidate, position uint64) (Candidate, error) {
	pool, total, err := sortedCandidates(candidates)
	if err != nil {
		return Candidate{}, err
	}
	position %= total
	for _, candidate := range pool {
		if position < uint64(candidate.Weight) {
			return candidate, nil
		}
		position -= uint64(candidate.Weight)
	}
	return Candidate{}, ErrInvalid
}

func SelectURLHash(candidates []Candidate, key string) (Candidate, error) {
	if key == "" {
		return Candidate{}, ErrInvalid
	}
	return selectWeighted(candidates, Hash52(key))
}

// SelectRoundRobin takes the zero-based, shared counter, never a per-worker seed.
func SelectRoundRobin(candidates []Candidate, counter uint64) (Candidate, error) {
	return selectWeighted(candidates, counter)
}
