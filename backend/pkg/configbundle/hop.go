package configbundle

import (
	"net"
	"strconv"
	"strings"

	"cdn-go/pkg/l2policy"
)

type Hop struct {
	Address    string
	Scheme     string
	Port       int
	Host       string
	ServerName string
}

// L2Hop always uses the website entry parameters. ProbePort is deliberately not
// an argument: it cannot accidentally become a proxy destination. / R-L2-03.
func L2Hop(mainIP, scheme, requestHost string, entryPort int) (Hop, error) {
	if !validAddress(mainIP) || net.ParseIP(mainIP) == nil {
		return Hop{}, ErrInvalid
	}
	if _, err := l2policy.URLIdentity(scheme, requestHost, entryPort, "/"); err != nil {
		return Hop{}, ErrInvalid
	}
	serverName, err := l2policy.CanonicalHost(requestHost)
	if err != nil {
		return Hop{}, ErrInvalid
	}
	return Hop{Address: mainIP, Scheme: scheme, Port: entryPort, Host: requestHost, ServerName: serverName}, nil
}

// OriginHop is called only by the layer that actually connects to the origin.
func OriginHop(origin OriginPolicy, scheme, requestHost string, entryPort int) (Hop, error) {
	if origin.Validate() != nil {
		return Hop{}, ErrInvalid
	}
	if _, err := l2policy.URLIdentity(scheme, requestHost, entryPort, "/"); err != nil {
		return Hop{}, ErrInvalid
	}
	if origin.Protocol == "HTTP" {
		scheme = "http"
	}
	if origin.Protocol == "HTTPS" {
		scheme = "https"
	}
	port := origin.HTTPPort
	if scheme == "https" {
		port = origin.HTTPSPort
	}
	if origin.Protocol == "FOLLOW_SCHEME_PORT" {
		port = entryPort
	}
	canonical, err := l2policy.CanonicalHost(requestHost)
	if err != nil {
		return Hop{}, ErrInvalid
	}
	host := canonical
	switch origin.HostMode {
	case "REQUEST_HOST_PORT":
		host = net.JoinHostPort(canonical, strconv.Itoa(entryPort))
	case "FIXED":
		host = origin.FixedHost
	}
	serverName, err := l2policy.CanonicalHost(host)
	if err != nil {
		return Hop{}, ErrInvalid
	}
	return Hop{Address: origin.Address, Scheme: scheme, Port: port, Host: host, ServerName: serverName}, nil
}

// TrustedL1 binds the ID header to the actual TCP peer. It accepts no forwarding
// headers or sampled interface addresses. / U-065, R-L2-03.
func TrustedL1(peers []L1Peer, peerAddress, nodeID string) bool {
	if !validID(nodeID) {
		return false
	}
	for _, peer := range peers {
		if peer.ID != nodeID {
			continue
		}
		for _, address := range peer.IPs {
			if address == peerAddress {
				return true
			}
		}
	}
	return false
}

type CacheHop struct {
	Level  string
	NodeID string
	Status string
}

// LayerHeaders rebuilds only this request's path, never cached/upstream facts.
// The caller supplies actual hops in traversal order, normally L1 then L2.
func LayerHeaders(hops []CacheHop) (cacheStatus, via string, err error) {
	if len(hops) < 1 || len(hops) > 2 {
		return "", "", ErrInvalid
	}
	statuses, path := make([]string, 0, len(hops)), make([]string, 0, len(hops))
	for i, hop := range hops {
		if !validID(hop.NodeID) || (hop.Status != "HIT" && hop.Status != "MISS") || (hop.Level != "L1" && hop.Level != "L2") || (i > 0 && (hops[0].Level != "L1" || hop.Level != "L2" || hops[0].Status == "HIT")) {
			return "", "", ErrInvalid
		}
		path = append(path, hop.Level+":"+hop.NodeID)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		hop := hops[i]
		statuses = append(statuses, hop.Status+" from "+hop.Level+":"+hop.NodeID)
	}
	return strings.Join(statuses, ", "), strings.Join(path, ", "), nil
}
