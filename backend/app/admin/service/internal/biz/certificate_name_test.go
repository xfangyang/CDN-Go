package biz

import (
	"strings"
	"testing"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// R-CERT-02 / R-CERT-03: the name is optional on creation and falls back to the
// first domain, and a bad name is reported as a name problem.
func TestRCERT02CertificateName(t *testing.T) {
	long := strings.Repeat("a", 60) + "." + strings.Repeat("b", 60) + ".example.com"
	for _, c := range []struct {
		name    string
		domains []string
		want    string
	}{
		{"  my cert ", []string{"a.example.com"}, "my cert"},
		{"", []string{"*.example.com", "example.com"}, "*.example.com"},
		{"   ", []string{"a.example.com"}, "a.example.com"},
		{"", nil, ""},
		{"", []string{long}, long[:CertificateNameLimit]},
	} {
		if got := CertificateName(c.name, c.domains); got != c.want {
			t.Errorf("CertificateName(%q, %v) = %q, want %q", c.name, c.domains, got, c.want)
		}
	}
	if msg := kerrors.FromError(CertificateError("INVALID_NAME")).GetMessage(); !strings.Contains(msg, "证书名称") {
		t.Errorf("INVALID_NAME message = %q", msg)
	}
}
