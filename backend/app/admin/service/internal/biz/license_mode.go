package biz

import (
	"cdn-go/pkg/licenseproto"
	"time"
)

const ClockRollbackTolerance = 5 * time.Minute
const (
	LicenseUnactivated = "UNACTIVATED"
	LicenseFull        = "FULL"
	LicenseWarning     = "FULL_WARNING"
	LicenseReadOnly    = "READ_ONLY"
)

type LicenseState struct {
	Grant       *licenseproto.Grant
	LastTrusted time.Time
	Blocked     string
}
type LicenseMode struct {
	Mode, Reason  string
	EffectiveTime time.Time
}

func (m LicenseMode) Writable() bool { return m.Mode == LicenseFull || m.Mode == LicenseWarning }

// EvaluateLicense is pure; callers persist the high-water mark and latched denial. / R-LIC-04、U-023：集中模式边界。
func EvaluateLicense(s LicenseState, now time.Time) LicenseMode {
	baseline := s.LastTrusted
	if s.Grant != nil {
		issued, _ := time.Parse(time.RFC3339, s.Grant.IssuedAt)
		if issued.After(baseline) {
			baseline = issued
		}
	}
	effective := now.UTC()
	if effective.Before(baseline) {
		effective = baseline
	}
	m := LicenseMode{Mode: LicenseUnactivated, Reason: "LICENSE_UNACTIVATED", EffectiveTime: effective}
	if s.Blocked != "" {
		m.Mode = LicenseReadOnly
		m.Reason = s.Blocked
		return m
	}
	if now.Before(baseline.Add(-ClockRollbackTolerance)) {
		m.Mode = LicenseReadOnly
		m.Reason = "LICENSE_CLOCK_ROLLBACK"
		return m
	}
	if s.Grant == nil {
		return m
	}
	g := s.Grant
	if g.Validate() != nil {
		m.Mode = LicenseReadOnly
		m.Reason = "LICENSE_GRANT_INVALID"
		return m
	}
	from, _ := time.Parse(time.RFC3339, g.ValidFrom)
	expires, _ := time.Parse(time.RFC3339, g.ExpiresAt)
	lease, _ := time.Parse(time.RFC3339, g.OfflineLeaseUntil)
	if effective.Before(from) {
		m.Mode = LicenseReadOnly
		m.Reason = "LICENSE_NOT_YET_VALID"
		return m
	}
	// Calendar days avoid time.Duration overflow for protocol-valid large grace values.
	if !effective.Before(expires.AddDate(0, 0, int(g.GraceDays))) {
		m.Mode = LicenseReadOnly
		m.Reason = "LICENSE_EXPIRED"
		return m
	}
	if !effective.Before(lease) {
		m.Mode = LicenseReadOnly
		m.Reason = "LICENSE_LEASE_EXPIRED"
		return m
	}
	m.Mode = LicenseFull
	m.Reason = ""
	if !effective.Before(expires) {
		m.Mode = LicenseWarning
		m.Reason = "LICENSE_COMMERCIAL_GRACE"
	} else if lease.Sub(effective) < 24*time.Hour {
		m.Mode = LicenseWarning
		m.Reason = "LICENSE_LEASE_WARNING"
	}
	return m
}
