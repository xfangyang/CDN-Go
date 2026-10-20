package main

import (
	"crypto/x509"

	"cdn-go/internal/testtls"
)

// Local test CA and loopback SANs; Go and browser clients verify the chain.
func writeLicenseTLS(dir string) (*x509.CertPool, error) {
	material, err := testtls.Write(dir, "localhost")
	return material.Roots, err
}
