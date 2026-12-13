// Package acmeclient obtains certificates through lego (§3, §13). It keeps
// lego behind a small surface: callers supply the account and challenge
// providers, and get PEM back. Nothing here logs keys or remote replies.
package acmeclient

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"time"

	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/go-acme/lego/v5/challenge"
	"github.com/go-acme/lego/v5/lego"
	"github.com/go-acme/lego/v5/registration"
)

// Directory URLs of the supported CAs.
const (
	LetsEncrypt = lego.DirectoryURLLetsEncrypt
	ZeroSSL     = "https://acme.zerossl.com/v2/DV90"
)

// ErrInvalid marks a request this package refuses before any network call.
var ErrInvalid = errors.New("ACME_REQUEST_INVALID")

// Account is a CA account. KeyPEM and Registration are empty until the first
// order registers it; callers persist the returned account sealed.
type Account struct {
	Email        string `json:"email"`
	KeyPEM       string `json:"key_pem,omitempty"`
	Registration string `json:"registration,omitempty"`
}

// EAB is the external account binding ZeroSSL requires.
type EAB struct {
	KeyID string
	HMAC  string
}

// Request is one order. Exactly one of HTTP01 and DNS01 is set.
type Request struct {
	DirectoryURL string
	Account      Account
	EAB          *EAB
	Domains      []string
	HTTP01       challenge.Provider
	DNS01        challenge.Provider
	HTTPClient   *http.Client
	UserAgent    string
	// Timeout bounds certificate polling; zero uses lego's default.
	Timeout time.Duration
}

// Result carries the issued chain (leaf first), its new private key and the
// account, which may now be registered.
type Result struct {
	CertificatePEM string
	PrivateKeyPEM  string
	Account        Account
}

type user struct {
	email string
	key   crypto.Signer
	reg   *acme.ExtendedAccount
}

func (u *user) GetEmail() string                        { return u.email }
func (u *user) GetRegistration() *acme.ExtendedAccount  { return u.reg }
func (u *user) GetPrivateKey() crypto.Signer            { return u.key }
func (u *user) setRegistration(r *acme.ExtendedAccount) { u.reg = r }

var _ registration.User = (*user)(nil)

func accountUser(a Account) (*user, error) {
	u := &user{email: a.Email}
	if a.KeyPEM == "" {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		u.key = key
		return u, nil
	}
	block, _ := pem.Decode([]byte(a.KeyPEM))
	if block == nil {
		return nil, ErrInvalid
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return nil, ErrInvalid
	}
	u.key = key
	if a.Registration != "" {
		reg := &acme.ExtendedAccount{}
		if err = json.Unmarshal([]byte(a.Registration), reg); err != nil || reg.Location == "" {
			return nil, ErrInvalid
		}
		u.reg = reg
	}
	return u, nil
}

func (u *user) account() (Account, error) {
	key, ok := u.key.(*ecdsa.PrivateKey)
	if !ok {
		return Account{}, ErrInvalid
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return Account{}, err
	}
	out := Account{Email: u.email, KeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))}
	clear(der)
	if u.reg != nil {
		raw, err := json.Marshal(u.reg)
		if err != nil {
			return Account{}, err
		}
		out.Registration = string(raw)
	}
	return out, nil
}

// Obtain registers the account when needed, then orders one certificate with
// a fresh ECDSA P-256 key. The account in Result is valid even on error, so a
// registration is never repeated.
func Obtain(ctx context.Context, req Request) (Result, error) {
	if req.DirectoryURL == "" || len(req.Domains) == 0 || (req.HTTP01 == nil) == (req.DNS01 == nil) {
		return Result{}, ErrInvalid
	}
	u, err := accountUser(req.Account)
	if err != nil {
		return Result{}, err
	}
	cfg := lego.NewConfig(u)
	cfg.CADirURL = req.DirectoryURL
	if req.HTTPClient != nil {
		cfg.HTTPClient = req.HTTPClient
	}
	if req.UserAgent != "" {
		cfg.UserAgent = req.UserAgent
	}
	if req.Timeout > 0 {
		cfg.Certificate.Timeout = req.Timeout
	}
	client, err := lego.NewClient(cfg)
	if err != nil {
		return Result{}, err
	}
	if u.reg == nil {
		var reg *acme.ExtendedAccount
		if req.EAB != nil {
			reg, err = client.Registration.RegisterWithExternalAccountBinding(ctx, registration.RegisterEABOptions{
				TermsOfServiceAgreed: true, Kid: req.EAB.KeyID, HmacEncoded: req.EAB.HMAC})
		} else {
			reg, err = client.Registration.Register(ctx, registration.RegisterOptions{TermsOfServiceAgreed: true})
		}
		if err != nil {
			return Result{}, err
		}
		u.setRegistration(reg)
	}
	account, err := u.account()
	if err != nil {
		return Result{}, err
	}
	result := Result{Account: account}
	if req.HTTP01 != nil {
		err = client.Challenge.SetHTTP01Provider(req.HTTP01)
	} else {
		err = client.Challenge.SetDNS01Provider(req.DNS01)
	}
	if err != nil {
		return result, err
	}
	res, err := client.Certificate.Obtain(ctx, certificate.ObtainRequest{Domains: req.Domains, Bundle: true, KeyType: certcrypto.EC256})
	if err != nil {
		return result, err
	}
	result.CertificatePEM = string(res.Certificate)
	result.PrivateKeyPEM = string(res.PrivateKey)
	clear(res.PrivateKey)
	return result, nil
}
