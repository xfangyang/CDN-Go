package render

import (
	"bytes"
	"net"
	"path/filepath"
	"strconv"

	"cdn-go/agent/internal/assets"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"text/template"
)

type streamBlock struct {
	Addresses     []string
	ProxyProtocol bool
}
type streamData struct {
	Directory string
	Stream    configbundle.StreamRuntimePolicy
	Hash      bool
	Servers   []string // "ip:port weight=N"
	ACL       []string // "allow 192.0.2.0/24", matched in order
	ConnLimit uint32
	Blocks    []streamBlock
}

// streamConfig derives one rule's Nginx data. Streams listen on the same
// address as HTTP (0.0.0.0 in production). / M6-09, §9.15
func streamConfig(dir, listenIP string, s configbundle.StreamRuntimePolicy) streamData {
	out := streamData{Directory: dir, Stream: s, Hash: s.Balance == "HASH_CLIENT_IP", ConnLimit: s.ConnLimitPerIP}
	for _, o := range s.Origins {
		out.Servers = append(out.Servers, net.JoinHostPort(o.IP, strconv.Itoa(o.Port))+" weight="+strconv.Itoa(o.Weight))
	}
	for _, rule := range s.ACL {
		action := "allow"
		if rule.Action == "DENY" {
			action = "deny"
		}
		out.ACL = append(out.ACL, action+" "+rule.CIDR)
	}
	var tcp, udp streamBlock
	tcp.ProxyProtocol = s.ProxyProtocol
	for _, l := range s.Listens {
		address := net.JoinHostPort(listenIP, strconv.Itoa(l.Port))
		if l.Protocol == "UDP" {
			udp.Addresses = append(udp.Addresses, address+" udp")
		} else {
			tcp.Addresses = append(tcp.Addresses, address)
		}
	}
	for _, block := range []streamBlock{tcp, udp} {
		if len(block.Addresses) > 0 {
			out.Blocks = append(out.Blocks, block)
		}
	}
	return out
}

func renderStreams(dir, listenIP string, b configbundle.Bundle) error {
	if len(b.Streams) == 0 {
		return nil
	}
	parsed, err := template.New("stream-proxy").Option("missingkey=error").Parse(assets.Files["templates/stream-proxy.conf.tmpl"])
	if err != nil {
		return err
	}
	for _, raw := range b.Streams {
		s, err := configbundle.ParseV2Stream(raw)
		if err != nil {
			return err
		}
		var out bytes.Buffer
		if err = parsed.Execute(&out, streamConfig(dir, listenIP, s)); err != nil {
			return err
		}
		if err = state.AtomicWrite(filepath.Join(dir, "conf/streams/"+s.ID+".conf"), out.Bytes()); err != nil {
			return err
		}
	}
	return nil
}
