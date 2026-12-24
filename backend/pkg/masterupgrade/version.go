// Package masterupgrade holds the master upgrade admission rule (§15.4, M9-02).
package masterupgrade

import (
	"errors"

	"cdn-go/pkg/agentupgrade"
)

// ErrVersion rejects a release the running master may not upgrade to.
var ErrVersion = errors.New("MASTER_UPGRADE_VERSION_REJECTED")

// Admit requires strict SemVer 2.0.0 and minimum <= current < target: no
// reinstall, no downgrade. deploy/master/upgrade.py applies the same rule. / §15.4
func Admit(minimum, current, target string) error {
	low, err := agentupgrade.Compare(minimum, current)
	if err != nil {
		return ErrVersion
	}
	high, err := agentupgrade.Compare(current, target)
	if err != nil || low > 0 || high >= 0 {
		return ErrVersion
	}
	return nil
}
