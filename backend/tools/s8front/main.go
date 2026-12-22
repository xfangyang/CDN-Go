// Command s8front serves the three portals of the S8 TEST ONLY environment on port 443.
//
// 仅用于 S8 测试环境（单台主机只有一个公网 IP）：按访问域名分发——管理端、用户端转给主控，
// 授权中心/商店转给授权中心。主控改听回环地址 127.0.0.2:443，端口与 Host 不变，所以门户来源
// 守卫照常生效；授权中心保持只听回环（主控靠它和测试 CA 验授权）。正式部署里授权中心是销售方
// 的独立主机，直接提供 HTTPS，不需要本程序。
package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type options struct {
	adminHost, userHost, licenseHost string
	master, license, licenseCA       string
	// masterRoots is nil for the system pool (the master serves the public certificate).
	masterRoots *x509.CertPool
}

func main() {
	var o options
	listen := flag.String("listen", ":443", "comma separated public HTTPS listen addresses")
	cert := flag.String("cert", "", "public certificate chain (PEM) covering all three hosts")
	key := flag.String("key", "", "public private key (PEM)")
	flag.StringVar(&o.adminHost, "admin-host", "", "administrator portal host name")
	flag.StringVar(&o.userHost, "user-host", "", "user portal host name")
	flag.StringVar(&o.licenseHost, "license-host", "", "license center and store host name")
	flag.StringVar(&o.master, "master", "https://127.0.0.2:443", "master portal address (HTTPS)")
	flag.StringVar(&o.license, "license", "https://127.0.0.1:7855", "license center address (HTTPS)")
	flag.StringVar(&o.licenseCA, "license-ca", "", "PEM CA that signed the license center certificate")
	flag.Parse()

	handler, err := newFront(o)
	if err != nil {
		log.Fatal(err)
	}
	certs := &reloadingCert{certFile: *cert, keyFile: *key}
	if _, err = certs.get(nil); err != nil {
		log.Fatal(err)
	}
	failed := make(chan error, 1)
	for _, address := range strings.Split(*listen, ",") {
		server := &http.Server{
			Addr:              address,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
			TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certs.get},
		}
		go func() { failed <- server.ListenAndServeTLS("", "") }()
	}
	log.Fatal(<-failed)
}

// newFront routes by host name; an unknown host gets 404 from the front itself.
func newFront(o options) (http.Handler, error) {
	if o.adminHost == "" || o.userHost == "" || o.licenseHost == "" {
		return nil, errors.New("admin, user and license host names are required")
	}
	raw, err := os.ReadFile(o.licenseCA)
	if err != nil {
		return nil, err
	}
	licenseRoots := x509.NewCertPool()
	if !licenseRoots.AppendCertsFromPEM(raw) {
		return nil, errors.New("license CA file holds no certificate")
	}
	routes := map[string]http.Handler{}
	// 主控按 SNI 与 Host 一致性校验门户来源，所以每个门户单独用自己的域名做 SNI。
	// The master requires SNI to equal Host, so each portal gets a transport with its own name.
	for _, host := range []string{o.adminHost, o.userHost} {
		if routes[host], err = forward(o.master, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: o.masterRoots, ServerName: host}); err != nil {
			return nil, err
		}
	}
	if routes[o.licenseHost], err = forward(o.license, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: licenseRoots}); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if name, _, splitErr := net.SplitHostPort(host); splitErr == nil {
			host = name
		}
		route, ok := routes[strings.ToLower(host)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		route.ServeHTTP(w, r)
	}), nil
}

func forward(upstream string, trust *tls.Config) (http.Handler, error) {
	target, err := url.Parse(upstream)
	if err != nil || target.Scheme != "https" || target.Host == "" {
		return nil, errors.New("upstream must be an https URL")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig = trust
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			// 上游信任来自回环地址的转发头：丢弃客户端自带的值，只写真实来源。
			// Upstreams trust forwarding headers from loopback: drop the client's, write the real peer.
			r.Out.Header.Del("X-Real-Ip")
			r.SetXForwarded()
		},
	}, nil
}

// reloadingCert rereads the certificate when its file changes, so renewals need no restart.
type reloadingCert struct {
	certFile, keyFile string
	mu                sync.Mutex
	loaded            time.Time
	cert              *tls.Certificate
}

func (c *reloadingCert) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	info, err := os.Stat(c.certFile)
	if err == nil && c.cert != nil && info.ModTime().Equal(c.loaded) {
		return c.cert, nil
	}
	pair, loadErr := tls.LoadX509KeyPair(c.certFile, c.keyFile)
	if loadErr != nil {
		// 续期写入中途读到半个文件时继续用旧证书。 / Keep the old pair during a half-written renewal.
		if c.cert != nil {
			return c.cert, nil
		}
		return nil, loadErr
	}
	c.cert = &pair
	if err == nil {
		c.loaded = info.ModTime()
	}
	return c.cert, nil
}
