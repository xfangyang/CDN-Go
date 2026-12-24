package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cdn-go/pkg/acmeclient"
	"cdn-go/pkg/crypto"
)

// 门户证书经 ACME HTTP-01 申请、续期并热加载（§15.2 步骤 7）。
// The portal certificate is ordered and renewed over ACME HTTP-01 and swapped
// without a restart. Without a configured directory nothing here runs and the
// files stay as the operator or installer wrote them.

const (
	acmeChallengePrefix = "/.well-known/acme-challenge/"
	portalRenewBefore   = 30 * 24 * time.Hour
	// A CA allows few failed validations per hour; a failed order waits long.
	portalRetryAfter = 6 * time.Hour
	portalCheckEvery = 12 * time.Hour
	// Pending files of an interrupted replacement. / 替换中断时的待切换文件。
	pendingSuffix = ".next"
)

type portalACME struct{ directory, email string }

// portalACMEFromEnvironment reads CDN_MASTER_PORTAL_ACME_DIRECTORY and _EMAIL; an
// empty directory turns automatic certificates off.
func portalACMEFromEnvironment() (*portalACME, error) {
	directory := os.Getenv("CDN_MASTER_PORTAL_ACME_DIRECTORY")
	if directory == "" {
		return nil, nil
	}
	u, err := url.Parse(directory)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("CDN_MASTER_PORTAL_ACME_DIRECTORY must be an https URL")
	}
	return &portalACME{directory: directory, email: os.Getenv("CDN_MASTER_PORTAL_ACME_EMAIL")}, nil
}

type portalCertificate struct {
	certFile, keyFile, accountFile string
	domains                        []string
	acme                           portalACME
	current                        atomic.Pointer[tls.Certificate]
	mu                             sync.Mutex
	challenges                     map[string]string
	obtain                         func(context.Context, acmeclient.Request) (acmeclient.Result, error)
	report                         func(string)
}

func newPortalCertificate(acme portalACME, certFile, keyFile string, initial tls.Certificate, domains []string, report func(string)) *portalCertificate {
	p := &portalCertificate{certFile: certFile, keyFile: keyFile, accountFile: filepath.Join(filepath.Dir(certFile), "acme-account.json"),
		domains: domains, acme: acme, challenges: map[string]string{}, obtain: acmeclient.Obtain, report: report}
	p.current.Store(&initial)
	return p
}

// completeSwap finishes a replacement stopped after the new key was moved into
// place but before its certificate was: the only window where the pair differs.
func completeSwap(certFile, keyFile string) error {
	if _, err := os.Lstat(certFile + pendingSuffix); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := os.Lstat(keyFile + pendingSuffix); errors.Is(err, fs.ErrNotExist) {
		return os.Rename(certFile+pendingSuffix, certFile)
	} else if err != nil {
		return err
	}
	// Neither file was replaced; the old pair is intact.
	return errors.Join(os.Remove(certFile+pendingSuffix), os.Remove(keyFile+pendingSuffix))
}

func (p *portalCertificate) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	return p.current.Load(), nil
}

// due is true for the installer's self-signed certificate, for one close to
// expiry and for one that no longer covers a configured domain.
func (p *portalCertificate) due(now time.Time) bool {
	current := p.current.Load()
	leaf, err := x509.ParseCertificate(current.Certificate[0])
	if err != nil || bytes.Equal(leaf.RawIssuer, leaf.RawSubject) || leaf.NotAfter.Sub(now) < portalRenewBefore {
		return true
	}
	for _, domain := range p.domains {
		if leaf.VerifyHostname(domain) != nil {
			return true
		}
	}
	return false
}

// Present and CleanUp implement the ACME HTTP-01 challenge provider.
func (p *portalCertificate) Present(_ context.Context, _, token, keyAuth string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.challenges[token] = keyAuth
	return nil
}

func (p *portalCertificate) CleanUp(_ context.Context, _, token, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.challenges, token)
	return nil
}

// challenges are answered on the plain HTTP listener for both portal domains,
// before the portal isolation rules; every other request goes on to them.
func (p *portalCertificate) handler(origins portalOrigins, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, found := strings.CutPrefix(r.URL.Path, acmeChallengePrefix)
		if !found || r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		host, port, err := requestPortalHost(r.Host, "80")
		p.mu.Lock()
		keyAuth, known := p.challenges[token]
		p.mu.Unlock()
		if err != nil || port != origins.httpPort || host != origins.admin && host != origins.user || !known {
			portalNotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte(keyAuth))
	})
}

func (p *portalCertificate) account() (acmeclient.Account, error) {
	account := acmeclient.Account{Email: p.acme.email}
	raw, err := crypto.ReadPrivateFile(p.accountFile, 1<<20)
	if _, statErr := os.Lstat(p.accountFile); errors.Is(statErr, fs.ErrNotExist) {
		return account, nil
	}
	if err != nil {
		return account, err
	}
	defer clear(raw)
	return account, json.Unmarshal(raw, &account)
}

func writePrivate(path string, content []byte) (err error) {
	out, err := os.CreateTemp(filepath.Dir(path), ".portal-")
	if err != nil {
		return err
	}
	name := out.Name()
	defer func() {
		if e := os.Remove(name); e != nil && !errors.Is(e, fs.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}()
	if err = out.Chmod(0o600); err == nil {
		_, err = out.Write(content)
	}
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// renew orders a certificate for both domains, stores it and starts serving it.
func (p *portalCertificate) renew(ctx context.Context) error {
	account, err := p.account()
	if err != nil {
		return fmt.Errorf("read ACME account: %w", err)
	}
	result, orderErr := p.obtain(ctx, acmeclient.Request{DirectoryURL: p.acme.directory, Account: account, Domains: p.domains,
		HTTP01: p, UserAgent: "cdn-master", Timeout: 2 * time.Minute})
	// The account is kept even when the order fails, so it is registered once.
	if result.Account.KeyPEM != "" {
		raw, err := json.Marshal(result.Account)
		if err != nil {
			return err
		}
		defer clear(raw)
		if err = writePrivate(p.accountFile, raw); err != nil {
			return fmt.Errorf("store ACME account: %w", err)
		}
	}
	if orderErr != nil {
		return fmt.Errorf("order portal certificate: %w", orderErr)
	}
	certificate, key := []byte(result.CertificatePEM), []byte(result.PrivateKeyPEM)
	defer clear(key)
	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return fmt.Errorf("the issued certificate and key do not match")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	for _, domain := range p.domains {
		if err = leaf.VerifyHostname(domain); err != nil {
			return fmt.Errorf("the issued certificate does not cover %s", domain)
		}
	}
	if err = writePrivate(p.certFile+pendingSuffix, certificate); err != nil {
		return err
	}
	if err = writePrivate(p.keyFile+pendingSuffix, key); err != nil {
		return err
	}
	if err = os.Rename(p.keyFile+pendingSuffix, p.keyFile); err != nil {
		return err
	}
	if err = os.Rename(p.certFile+pendingSuffix, p.certFile); err != nil {
		return err
	}
	p.current.Store(&pair)
	return nil
}

// run orders when due and keeps checking until the servers stop.
func (p *portalCertificate) run(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		next := portalCheckEvery
		if p.due(time.Now()) {
			if err := p.renew(ctx); err != nil {
				if ctx.Err() != nil {
					return
				}
				p.report(err.Error())
				next = portalRetryAfter
			} else {
				p.report("portal certificate issued")
			}
		}
		timer.Reset(next)
	}
}
