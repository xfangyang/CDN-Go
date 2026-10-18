package data

import (
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/usermfafactor"
	appViewer "cdn-go/pkg/entgo/viewer"
	"context"
	"encoding/base32"
	"fmt"
	"strings"
)

// MigrateLegacyTOTP reseals old factors without resetting accounts or disabling MFA.
// CAS makes retries safe; a partial conversion cannot downgrade already encrypted rows.
func (r *UserMfaFactorRepo) MigrateLegacyTOTP(ctx context.Context, decode func(string) (string, error)) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	if r.secrets == nil || decode == nil {
		return fmt.Errorf("TOTP conversion dependencies unavailable")
	}
	var last uint32
	for {
		rows, err := r.entClient.Client().UserMfaFactor.Query().Where(usermfafactor.MethodEQ(usermfafactor.MethodTotp), usermfafactor.IDGT(last)).Order(ent.Asc(usermfafactor.FieldID)).Limit(100).All(ctx)
		if err != nil {
			return fmt.Errorf("read TOTP conversion batch")
		}
		for _, row := range rows {
			last = row.ID
			if row.SecretHash == nil || row.UserID == nil {
				return fmt.Errorf("TOTP conversion owner or secret is missing")
			}
			var tid uint32
			if row.TenantID != nil {
				tid = *row.TenantID
			}
			purpose := fmt.Sprintf("master:totp:%d:%d", tid, *row.UserID)
			if strings.HasPrefix(*row.SecretHash, "enc:v1:") {
				plain, err := r.secrets.Open(purpose, *row.SecretHash)
				clear(plain)
				if err != nil {
					return fmt.Errorf("TOTP keyring cannot decrypt existing factor")
				}
				continue
			}
			plain, err := decode(*row.SecretHash)
			if err != nil {
				return err
			}
			raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(plain))
			clear(raw)
			if err != nil || plain == "" {
				return fmt.Errorf("legacy TOTP secret is invalid")
			}
			cipher, err := r.secrets.Seal(purpose, []byte(plain))
			if err != nil {
				return fmt.Errorf("encrypt converted TOTP factor")
			}
			if _, err = r.entClient.Client().UserMfaFactor.Update().Where(usermfafactor.IDEQ(row.ID), usermfafactor.SecretHashEQ(*row.SecretHash)).SetSecretHash(cipher).Save(ctx); err != nil {
				return fmt.Errorf("save converted TOTP factor")
			}
		}
		if len(rows) < 100 {
			return nil
		}
	}
}
