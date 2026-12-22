// Command s8licenseproxy publishes the TEST ONLY license center of the S8 environment.
//
// 仅用于 S8 测试环境：主控通过回环地址和测试 CA 连接授权中心，授权中心因此保持只监听本机；
// 本程序在公网端口上用受信任证书终结 TLS，再转发给它。正式安装（deploy/license）由授权中心
// 直接提供 HTTPS，不需要本程序。
package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"sync"
	"time"
)

func main() {
	listen := flag.String("listen", ":8081", "public HTTPS listen address")
	upstream := flag.String("upstream", "https://127.0.0.1:7855", "license center address (HTTPS)")
	upstreamCA := flag.String("upstream-ca", "", "PEM CA that signed the license center certificate")
	cert := flag.String("cert", "", "public certificate chain (PEM)")
	key := flag.String("key", "", "public private key (PEM)")
	flag.Parse()

	handler, err := newProxy(*upstream, *upstreamCA)
	if err != nil {
		log.Fatal(err)
	}
	certs := &reloadingCert{certFile: *cert, keyFile: *key}
	if _, err = certs.get(nil); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              *listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certs.get},
	}
	log.Fatal(server.ListenAndServeTLS("", ""))
}

// newProxy forwards to the license center, verifying its certificate against the given CA.
func newProxy(upstream, caFile string) (http.Handler, error) {
	target, err := url.Parse(upstream)
	if err != nil || target.Scheme != "https" || target.Host == "" {
		return nil, errors.New("upstream must be an https URL")
	}
	raw, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(raw) {
		return nil, errors.New("upstream CA file holds no certificate")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			// 授权中心信任来自回环地址的转发头：丢弃客户端自带的值，只写真实来源。
			// The center trusts forwarding headers from loopback: drop the client's, write the real peer.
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
