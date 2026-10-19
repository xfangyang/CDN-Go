package licenseclient

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"os"
)

// Transport adds an explicit CA without weakening hostname or certificate verification.
func Transport(caFile string) (http.RoundTripper, error) {
	if caFile == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(caFile)
	if err != nil {
		return nil, &Failure{Reason: "LICENSE_CA_INVALID", Cause: err}
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, &Failure{Reason: "LICENSE_CA_INVALID", Cause: err}
	}
	if !roots.AppendCertsFromPEM(raw) {
		return nil, &Failure{Reason: "LICENSE_CA_INVALID"}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	return transport, nil
}
