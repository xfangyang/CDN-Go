package render

import (
	"bytes"
	"cdn-go/agent/internal/assets"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/l2policy"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"
)

// The signed bundle remains unchanged. This local derived policy resolves the
// condition pool once with the shared Go implementation before local TCP health.
// 已选条件池不会因为健康过滤为空而回退无条件池。 / U-065.
type l2RuntimeConfig struct {
	ID         string               `json:"id"`
	Mode       string               `json:"mode"`
	LoadMethod string               `json:"load_method"`
	Candidates []l2policy.Candidate `json:"candidates"`
}
type l2RuntimePolicy struct {
	SchemaVersion int                   `json:"schema_version"`
	NodeID        string                `json:"node_id"`
	Configs       []l2RuntimeConfig     `json:"configs"`
	Nodes         []configbundle.L2Node `json:"nodes"`
}
type originUpstream struct {
	Port int
	// Balance is the Nginx balancing directive; empty is round robin.
	Balance   string
	Keepalive bool
	Servers   []string // "address:port weight=N [backup]"
}

// balanceDirectives maps load methods to Nginx upstream directives. / M6-03 A3
var balanceDirectives = map[string]string{"IP_HASH": "ip_hash;", "URL_HASH": "hash $request_uri consistent;",
	"LEAST_CONN": "least_conn;", "RANDOM": "random;"}

type proxyLocation struct {
	Index             int
	TTL               uint32
	Force, IgnoreVary bool
	Slice             bool
}
type httpSiteData struct {
	Directory, TrustedCA          string
	HTTPAddresses, HTTPSAddresses []string
	Site                          configbundle.HTTPSitePolicy
	Origins                       []originUpstream
	Locations                     []proxyLocation
	// RedirectSuffix is ":port" for force HTTPS, empty for 443. / M6-slice S6
	RedirectSuffix string
	// WebSocket and ErrorStatuses come from the 高级设置 block. / M6-03 R2
	WebSocket     bool
	ErrorStatuses []int
	// Gzip MIME types and the upload limit. / M6-03 A3
	GzipTypes     []string
	UploadLimitMB int
	// QUICListens are "address quic [reuseport]" for HTTP/3; reuseport goes
	// on the first site per address, as Nginx allows it once. / M6-03 A3
	QUICListens []string
	// TLSGuard puts the ClientHello callback into this server: OpenResty runs the callback of the
	// server picked by SNI and drops the handshake when that server has none. / M7-04
	TLSGuard bool
	// Origin timeouts (0: Nginx default), keepalive and origin TLS; visitor
	// TLS protocols and ciphers. / M6-03 A3
	ConnectTimeout, ReadTimeout      int
	Keepalive                        bool
	OriginSSLProtocols, SSLProtocols string
	SSLCiphers                       string
	OCSPStapling                     bool
}

func (r Renderer) renderL2(dir string, b configbundle.Bundle, data templateData) error {
	if b.SchemaVersion != configbundle.L2SchemaVersion {
		return nil
	}
	derived := l2RuntimePolicy{SchemaVersion: 1, NodeID: b.Node.ID,
		Configs: []l2RuntimeConfig{}, Nodes: []configbundle.L2Node{}}
	if b.L2 != nil {
		derived.Nodes = b.L2.Nodes
		for _, config := range b.L2.Configs {
			pool, err := l2policy.Candidates(config.Members, b.Node.L2Policy.Context)
			if err != nil {
				return err
			}
			derived.Configs = append(derived.Configs, l2RuntimeConfig{ID: config.ID,
				Mode: config.Mode, LoadMethod: config.LoadMethod, Candidates: pool})
		}
	}
	raw, err := json.Marshal(derived)
	if err != nil {
		return err
	}
	if err = state.AtomicWrite(filepath.Join(dir, "policy/l2-runtime.json"), raw); err != nil {
		return err
	}
	trustedCA := ""
	if b.Node.L2Policy.TrustedCAPEM != "" {
		trustedCA = filepath.Join(dir, "conf/certs/trusted-ca.pem")
		if err = state.AtomicWrite(trustedCA, []byte(b.Node.L2Policy.TrustedCAPEM)); err != nil {
			return err
		}
	}
	for _, raw := range b.Certificates {
		certificate, e := configbundle.ParseCertificate(raw)
		if e != nil {
			return e
		}
		for name, value := range map[string]string{
			certificate.ID + ".pem": certificate.CertificatePEM,
			certificate.ID + ".key": certificate.PrivateKeyPEM,
		} {
			if e = state.AtomicWrite(filepath.Join(dir, "conf/certs", name), []byte(value)); e != nil {
				return e
			}
		}
	}
	parsed, err := template.New("http-proxy").Option("missingkey=error").Parse(assets.Files["templates/http-proxy.conf.tmpl"])
	if err != nil {
		return err
	}
	httpIP, _, err := net.SplitHostPort(data.HTTPListen)
	if err != nil {
		return err
	}
	httpsIP, httpsDefaultPort, err := net.SplitHostPort(data.HTTPSListen)
	if err != nil {
		return err
	}
	if err = renderStreams(dir, httpIP, b); err != nil {
		return err
	}
	rejectPorts, quicSeen := map[int]bool{}, map[string]bool{}
	for _, raw := range b.Sites {
		site, e := configbundle.ParseV2Site(raw)
		if e != nil {
			return e
		}
		value := httpSiteData{Directory: dir, Site: site,
			TrustedCA: trustedCA, Origins: []originUpstream{}, Locations: []proxyLocation{{}}}
		if a := site.Advanced; a != nil {
			value.WebSocket = a.WebSocket
			value.UploadLimitMB = a.UploadLimitMB
			if a.Gzip != nil {
				value.GzipTypes = a.Gzip.Types
			}
			for _, page := range a.ErrorPages {
				value.ErrorStatuses = append(value.ErrorStatuses, configbundle.ErrorPageCodes(page.Code)...)
			}
			slices.Sort(value.ErrorStatuses)
		}
		value.ConnectTimeout, value.ReadTimeout, value.Keepalive = site.Origin.ConnectTimeout, site.Origin.ReadTimeout, site.Origin.Keepalive
		value.OriginSSLProtocols, value.SSLProtocols = strings.Join(site.Origin.SSLProtocols, " "), "TLSv1.2 TLSv1.3"
		if h := site.HTTPS; h != nil {
			if len(h.SSLProtocols) > 0 {
				value.SSLProtocols = strings.Join(h.SSLProtocols, " ")
			}
			value.SSLCiphers, value.OCSPStapling = h.SSLCiphers, h.OCSPStapling
		}
		if site.HTTPS != nil && site.HTTPS.ForceHTTPS && site.HTTPS.RedirectPort != 443 {
			value.RedirectSuffix = ":" + strconv.Itoa(site.HTTPS.RedirectPort)
		}
		for _, port := range site.HTTPPorts {
			value.HTTPAddresses = append(value.HTTPAddresses, net.JoinHostPort(httpIP, strconv.Itoa(port)))
		}
		for _, port := range site.HTTPSPorts {
			address := net.JoinHostPort(httpsIP, strconv.Itoa(port))
			value.HTTPSAddresses = append(value.HTTPSAddresses, address)
			if site.HTTPS != nil && site.HTTPS.HTTP3 {
				listen := address + " quic"
				if !quicSeen[address] {
					listen += " reuseport"
				}
				quicSeen[address] = true
				value.QUICListens = append(value.QUICListens, listen)
			}
			if strconv.Itoa(port) != httpsDefaultPort {
				rejectPorts[port] = true
			}
		}
		value.TLSGuard = data.TLSGuard && len(value.HTTPSAddresses) > 0
		ports := []int{site.Origin.HTTPPort, site.Origin.HTTPSPort}
		if site.Origin.Protocol == "FOLLOW_SCHEME_PORT" {
			ports = append(ports, site.HTTPPorts...)
			ports = append(ports, site.HTTPSPorts...)
		}
		slices.Sort(ports)
		for _, port := range slices.Compact(ports) {
			value.Origins = append(value.Origins, originPool(site.Origin, port))
		}
		for i, rule := range site.Cache.Rules {
			value.Locations = append(value.Locations, proxyLocation{Index: i + 1, TTL: rule.TTLSeconds, Force: rule.Force, IgnoreVary: rule.IgnoreVary, Slice: rule.Slice && r.Slice})
		}
		var out bytes.Buffer
		if e = parsed.Execute(&out, value); e != nil {
			return e
		}
		if e = state.AtomicWrite(filepath.Join(dir, "conf/sites/"+site.ID+".conf"), out.Bytes()); e != nil {
			return e
		}
	}
	ports := make([]int, 0, len(rejectPorts))
	for port := range rejectPorts {
		ports = append(ports, port)
	}
	slices.Sort(ports)
	if len(ports) > 0 {
		var out bytes.Buffer
		// Every ssl server needs the callback: OpenResty drops a handshake whose server has none.
		guard := fmt.Sprintf("ssl_client_hello_by_lua_block { require('cdn.tls_hello').hello(%t) } ", data.TLSGuard)
		for _, port := range ports {
			fmt.Fprintf(&out, "server { listen %s ssl default_server; server_name _; ssl_reject_handshake on; "+guard+"location / { content_by_lua_block { require('cdn.router').reject() } } }\n", net.JoinHostPort(httpsIP, strconv.Itoa(port)))
		}
		if err = state.AtomicWrite(filepath.Join(dir, "conf/sites/000-default-https.conf"), out.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

// originPool renders the M4 single address or the M6 weighted pool. / M6-slice S4
func originPool(origin configbundle.OriginPolicy, port int) originUpstream {
	out := originUpstream{Port: port, Balance: balanceDirectives[origin.LoadMethod], Keepalive: origin.Keepalive}
	if len(origin.Servers) == 0 {
		out.Servers = []string{net.JoinHostPort(origin.Address, strconv.Itoa(port))}
		return out
	}
	for _, server := range origin.Servers {
		line := net.JoinHostPort(server.Address, strconv.Itoa(port)) + " weight=" + strconv.Itoa(server.Weight)
		if server.Backup {
			line += " backup"
		}
		out.Servers = append(out.Servers, line)
	}
	return out
}
