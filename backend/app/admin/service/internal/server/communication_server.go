package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/routepolicy"
	"github.com/gorilla/mux"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
)

// CommunicationRoutes stays empty until real M3 handlers exist. / M2-08 不公开占位注册或心跳接口。
func CommunicationRoutes() (http.Handler, []routepolicy.Endpoint, error) {
	router := mux.NewRouter()
	router.SkipClean(true)
	router.NotFoundHandler = http.NotFoundHandler()
	router.MethodNotAllowedHandler = http.NotFoundHandler()
	inventory := routepolicy.NewHTTPRoutes()
	handler := inventory.Capture(router)
	endpoints, err := inventory.Endpoints()
	return handler, endpoints, err
}

type masterListener struct {
	address  string
	server   *http.Server
	tls      bool
	listener net.Listener
}

// MasterHTTPServers binds all ports before accepting any request. / M2-08 任一绑定失败释放全部已绑定端口。
type MasterHTTPServers struct {
	mu          sync.Mutex
	listeners   []*masterListener
	admin, user string
}

func (s *MasterHTTPServers) PortalDomains() (string, string) { return s.admin, s.user }

func NewMasterHTTPServers(ctx *bootstrap.Context, portal http.Handler, actual []routepolicy.Endpoint) (*MasterHTTPServers, error) {
	value, ok := ctx.GetCustomConfig("portal")
	settings, valid := value.(*cdnConf.MasterPortalConfig)
	if !ok || !valid || settings.GetPortal() == nil {
		return nil, fmt.Errorf("portal domains and TLS configuration are required")
	}
	cfg := settings.Portal
	admin, err := normalizePortalDomain(cfg.AdminDomain)
	if err != nil {
		return nil, err
	}
	user, err := normalizePortalDomain(cfg.UserDomain)
	if err != nil {
		return nil, err
	}
	httpsAddress := ctx.GetConfig().GetServer().GetRest().GetAddr()
	httpsPort, err := listenerPort(httpsAddress)
	if err != nil {
		return nil, err
	}
	httpAddress := cfg.HttpAddress
	if httpAddress == "" {
		httpAddress = ":80"
	}
	httpPort, err := listenerPort(httpAddress)
	if err != nil {
		return nil, err
	}
	comm := cfg.GetCommunication()
	if comm == nil {
		return nil, fmt.Errorf("communication TLS configuration is required")
	}
	commAddress := comm.Address
	if commAddress == "" {
		commAddress = ":18443"
	}
	commPort, err := listenerPort(commAddress)
	if err != nil {
		return nil, err
	}
	if httpsPort == httpPort || httpsPort == commPort || httpPort == commPort {
		return nil, fmt.Errorf("portal HTTPS, redirect HTTP and communication ports must be distinct")
	}
	for _, endpoint := range actual {
		for _, prefix := range []string{"/agent", "/monitor", "/debug"} {
			if endpoint.Path == prefix || len(endpoint.Path) > len(prefix) && endpoint.Path[:len(prefix)+1] == prefix+"/" {
				return nil, fmt.Errorf("communication or diagnostic handler registered on portal")
			}
		}
	}
	certificate, leaf, err := loadPrivateTLS(cfg.TlsCertFile, cfg.TlsKeyFile)
	if err != nil {
		return nil, err
	}
	if leaf.VerifyHostname(admin) != nil || leaf.VerifyHostname(user) != nil {
		return nil, fmt.Errorf("portal certificate must cover both configured domains")
	}
	origins := portalOrigins{admin: admin, user: user, httpsPort: httpsPort, httpPort: httpPort, ssePath: SSEPath(ctx)}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	// A connection belongs to one exact SNI. Disable cross-origin HTTP/2 connection
	// coalescing so browsers open a new TLS connection for the other portal hostname.
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	httpsServer := &http.Server{Handler: origins.guard(portal, false), TLSConfig: tlsConfig, Protocols: protocols, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	redirect := &http.Server{Handler: origins.guard(nil, true), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	commHandler, commRoutes, err := CommunicationRoutes()
	if err != nil || len(commRoutes) != 0 {
		return nil, fmt.Errorf("communication handler inventory is not empty before M3")
	}
	communication := &http.Server{Handler: commHandler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	commTLS := !allowDevelopmentCommunicationHTTP || !comm.InsecureDevelopmentHttp
	if commTLS {
		commCertificate, commLeaf, e := loadPrivateTLS(comm.CertFile, comm.KeyFile)
		if e != nil {
			return nil, e
		}
		ca, e := crypto.ReadPrivateFile(comm.CaFile, 1<<20)
		if e != nil {
			return nil, e
		}
		roots := x509.NewCertPool()
		remaining, count := ca, 0
		for len(bytes.TrimSpace(remaining)) > 0 {
			block, rest := pem.Decode(remaining)
			if block == nil || block.Type != "CERTIFICATE" {
				return nil, fmt.Errorf("communication CA is invalid")
			}
			root, e := x509.ParseCertificate(block.Bytes)
			if e != nil || !root.IsCA || !root.BasicConstraintsValid || root.KeyUsage&x509.KeyUsageCertSign == 0 {
				return nil, fmt.Errorf("communication trust file must contain CA certificates")
			}
			roots.AddCert(root)
			remaining = rest
			count++
		}
		if count == 0 {
			return nil, fmt.Errorf("communication CA is empty")
		}
		intermediates := x509.NewCertPool()
		for _, raw := range commCertificate.Certificate[1:] {
			cert, e := x509.ParseCertificate(raw)
			if e != nil {
				return nil, fmt.Errorf("communication certificate chain is invalid")
			}
			intermediates.AddCert(cert)
		}
		if _, e = commLeaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); e != nil {
			return nil, fmt.Errorf("communication certificate is not signed by the configured CA")
		}
		communication.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{commCertificate}}
	}
	return &MasterHTTPServers{admin: admin, user: user, listeners: []*masterListener{{httpsAddress, httpsServer, true, nil}, {httpAddress, redirect, false, nil}, {commAddress, communication, commTLS, nil}}}, nil
}

func loadPrivateTLS(certPath, keyPath string) (tls.Certificate, *x509.Certificate, error) {
	cert, err := crypto.ReadPrivateFile(certPath, 1<<20)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	key, err := crypto.ReadPrivateFile(keyPath, 1<<20)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	defer clear(key)
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil || len(pair.Certificate) == 0 {
		return tls.Certificate{}, nil, fmt.Errorf("TLS certificate and private key are invalid")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.IsCA || time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
		return tls.Certificate{}, nil, fmt.Errorf("TLS server certificate is invalid or expired")
	}
	if len(leaf.ExtKeyUsage) > 0 {
		serverAuth := false
		for _, usage := range leaf.ExtKeyUsage {
			serverAuth = serverAuth || usage == x509.ExtKeyUsageServerAuth || usage == x509.ExtKeyUsageAny
		}
		if !serverAuth {
			return tls.Certificate{}, nil, fmt.Errorf("TLS certificate does not permit server authentication")
		}
	}
	return pair, leaf, nil
}

func (s *MasterHTTPServers) Start(ctx context.Context) error {
	s.mu.Lock()
	for _, item := range s.listeners {
		listener, err := net.Listen("tcp", item.address)
		if err != nil {
			for _, bound := range s.listeners {
				if bound.listener != nil {
					err = errors.Join(err, bound.listener.Close())
					bound.listener = nil
				}
			}
			s.mu.Unlock()
			return fmt.Errorf("bind master HTTP listener: %w", err)
		}
		item.listener = listener
	}
	s.mu.Unlock()
	errorsCh := make(chan error, len(s.listeners))
	for _, item := range s.listeners {
		go func() {
			var err error
			if item.tls {
				err = item.server.ServeTLS(item.listener, "", "")
			} else {
				err = item.server.Serve(item.listener)
			}
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			}
			errorsCh <- err
		}()
	}
	err := <-errorsCh
	// Any listener ending terminates the group, including failures after a successful bind.
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err = errors.Join(err, s.Stop(closeCtx))
	for i := 1; i < len(s.listeners); i++ {
		err = errors.Join(err, <-errorsCh)
	}
	return err
}

func (s *MasterHTTPServers) Stop(ctx context.Context) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.listeners {
		if e := item.server.Shutdown(ctx); e != nil {
			err = errors.Join(err, e, item.server.Close())
		}
	}
	return err
}
