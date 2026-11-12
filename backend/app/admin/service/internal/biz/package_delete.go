package biz

import (
	"cmp"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

type PackageDeleteMode string

const (
	PackageDeleteOnly    PackageDeleteMode = "PACKAGE_ONLY"
	PackageDeleteCascade PackageDeleteMode = "WITH_RESOURCES"

	PackageDeleteSite   = "SITE"
	PackageDeleteStream = "STREAM"
)

const (
	PackageDeleteReasonReferences           = "PACKAGE_REFERENCES_EXIST"
	PackageDeleteReasonReferenceUnavailable = "PACKAGE_DELETE_REFERENCE_UNAVAILABLE"
	PackageDeleteReasonConfirmationRequired = "PACKAGE_DELETE_CONFIRMATION_REQUIRED"
	PackageDeleteReasonConfirmationInvalid  = "PACKAGE_DELETE_CONFIRMATION_INVALID"
	PackageDeleteReasonPreviewChanged       = "PACKAGE_DELETE_PREVIEW_CHANGED"
	packageDeleteConfirmationPurpose        = "cdn:package-delete-confirmation:v1"
	maxPackageDeleteConfirmationSize        = 256
)

func (mode PackageDeleteMode) Valid() bool {
	return mode == PackageDeleteOnly || mode == PackageDeleteCascade
}

type PackageDeleteRequest struct {
	ID, Revision uint64
	Mode         PackageDeleteMode
	Confirmation string
}

type PackageDeleteReference struct {
	Kind      string `json:"kind"`
	ID        uint64 `json:"id"`
	UserID    uint64 `json:"user_id"`
	PackageID uint64 `json:"package_id"`
	Revision  uint64 `json:"revision"`
	Name      string `json:"name"`
}

type PackageDeletePreview struct {
	ID, UserID, Revision uint64
	Mode                 PackageDeleteMode
	Name, CNAME          string
	Allowed              bool
	Reason, Confirmation string
	Resources            []PackageDeleteReference
}

func PackageDeleteError(reason string) *kerrors.Error {
	switch reason {
	case PackageDeleteReasonReferences:
		return kerrors.Conflict(reason, "套餐仍关联网站或转发")
	case PackageDeleteReasonReferenceUnavailable:
		return kerrors.Conflict(reason, "无法核验套餐的网站或转发归属")
	case PackageDeleteReasonConfirmationRequired:
		return kerrors.BadRequest(reason, "请先预览并确认删除范围")
	case PackageDeleteReasonConfirmationInvalid:
		return kerrors.BadRequest(reason, "删除确认无效，请重新预览")
	case PackageDeleteReasonPreviewChanged:
		return kerrors.Conflict(reason, "删除范围已变化，请重新预览")
	default:
		return UserPackageError("INVALID_REQUEST")
	}
}

// R-PKG-13 / U-037: a ref must be unambiguous, owned and bound to this package.
// 校验每个引用的类型、归属、绑定和版本，按类型及 ID 排序。
func packageDeleteReferences(packageID, userID uint64, refs []PackageDeleteReference) ([]PackageDeleteReference, error) {
	result := make([]PackageDeleteReference, len(refs))
	copy(result, refs)
	for _, ref := range result {
		if (ref.Kind != PackageDeleteSite && ref.Kind != PackageDeleteStream) ||
			!ValidNodeID(ref.ID) || !ValidNodeID(ref.Revision) || ref.PackageID != packageID || ref.UserID != userID ||
			!utf8.ValidString(ref.Name) {
			return nil, PackageDeleteError(PackageDeleteReasonReferenceUnavailable)
		}
	}
	slices.SortFunc(result, func(a, b PackageDeleteReference) int {
		if kind := cmp.Compare(a.Kind, b.Kind); kind != 0 {
			return kind
		}
		return cmp.Compare(a.ID, b.ID)
	})
	for i := 1; i < len(result); i++ {
		if result[i-1].Kind == result[i].Kind && result[i-1].ID == result[i].ID {
			return nil, PackageDeleteError(PackageDeleteReasonReferenceUnavailable)
		}
	}
	return result, nil
}

func normalizePackageDeletePreview(actor uint32, preview PackageDeletePreview) (PackageDeletePreview, error) {
	if actor == 0 || !ValidNodeID(preview.ID) || !ValidNodeID(preview.UserID) || !ValidNodeID(preview.Revision) || !preview.Mode.Valid() {
		return PackageDeletePreview{}, UserPackageError("INVALID_REQUEST")
	}
	refs, err := packageDeleteReferences(preview.ID, preview.UserID, preview.Resources)
	if err != nil {
		return PackageDeletePreview{}, err
	}
	preview.Resources = refs
	preview.Allowed = preview.Mode == PackageDeleteCascade || len(refs) == 0
	preview.Reason, preview.Confirmation = "", ""
	if !preview.Allowed {
		preview.Reason = PackageDeleteReasonReferences
	}
	return preview, nil
}

func packageDeleteConfirmationScope(actor uint32, preview PackageDeletePreview) (string, [sha256.Size]byte, error) {
	purpose := fmt.Sprintf("%s:%d:%d:%d:%s", packageDeleteConfirmationPurpose, actor, preview.ID, preview.UserID, preview.Mode)
	body, err := json.Marshal(struct {
		Revision  uint64                   `json:"revision"`
		Name      string                   `json:"name"`
		CNAME     string                   `json:"cname"`
		Resources []PackageDeleteReference `json:"resources"`
	}{preview.Revision, preview.Name, preview.CNAME, preview.Resources})
	return purpose, sha256.Sum256(body), err
}

// IssuePackageDeletePreview binds confirmation to the observed scope and actor.
// R-PKG-13：确认值绑定操作人、删除模式、套餐版本及实际受影响资源。
func IssuePackageDeletePreview(keys SecretStore, actor uint32, preview PackageDeletePreview) (*PackageDeletePreview, error) {
	canonical, err := normalizePackageDeletePreview(actor, preview)
	if err != nil {
		return nil, err
	}
	if !canonical.Allowed {
		return &canonical, nil
	}
	if keys == nil {
		return nil, kerrors.ServiceUnavailable("PACKAGE_DELETE_CONFIRMATION_UNAVAILABLE", "删除确认暂不可用")
	}
	purpose, digest, err := packageDeleteConfirmationScope(actor, canonical)
	if err != nil {
		return nil, err
	}
	canonical.Confirmation, err = keys.Seal(purpose, digest[:])
	if err != nil {
		return nil, err
	}
	return &canonical, nil
}

// VerifyPackageDeleteConfirmation checks the fresh scope from the deletion
// transaction. Package-only deletion may omit the token once zero references
// are proven. / R-PKG-13：执行前以事务内最新范围核对确认值。
func VerifyPackageDeleteConfirmation(keys SecretStore, actor uint32, current PackageDeletePreview, confirmation string) error {
	canonical, err := normalizePackageDeletePreview(actor, current)
	if err != nil {
		return err
	}
	if !canonical.Allowed {
		return PackageDeleteError(canonical.Reason)
	}
	if confirmation == "" {
		if canonical.Mode == PackageDeleteOnly {
			return nil
		}
		return PackageDeleteError(PackageDeleteReasonConfirmationRequired)
	}
	if len(confirmation) > maxPackageDeleteConfirmationSize || strings.ContainsAny(confirmation, "\r\n") {
		return PackageDeleteError(PackageDeleteReasonConfirmationInvalid)
	}
	if keys == nil {
		return kerrors.ServiceUnavailable("PACKAGE_DELETE_CONFIRMATION_UNAVAILABLE", "删除确认暂不可用")
	}
	purpose, digest, err := packageDeleteConfirmationScope(actor, canonical)
	if err != nil {
		return err
	}
	confirmed, err := keys.Open(purpose, confirmation)
	if err != nil {
		return PackageDeleteError(PackageDeleteReasonConfirmationInvalid).WithCause(err)
	}
	defer clear(confirmed)
	if len(confirmed) != sha256.Size {
		return PackageDeleteError(PackageDeleteReasonConfirmationInvalid)
	}
	if subtle.ConstantTimeCompare(confirmed, digest[:]) != 1 {
		return PackageDeleteError(PackageDeleteReasonPreviewChanged)
	}
	return nil
}
