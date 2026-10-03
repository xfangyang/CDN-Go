package singletenant

import "github.com/go-kratos/kratos/v2/errors"

// Validate enforces R-AUTH-07: every account belongs to GoWind's platform tenant 0.
func Validate(tenantID uint64) error {
	if tenantID != 0 {
		return errors.Forbidden("NONZERO_TENANT", "only tenant 0 is supported")
	}
	return nil
}
