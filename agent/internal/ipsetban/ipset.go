// Package ipsetban carries bans out in the kernel: with the IPSET way of blocking (防火墙配置),
// a banned client's packets are dropped by iptables before OpenResty sees them. The Agent keeps
// two kinds of sets: cdn_ban (timed, filled from the bans the node queues) and cdn_black (the
// global blacklist, replaced whole when it changes). IPv6 uses the *6 twins.
// / M7-04, §9.12
package ipsetban

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"strings"
)

// Capability is what the node reports when it can do this; the master refuses to publish a
// kernel block mode to a node without it.
const Capability = "ipset-ban-v1"

const (
	banSet     = "cdn_ban"
	blackSet   = "cdn_black"
	maxElems   = 1_000_000
	maxTimeout = 2_592_000
)

// Runner runs a command, giving it standard input. Tests replace it.
type Runner interface {
	Run(ctx context.Context, stdin string, name string, args ...string) ([]byte, error)
}

// ExecRunner runs real commands; arguments are passed directly, never through a shell.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, stdin string, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		command.Stdin = strings.NewReader(stdin)
	}
	var out bytes.Buffer
	command.Stdout, command.Stderr = &out, &out
	err := command.Run()
	return out.Bytes(), err
}

// Available says whether the node can use kernel sets: running as root with ipset and iptables installed.
func Available(euid int, lookPath func(string) (string, error)) bool {
	if euid != 0 {
		return false
	}
	for _, name := range []string{"ipset", "iptables"} {
		if _, err := lookPath(name); err != nil {
			return false
		}
	}
	return true
}

// Manager controls the sets and the rules that use them.
type Manager struct {
	Runner Runner
	// IPv6 turns on the ip6tables twins; it needs ip6tables.
	IPv6 bool
}

func (m *Manager) run(ctx context.Context, stdin, name string, args ...string) error {
	if _, err := m.Runner.Run(ctx, stdin, name, args...); err != nil {
		// The output of the tools is not passed on: it can hold addresses.
		return fmt.Errorf("IPSET_COMMAND_FAILED: %s", name)
	}
	return nil
}

func family(v6 bool) (suffix, fam, tables string) {
	if v6 {
		return "6", "inet6", "ip6tables"
	}
	return "", "inet", "iptables"
}

// Ensure creates the sets and puts the DROP rules first in INPUT. It is safe to repeat.
func (m *Manager) Ensure(ctx context.Context) error {
	for _, v6 := range m.families() {
		suffix, fam, tables := family(v6)
		if err := m.run(ctx, "", "ipset", "create", "-exist", banSet+suffix, "hash:net", "family", fam, "timeout", "0", "maxelem", fmt.Sprint(maxElems)); err != nil {
			return err
		}
		if err := m.run(ctx, "", "ipset", "create", "-exist", blackSet+suffix, "hash:net", "family", fam, "maxelem", fmt.Sprint(maxElems)); err != nil {
			return err
		}
		for _, set := range []string{banSet + suffix, blackSet + suffix} {
			rule := []string{"INPUT", "-m", "set", "--match-set", set, "src", "-j", "DROP"}
			if err := m.run(ctx, "", tables, append([]string{"-C"}, rule...)...); err != nil {
				if err = m.run(ctx, "", tables, append([]string{"-I"}, rule...)...); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (m *Manager) families() []bool {
	if m.IPv6 {
		return []bool{false, true}
	}
	return []bool{false}
}

// Ban is one client (an address, or the /64 of an IPv6 client) and how long it stays banned.
type Ban struct {
	Network string
	Seconds int
}

// normalize returns the canonical prefix and whether it is IPv6; anything else is refused.
func normalize(text string) (prefix netip.Prefix, err error) {
	if strings.Contains(text, "/") {
		prefix, err = netip.ParsePrefix(text)
	} else {
		var addr netip.Addr
		if addr, err = netip.ParseAddr(text); err == nil {
			prefix, err = addr.Prefix(addr.BitLen())
		}
	}
	if err != nil || !prefix.IsValid() || prefix.Addr().Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("IPSET_ADDRESS_INVALID")
	}
	return prefix.Masked(), nil
}

// AddBans puts the bans into the timed sets, in one restore call per family.
func (m *Manager) AddBans(ctx context.Context, bans []Ban) error {
	lines := map[bool]*strings.Builder{false: {}, true: {}}
	for _, ban := range bans {
		prefix, err := normalize(ban.Network)
		if err != nil || ban.Seconds < 1 || ban.Seconds > maxTimeout {
			continue // one bad entry never blocks the others
		}
		v6 := prefix.Addr().Is6() && !prefix.Addr().Is4In6()
		if v6 && !m.IPv6 {
			continue
		}
		suffix, _, _ := family(v6)
		fmt.Fprintf(lines[v6], "add %s%s %s timeout %d\n", banSet, suffix, prefix, ban.Seconds)
	}
	for _, v6 := range m.families() {
		if lines[v6].Len() == 0 {
			continue
		}
		if err := m.run(ctx, lines[v6].String(), "ipset", "restore", "-exist"); err != nil {
			return err
		}
	}
	return nil
}

// Remove lifts one ban early (an unblock task).
func (m *Manager) Remove(ctx context.Context, network string) error {
	prefix, err := normalize(network)
	if err != nil {
		return err
	}
	v6 := prefix.Addr().Is6()
	if v6 && !m.IPv6 {
		return nil
	}
	suffix, _, _ := family(v6)
	// `-exist` makes deleting an entry that already timed out succeed.
	err = m.run(ctx, "", "ipset", "del", "-exist", banSet+suffix, prefix.String())
	// The sets only exist once kernel bans have been switched on; without
	// them there is nothing to lift.
	if err != nil && m.run(ctx, "", "ipset", "list", "-n", banSet+suffix) != nil {
		return nil
	}
	return err
}

// ReplaceBlacklist makes cdn_black hold exactly `entries`, switching in a fresh set at once so
// there is no moment without the list.
func (m *Manager) ReplaceBlacklist(ctx context.Context, entries []string) error {
	lines := map[bool]*strings.Builder{false: {}, true: {}}
	for _, entry := range entries {
		prefix, err := normalize(entry)
		if err != nil {
			continue
		}
		v6 := prefix.Addr().Is6() && !prefix.Addr().Is4In6()
		if v6 && !m.IPv6 {
			continue
		}
		suffix, _, _ := family(v6)
		fmt.Fprintf(lines[v6], "add %s%s_new %s\n", blackSet, suffix, prefix)
	}
	for _, v6 := range m.families() {
		suffix, fam, _ := family(v6)
		fresh := blackSet + suffix + "_new"
		if err := m.run(ctx, "", "ipset", "create", "-exist", fresh, "hash:net", "family", fam, "maxelem", fmt.Sprint(maxElems)); err != nil {
			return err
		}
		if err := m.run(ctx, "", "ipset", "flush", fresh); err != nil {
			return err
		}
		if lines[v6].Len() > 0 {
			if err := m.run(ctx, lines[v6].String(), "ipset", "restore", "-exist"); err != nil {
				return err
			}
		}
		if err := m.run(ctx, "", "ipset", "swap", fresh, blackSet+suffix); err != nil {
			return err
		}
		if err := m.run(ctx, "", "ipset", "destroy", fresh); err != nil {
			return err
		}
	}
	return nil
}

// HasIPv6Tables says whether ip6tables is installed, so the IPv6 sets can be used.
func HasIPv6Tables(lookPath func(string) (string, error)) bool {
	_, err := lookPath("ip6tables")
	return err == nil
}
