package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/app/admin/service/internal/data/ent/notificationchannel"
	"cdn-go/pkg/mailer"
	"cdn-go/pkg/mailtext"
	"context"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/encoding/protojson"
	"math"
	"strconv"
	"strings"
)

const masterSMTPAAD = "master:settings:mail:smtp:password"

func mailDTO(row *ent.CDNSetting) (*pb.MailSetting, error) {
	values := map[string]any{}
	for _, key := range []string{"host", "port", "tlsMode", "username", "from"} {
		if value, ok := row.ValueJSON[key]; ok {
			values[key] = value
		}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	dto := &pb.MailSetting{}
	if err = protojson.Unmarshal(raw, dto); err != nil {
		return nil, err
	}
	dto.Revision = row.Revision
	dto.HasPassword = row.SecretCiphertext != nil
	dto.Configured = biz.ValidateMailSetting(dto) == nil && (dto.GetUsername() == "" || dto.HasPassword)
	return dto, nil
}
func (r *CustomerRepo) mailRow(ctx context.Context) (*ent.CDNSetting, error) {
	return r.client.CDNSetting.Query().Where(cdnsetting.SectionEQ("mail"), cdnsetting.KeyEQ("smtp")).Only(ctx)
}
func (r *CustomerRepo) GetMail(ctx context.Context) (*pb.MailSetting, error) {
	row, err := r.mailRow(ctx)
	if err != nil {
		return nil, err
	}
	dto, err := mailDTO(row)
	if err != nil {
		return nil, err
	}
	if row.SecretCiphertext != nil {
		if r.secrets == nil {
			return nil, biz.CustomerError("MAIL_UNAVAILABLE")
		}
		secret, e := r.secrets.Open(masterSMTPAAD, *row.SecretCiphertext)
		if e != nil {
			return nil, e
		}
		defer clear(secret)
		if len(secret) >= 4 {
			dto.PasswordLastFour = string(secret[len(secret)-4:])
		}
	}
	return dto, nil
}
func (r *CustomerRepo) UpdateMail(ctx context.Context, req *pb.UpdateMailSettingRequest) (result *pb.MailSetting, err error) {
	if req == nil || req.Data == nil || r.secrets == nil {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	fields, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "host", "port", "tls_mode", "username", "from", "password")
	if err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		q := tx.CDNSetting.Query().Where(cdnsetting.SectionEQ("mail"), cdnsetting.KeyEQ("smtp"))
		if r.driver == "postgres" {
			q.ForUpdate()
		}
		row, e := q.Only(ctx)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.CustomerError("CONFLICT_REVISION")
		}
		current, e := mailDTO(row)
		if e != nil {
			return e
		}
		if fields["host"] {
			current.Host = req.Data.Host
		}
		if fields["port"] {
			current.Port = req.Data.Port
		}
		if fields["tls_mode"] {
			current.TlsMode = req.Data.TlsMode
		}
		if fields["username"] {
			current.Username = req.Data.Username
		}
		if fields["from"] {
			current.From = req.Data.From
		}
		if e = biz.ValidateMailSetting(current); e != nil {
			return e
		}
		channelID, e := valueJSONUint(row.ValueJSON["channel_id"])
		if e != nil {
			return e
		}
		if channelID == 0 {
			channel, e := tx.NotificationChannel.Create().SetName(brandIn(ctx, tx.Client(), mailtext.LocaleEnUS) + " System SMTP").SetType(notificationchannel.TypeEmail).SetStatus(notificationchannel.StatusOn).Save(ctx)
			if e != nil {
				return e
			}
			channelID = uint64(channel.ID)
		}
		values := map[string]any{"host": current.GetHost(), "port": current.GetPort(), "tlsMode": strings.ToUpper(current.GetTlsMode()), "username": current.GetUsername(), "from": current.GetFrom(), "channel_id": fmt.Sprint(channelID)}
		update := tx.CDNSetting.UpdateOneID(row.ID).SetValueJSON(values).AddRevision(1)
		if fields["password"] {
			if req.Password == nil {
				return biz.CustomerError("INVALID_REQUEST")
			}
			if *req.Password == "" {
				update.ClearSecretCiphertext()
			} else {
				sealed, e := r.secrets.Seal(masterSMTPAAD, []byte(*req.Password))
				if e != nil {
					return e
				}
				update.SetSecretCiphertext(sealed)
			}
		}
		return update.Exec(ctx)
	})
	if err != nil {
		return nil, err
	}
	return r.GetMail(ctx)
}
func valueJSONUint(value any) (uint64, error) {
	if value == nil {
		return 0, nil
	}
	raw, ok := value.(string)
	if !ok {
		return 0, biz.CustomerError("INVALID_SETTINGS")
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 || id > math.MaxUint32 {
		return 0, biz.CustomerError("INVALID_SETTINGS")
	}
	return id, nil
}
func (r *CustomerRepo) ManagedSMTPID(ctx context.Context) (uint32, error) {
	row, err := r.mailRow(ctx)
	if ent.IsNotFound(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	id, err := valueJSONUint(row.ValueJSON["channel_id"])
	return uint32(id), err
}
func (r *CustomerRepo) SMTP(ctx context.Context) (mailer.SmtpConfig, error) {
	row, err := r.mailRow(ctx)
	if err != nil {
		return mailer.SmtpConfig{}, err
	}
	dto, err := mailDTO(row)
	if err != nil {
		return mailer.SmtpConfig{}, err
	}
	if !dto.Configured {
		return mailer.SmtpConfig{}, biz.CustomerError("MAIL_UNAVAILABLE")
	}
	cfg := mailer.SmtpConfig{Host: dto.GetHost(), Port: dto.GetPort(), TlsMode: dto.GetTlsMode(), Username: dto.GetUsername(), From: dto.GetFrom()}
	if row.SecretCiphertext != nil {
		if r.secrets == nil {
			return cfg, biz.CustomerError("MAIL_UNAVAILABLE")
		}
		secret, e := r.secrets.Open(masterSMTPAAD, *row.SecretCiphertext)
		if e != nil {
			return cfg, e
		}
		cfg.Password = string(secret)
		clear(secret)
	}
	return cfg, nil
}

// TestMail only commits a reliable job; only the task process connects to SMTP. / API 仅投递。
func (r *CustomerRepo) TestMail(ctx context.Context, email string) error {
	address, err := biz.NormalizeMasterEmail(email)
	if err != nil {
		return err
	}
	if _, err = r.SMTP(ctx); err != nil {
		return err
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		return r.enqueueMasterMail(ctx, tx, biz.MasterMail{To: address, Subject: brandIn(ctx, tx.Client(), mailtext.LocaleEnUS) + " SMTP test", Body: brandIn(ctx, tx.Client(), mailtext.LocaleEnUS) + " SMTP test message."}, nil)
	})
}
