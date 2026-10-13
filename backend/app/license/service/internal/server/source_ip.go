package server

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type SourceIPPolicy struct{ trusted []netip.Prefix }

func NewSourceIPPolicy(cidrs []string) (SourceIPPolicy, error) {
	var p SourceIPPolicy
	for _, cidr := range cidrs {
		network, err := netip.ParsePrefix(cidr)
		if err != nil {
			return p, fmt.Errorf("invalid trusted proxy CIDR")
		}
		p.trusted = append(p.trusted, network)
	}
	return p, nil
}
func (p SourceIPPolicy) trustedIP(ip netip.Addr) bool {
	for _, network := range p.trusted {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// Resolve 从连接对端向左扫描可信代理链，忽略不可信对端发来的全部转发头。 / Walk trusted hops from the connection peer; ignore untrusted forwarding headers.
func (p SourceIPPolicy) Resolve(r *http.Request) (string, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "", fmt.Errorf("invalid connection source")
	}
	peer, err := netip.ParseAddr(host)
	if err != nil || peer.Zone() != "" {
		return "", fmt.Errorf("invalid connection source")
	}
	peer = peer.Unmap()
	if !p.trustedIP(peer) {
		return peer.String(), nil
	}
	headers := r.Header.Values("X-Forwarded-For")
	if len(headers) == 0 {
		return peer.String(), nil
	}
	if len(headers) != 1 {
		return "", fmt.Errorf("ambiguous forwarded source")
	}
	hops := strings.Split(headers[0], ",")
	if len(hops) > 16 {
		return "", fmt.Errorf("forwarded chain too long")
	}
	for i := len(hops) - 1; i >= 0 && p.trustedIP(peer); i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil || ip.Zone() != "" {
			return "", fmt.Errorf("invalid forwarded source")
		}
		peer = ip.Unmap()
	}
	return peer.String(), nil
}
