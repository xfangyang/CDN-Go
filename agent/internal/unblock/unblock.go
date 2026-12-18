// Package unblock lifts bans early on an UNBLOCK_IP or UNBLOCK_SITE node task: the node forgets
// the ban of each listed client and, where the kernel set is in use, the kernel does too. The
// master lists the addresses; a site is unblocked by naming all its banned clients. / M7-07
package unblock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
)

// Task types, as the master sends them.
const (
	IP   = "UNBLOCK_IP"
	Site = "UNBLOCK_SITE"
)

// MaxAddresses bounds one task so a payload stays small.
const MaxAddresses = 1000

// Payload is what one node receives. SiteID is the site the bans belong to.
type Payload struct {
	SiteID uint64   `json:"site_id"`
	IPs    []string `json:"ips"`
}

// Decode checks the payload of a task of the given type.
func Decode(kind string, raw []byte) (Payload, error) {
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("UNBLOCK_PAYLOAD_INVALID")
	}
	if p.SiteID == 0 || len(p.IPs) == 0 || len(p.IPs) > MaxAddresses || (kind != IP && kind != Site) {
		return p, fmt.Errorf("UNBLOCK_PAYLOAD_INVALID")
	}
	for _, text := range p.IPs {
		if addr, err := netip.ParseAddr(text); err != nil || addr.Zone() != "" {
			return p, fmt.Errorf("UNBLOCK_PAYLOAD_INVALID")
		}
	}
	return p, nil
}

// Network is the address a ban covers in the kernel set: the IPv4 address, or the /64 of an IPv6
// client (the same rule the node's firewall uses when it bans).
func Network(ip string) (string, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return "", err
	}
	if addr.Is4() || addr.Is4In6() {
		return addr.Unmap().String(), nil
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return "", err
	}
	return prefix.String(), nil
}

// Node is the node's own firewall table (the local control socket).
type Node interface {
	Unban(ctx context.Context, site, ip string) error
}

// Kernel is the kernel set; nil on a host without it.
type Kernel interface {
	Remove(ctx context.Context, network string) error
}

// Apply lifts every listed ban. It keeps going after a failure and reports all of them, so a
// task that is retried does the rest; lifting a ban that is gone is not an error.
func Apply(ctx context.Context, node Node, kernel Kernel, p Payload) error {
	var failures []error
	site := fmt.Sprint(p.SiteID)
	for _, ip := range p.IPs {
		if err := node.Unban(ctx, site, ip); err != nil {
			failures = append(failures, err)
			continue
		}
		if kernel == nil {
			continue
		}
		network, err := Network(ip)
		if err == nil {
			err = kernel.Remove(ctx, network)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
