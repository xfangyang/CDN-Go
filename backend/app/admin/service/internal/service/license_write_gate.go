package service

import "cdn-go/app/admin/service/internal/biz"

// LicenseWriteGate is injected after startup calibration and before accepting requests. / R-LIC-05：直接服务调用也复核许可。
type LicenseWriteGate struct{ License biz.LicenseChecker }

func (g *LicenseWriteGate) SetLicenseGuard(checker biz.LicenseChecker) { g.License = checker }
func ApplyLicenseGuard(checker biz.LicenseChecker, services ...interface{ SetLicenseGuard(biz.LicenseChecker) }) {
	for _, service := range services {
		service.SetLicenseGuard(checker)
	}
}
