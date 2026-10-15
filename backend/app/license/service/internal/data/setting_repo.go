package data

import (
	pb "cdn-go/api/gen/go/license/service/v1"
	"cdn-go/app/license/service/internal/biz"
	"cdn-go/app/license/service/internal/data/ent"
	"cdn-go/app/license/service/internal/data/ent/setting"
	"cdn-go/pkg/mailer"
	"context"
	"crypto/rand"
	"encoding/json"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const storeSettingsKey = "store-settings-v1"

func settingsDTO(row *ent.Setting) (*pb.StoreSetting, error) {
	d := &pb.StoreSetting{Title: "CDN-Go", Description: "CDN software licensing"}
	if row == nil {
		return d, nil
	}
	raw, err := json.Marshal(row.PublicValue)
	if err != nil {
		return nil, err
	}
	if err = protojson.Unmarshal(raw, d); err != nil {
		return nil, err
	}
	d.Revision = row.Revision
	d.SmtpPassword = ""
	d.SmtpPasswordSet = row.SecretCiphertext != nil
	return d, nil
}
func (r *StoreRepo) StoreSettings(ctx context.Context) (*pb.StoreSetting, error) {
	row, err := r.data.Client.Setting.Query().Where(setting.KeyEQ(storeSettingsKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return settingsDTO(nil)
	}
	if err != nil {
		return nil, err
	}
	return settingsDTO(row)
}
func (r *StoreRepo) SaveStoreSettings(ctx context.Context, actor uint64, request *pb.StoreSetting) (result *pb.StoreSetting, err error) {
	if err = biz.ValidateStoreSetting(request); err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		if err := advisory(ctx, tx, "license:store-settings"); err != nil {
			return err
		}
		row, e := tx.Setting.Query().Where(setting.KeyEQ(storeSettingsKey)).ForUpdate().Only(ctx)
		if ent.IsNotFound(e) {
			if request.Revision != 0 {
				return biz.AdminError("CONFLICT_REVISION")
			}
			row, e = tx.Setting.Create().SetKey(storeSettingsKey).Save(ctx)
		} else if e == nil && request.Revision != row.Revision {
			return biz.AdminError("CONFLICT_REVISION")
		}
		if e != nil {
			return e
		}
		d := proto.Clone(request).(*pb.StoreSetting)
		d.Revision = 0
		d.SmtpPassword = ""
		d.SmtpPasswordSet = false
		raw, e := protojson.Marshal(d)
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(raw, &value); e != nil {
			return e
		}
		u := tx.Setting.UpdateOneID(row.ID).SetPublicValue(value).AddRevision(1)
		if request.SmtpPassword != "" {
			cipher, e := r.data.secrets.Encrypt(biz.SecretRef{Purpose: biz.SettingSecret, ID: row.ID}, []byte(request.SmtpPassword))
			if e != nil {
				return e
			}
			u.SetSecretCiphertext(cipher)
		}
		row, e = u.Save(ctx)
		if e != nil {
			return e
		}
		result, e = settingsDTO(row)
		if e != nil {
			return e
		}
		return audit(ctx, tx, actor, "store:settings", "", 0, 0, map[string]string{"smtp_password_changed": boolString(request.SmtpPassword != "")})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
func (r *StoreRepo) smtpConfig(ctx context.Context, tx *ent.Tx) (*mailer.SmtpConfig, error) {
	row, err := tx.Setting.Query().Where(setting.KeyEQ(storeSettingsKey)).Only(ctx)
	if err != nil {
		return nil, readError(err)
	}
	d, err := settingsDTO(row)
	if err != nil {
		return nil, err
	}
	if d.SmtpHost == "" {
		return nil, biz.AdminError("UNAVAILABLE")
	}
	password := ""
	if row.SecretCiphertext != nil {
		b, err := r.data.secrets.Decrypt(biz.SecretRef{Purpose: biz.SettingSecret, ID: row.ID}, *row.SecretCiphertext)
		if err != nil {
			return nil, err
		}
		password = string(b)
		clear(b)
	}
	return &mailer.SmtpConfig{Host: d.SmtpHost, Port: d.SmtpPort, Username: d.SmtpUsername, Password: password, From: d.SmtpFrom, TlsMode: d.SmtpTlsMode}, nil
}

// A separate generated key and audience prevent seller/store session interchange.
// 每个门户独立生成并加密保存会话密钥。
func (r *StoreRepo) StoreSessionKey(ctx context.Context) (key []byte, err error) {
	err = r.transaction(ctx, func(tx *ent.Tx) error {
		if err := advisory(ctx, tx, "license:store-session-key-v1"); err != nil {
			return err
		}
		row, e := tx.Setting.Query().Where(setting.KeyEQ("store-session-key-v1")).Only(ctx)
		if ent.IsNotFound(e) {
			key = make([]byte, 32)
			if _, e = rand.Read(key); e != nil {
				return e
			}
			row, e = tx.Setting.Create().SetKey("store-session-key-v1").Save(ctx)
			if e != nil {
				return e
			}
			cipher, e := r.data.secrets.Encrypt(biz.SecretRef{Purpose: biz.SettingSecret, ID: row.ID}, key)
			if e != nil {
				return e
			}
			return tx.Setting.UpdateOneID(row.ID).SetSecretCiphertext(cipher).Exec(ctx)
		}
		if e != nil {
			return e
		}
		if row.SecretCiphertext == nil {
			return biz.AdminError("UNAVAILABLE")
		}
		key, e = r.data.secrets.Decrypt(biz.SecretRef{Purpose: biz.SettingSecret, ID: row.ID}, *row.SecretCiphertext)
		return e
	})
	if err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}
