// Package firewallsetting is the 防火墙配置 (§9.12 全局 CC 配置): the schema the admin
// edits at global, area and node level (category FIREWALL_CC) and the resolved values a
// node's Lua enforces. Master and Agent share the strict validation. / R-CFG-01, R-CC-02
package firewallsetting

import (
	"bufio"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"

	"cdn-go/pkg/configvalue"
)

var ErrInvalid = errors.New("FIREWALL_SETTING_INVALID")

// Capability is reported by nodes that enforce the firewall section. A bundle carries the
// section only when an operator configured it, so older nodes keep working until then.
const Capability = "firewall-cc-v1"

// IPSetCapability is needed when bans are enforced in the kernel (block mode IPSET or the
// automatic switch). The Agent reports it only when it can manage the ipset. / R-CC-07
const IPSetCapability = "ipset-ban-v1"

const (
	BlockPage  = "PAGE"
	BlockDrop  = "DROP"
	BlockIPSet = "IPSET"

	// MaxListEntries bounds each IP list; MaxListBytes bounds its text.
	MaxListEntries = 10000
	MaxListBytes   = 1 << 20
)

// ParseList reads a 一行一个 list: blank lines and `#` comments are skipped, every other line is
// an IP address or a CIDR range. Addresses are returned in canonical form, once each.
func ParseList(text string) ([]string, error) {
	if len(text) > MaxListBytes {
		return nil, ErrInvalid
	}
	out := []string{}
	seen := map[string]bool{}
	scanner := bufio.NewScanner(strings.NewReader(text))
	scanner.Buffer(make([]byte, 0, 4096), MaxListBytes)
	for scanner.Scan() {
		line := scanner.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var entry string
		if strings.Contains(line, "/") {
			prefix, err := netip.ParsePrefix(line)
			if err != nil {
				return nil, ErrInvalid
			}
			entry = prefix.Masked().String()
		} else {
			addr, err := netip.ParseAddr(line)
			if err != nil || addr.Zone() != "" {
				return nil, ErrInvalid
			}
			entry = addr.Unmap().String()
		}
		if !seen[entry] {
			seen[entry] = true
			out = append(out, entry)
		}
		if len(out) > MaxListEntries {
			return nil, ErrInvalid
		}
	}
	if scanner.Err() != nil {
		return nil, ErrInvalid
	}
	return out, nil
}

func list(raw json.RawMessage) error {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return ErrInvalid
	}
	_, err := ParseList(text)
	return err
}

func integer(path string, min, max, def int64) configvalue.Field {
	return configvalue.Field{Path: path, Kind: "integer", Min: min, Max: max, Default: configvalue.Raw(def)}
}

// Fields supplies validation, defaults and UI metadata from one definition.
var Fields = configvalue.Schema{
	{Path: "enabled", Kind: "boolean", Default: configvalue.Raw(true)},
	integer("ban_seconds", 1, 2_592_000, 360),
	integer("whitelist_seconds", 600, 604_800, 21_600),
	{Path: "block_mode", Kind: "enum", Default: configvalue.Raw(BlockPage), Choices: []string{BlockPage, BlockDrop, BlockIPSet}},
	integer("auto_ipset_threshold", 0, 1_000_000, 0),
	{Path: "global_whitelist", Kind: "string", Default: configvalue.Raw(""), Max: MaxListBytes, Validate: list},
	{Path: "global_blacklist", Kind: "string", Default: configvalue.Raw(""), Max: MaxListBytes, Validate: list},
	integer("tls_handshake_limit", 0, 100_000, 0),
}

// CC is the resolved firewall configuration a node enforces. Lists are parsed; a zero
// AutoIPSetThreshold or TLSHandshakeLimit means the feature is off.
type CC struct {
	Enabled            bool     `json:"enabled"`
	BanSeconds         int      `json:"ban_seconds"`
	WhitelistSeconds   int      `json:"whitelist_seconds"`
	BlockMode          string   `json:"block_mode"`
	AutoIPSetThreshold int      `json:"auto_ipset_threshold"`
	Whitelist          []string `json:"whitelist"`
	Blacklist          []string `json:"blacklist"`
	TLSHandshakeLimit  int      `json:"tls_handshake_limit"`
}

// Resolve merges layers (global, area, node) over the defaults. / R-CFG-01
func Resolve(layers ...map[string]json.RawMessage) (CC, error) {
	values, _, err := Fields.Resolve(layers...)
	if err != nil {
		return CC{}, ErrInvalid
	}
	flat, err := Fields.Flatten(values)
	if err != nil {
		return CC{}, ErrInvalid
	}
	number := func(key string) int { n, _ := configvalue.Number(flat[key], 0, 1<<40); return int(n) }
	var out CC
	out.Enabled = string(flat["enabled"]) == "true"
	out.BanSeconds, out.WhitelistSeconds = number("ban_seconds"), number("whitelist_seconds")
	out.AutoIPSetThreshold, out.TLSHandshakeLimit = number("auto_ipset_threshold"), number("tls_handshake_limit")
	_ = json.Unmarshal(flat["block_mode"], &out.BlockMode)
	var whitelist, blacklist string
	_ = json.Unmarshal(flat["global_whitelist"], &whitelist)
	_ = json.Unmarshal(flat["global_blacklist"], &blacklist)
	if out.Whitelist, err = ParseList(whitelist); err != nil {
		return CC{}, err
	}
	if out.Blacklist, err = ParseList(blacklist); err != nil {
		return CC{}, err
	}
	return out, nil
}

// Validate checks a resolved value, as a node receives it. Parsed lists must already be canonical.
func (c CC) Validate() error {
	if c.BanSeconds < 1 || c.BanSeconds > 2_592_000 || c.WhitelistSeconds < 600 || c.WhitelistSeconds > 604_800 ||
		(c.BlockMode != BlockPage && c.BlockMode != BlockDrop && c.BlockMode != BlockIPSet) ||
		c.AutoIPSetThreshold < 0 || c.AutoIPSetThreshold > 1_000_000 || c.TLSHandshakeLimit < 0 || c.TLSHandshakeLimit > 100_000 ||
		c.Whitelist == nil || c.Blacklist == nil {
		return ErrInvalid
	}
	for _, entries := range [][]string{c.Whitelist, c.Blacklist} {
		if len(entries) > MaxListEntries {
			return ErrInvalid
		}
		canonical, err := ParseList(strings.Join(entries, "\n"))
		if err != nil || len(canonical) != len(entries) {
			return ErrInvalid
		}
		for i := range entries {
			if canonical[i] != entries[i] {
				return ErrInvalid
			}
		}
	}
	return nil
}

// NeedsIPSet reports whether the node must enforce bans in the kernel.
func (c CC) NeedsIPSet() bool { return c.BlockMode == BlockIPSet || c.AutoIPSetThreshold > 0 }
