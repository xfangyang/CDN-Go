package data

import "testing"

// S8: startup secret maintenance opens every cdn_setting secret with the
// section-level AAD; an ACME account sealed with another AAD stopped the master
// from starting (INVALID_CIPHERTEXT scope=settings).
func TestS8ACMEAccountUsesSectionSecretAAD(t *testing.T) {
	for _, kind := range []string{"LETSENCRYPT", "ZEROSSL"} {
		if got := acmeAccountAAD(kind); got != "master:settings:acme:secret" {
			t.Fatalf("%s account AAD %q is not the settings maintenance AAD", kind, got)
		}
	}
}
