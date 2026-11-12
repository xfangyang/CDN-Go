package biz

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"strings"

	"cdn-go/pkg/crypto"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

const packageChangeConfirmationPurpose = "cdn:package-change-confirmation:v1"

type PackageChangeQuoteScope struct {
	OperatorID     uint32
	UserPackageID  uint64
	Revision       uint64
	TargetPlanID   uint64
	TargetRevision uint64
}

func (s PackageChangeQuoteScope) valid() bool {
	return s.OperatorID != 0 && ValidNodeID(s.UserPackageID) && ValidNodeID(s.Revision) &&
		ValidNodeID(s.TargetPlanID) && ValidNodeID(s.TargetRevision)
}

func packageChangeConfirmationDigest(scope PackageChangeQuoteScope, quote PackageChangeQuote) [sha256.Size]byte {
	fields := fmt.Sprintf("%d:%d:%d:%d:%d:%d:%t:%s:%s:%s:%s:%s:%s",
		scope.OperatorID, scope.UserPackageID, scope.Revision, scope.TargetPlanID, scope.TargetRevision, quote.Period, quote.Waived,
		quote.RemainingValue.String(), quote.NewCost.String(), quote.Difference.String(),
		quote.ChargedAmount.String(), quote.RefundedAmount.String(), quote.TermAmount.String())
	return sha256.Sum256([]byte(fields))
}

// IssuePackageChangeConfirmation seals the approved bindings and cent amounts.
// U-084：以服务端报价生成可核验的确认值。
func IssuePackageChangeConfirmation(keys *crypto.Keyring, scope PackageChangeQuoteScope, quote PackageChangeQuote) (string, error) {
	if !scope.valid() || changeNominalDays(quote.Period) == 0 {
		return "", packageChangeInvalidRequest()
	}
	digest := packageChangeConfirmationDigest(scope, quote)
	return keys.Seal(packageChangeConfirmationPurpose, digest[:])
}

// MatchPackageChangeConfirmation checks the newly calculated quote. A valid
// token with changed bindings or cent amounts needs another confirmation.
// U-084：金额及绑定一致时允许时钟推进，变化时要求重新确认。
func MatchPackageChangeConfirmation(keys *crypto.Keyring, scope PackageChangeQuoteScope, quote PackageChangeQuote, confirmation string) (bool, error) {
	invalid := kerrors.BadRequest("PACKAGE_CHANGE_INVALID_CONFIRMATION", "套餐变更报价确认无效，请重新获取报价")
	if !scope.valid() || changeNominalDays(quote.Period) == 0 ||
		confirmation == "" || len(confirmation) > maxPackageQuoteConfirmationSize || strings.ContainsAny(confirmation, "\r\n") {
		return false, invalid
	}
	confirmed, err := keys.Open(packageChangeConfirmationPurpose, confirmation)
	if err != nil {
		return false, invalid.WithCause(err)
	}
	defer clear(confirmed)
	if len(confirmed) != sha256.Size {
		return false, invalid
	}
	digest := packageChangeConfirmationDigest(scope, quote)
	return subtle.ConstantTimeCompare(confirmed, digest[:]) == 1, nil
}
