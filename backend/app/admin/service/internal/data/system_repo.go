package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/pkg/mailtext"
	"context"
	"encoding/json"
	"fmt"
	"github.com/tx7do/go-utils/stringcase"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
	"maps"
	"slices"
)

// SystemRepo shares the established transaction, keyring and SMTP source. / 不创建平行凭据来源。
type SystemRepo struct {
	*CustomerRepo
	Arrears                 *ArrearsProjection
	portalAdmin, portalUser string
}

// SetPortalDomains receives the validated, immutable listener configuration. / U-029：不从数据库域名值建立实际入口。
func (r *SystemRepo) SetPortalDomains(admin, user string) { r.portalAdmin, r.portalUser = admin, user }

func NewSystemRepo(customers *CustomerRepo) *SystemRepo { return &SystemRepo{CustomerRepo: customers} }
func initializeSystemSettings(ctx context.Context, tx *ent.Tx) error {
	defaults := map[string]map[string]any{
		"site":      {"name": mailtext.DefaultBrand, "timeZone": "Asia/Shanghai", "logo": "", "adminDomain": "", "userDomain": ""},
		"retention": {}, "sms": {"provider": "", "sender": ""}, "notification": {"templates": map[string]any{}}, "misc": {"arrearsStopEnabled": false},
		"acme": {"email": "", "zerosslEabKid": ""},
	}
	for section, values := range defaults {
		if err := tx.CDNSetting.CreateBulk(tx.CDNSetting.Create().SetSection(section).SetKey("default").SetValueJSON(values)).OnConflictColumns(cdnsetting.FieldSection, cdnsetting.FieldKey).DoNothing().Exec(ctx); err != nil {
			return err
		}
	}
	// The former built-in name was never chosen by an operator; replace it once.
	row, err := tx.CDNSetting.Query().Where(cdnsetting.SectionEQ("site"), cdnsetting.KeyEQ("default")).Only(ctx)
	if err != nil {
		return err
	}
	if row.ValueJSON["name"] == "CDN-Go" {
		values := maps.Clone(row.ValueJSON)
		values["name"] = mailtext.DefaultBrand
		return tx.CDNSetting.UpdateOneID(row.ID).SetValueJSON(values).AddRevision(1).Exec(ctx)
	}
	return nil
}
func (r *SystemRepo) GetSection(ctx context.Context, section string) (*pb.SystemSetting, error) {
	result := &pb.SystemSetting{Section: section}
	var values map[string]any
	switch section {
	case "user":
		cfg, err := r.GetRegistration(ctx)
		if err != nil {
			return nil, err
		}
		result.Revision = cfg.Revision
		values = map[string]any{"enabled": cfg.Enabled, "defaultUserGroupId": fmt.Sprint(cfg.DefaultUserGroupId), "emailVerificationRequired": true}
	case "mail":
		cfg, err := r.GetMail(ctx)
		if err != nil {
			return nil, err
		}
		result.Revision = cfg.Revision
		result.HasSecret = cfg.HasPassword
		result.SecretLastFour = cfg.PasswordLastFour
		values = map[string]any{"host": cfg.GetHost(), "port": float64(cfg.GetPort()), "tlsMode": cfg.GetTlsMode(), "username": cfg.GetUsername(), "from": cfg.GetFrom(), "configured": cfg.Configured}
	default:
		if !slices.Contains(biz.SystemSections, section) {
			return nil, biz.CustomerError("INVALID_SETTING_SECTION")
		}
		row, err := r.client.CDNSetting.Query().Where(cdnsetting.SectionEQ(section), cdnsetting.KeyEQ("default")).Only(ctx)
		if err != nil {
			return nil, err
		}
		result.Revision = row.Revision
		values = row.ValueJSON
		if section == "site" {
			values = maps.Clone(values)
			values["adminDomain"], values["userDomain"] = r.portalAdmin, r.portalUser
		}
		result.HasSecret = row.SecretCiphertext != nil
		if row.SecretCiphertext != nil {
			raw, err := r.secrets.Open("master:settings:"+section+":secret", *row.SecretCiphertext)
			if err != nil {
				return nil, err
			}
			if len(raw) >= 4 {
				result.SecretLastFour = string(raw[len(raw)-4:])
			}
			clear(raw)
		}
	}
	converted, err := structpb.NewStruct(values)
	if err != nil {
		return nil, err
	}
	result.Values = converted
	return result, nil
}
func (r *SystemRepo) UpdateSection(ctx context.Context, req *pb.UpdateSystemSettingRequest) (*pb.SystemSetting, error) {
	if req == nil || req.Data == nil || req.Data.Values == nil || req.Revision == 0 || (req.Data.Section != "" && req.Data.Section != req.Section) {
		return nil, biz.CustomerError("INVALID_REQUEST")
	}
	values := req.Data.Values.AsMap()
	if req.Section == "site" {
		for _, field := range []string{"adminDomain", "userDomain"} {
			if _, exists := values[field]; exists {
				return nil, biz.CustomerError("INVALID_SETTING_FIELD")
			}
		}
		for _, field := range req.GetUpdateMask().GetPaths() {
			if field == "admin_domain" || field == "user_domain" || field == "adminDomain" || field == "userDomain" {
				return nil, biz.CustomerError("INVALID_SETTING_FIELD")
			}
		}
	}
	if !slices.Contains(biz.SystemSections, req.Section) || (req.Secret != nil && req.Section != "mail" && !slices.Contains(biz.SecretSections, req.Section)) || (req.Secret != nil && len(*req.Secret) > 32768) {
		return nil, biz.CustomerError("INVALID_SETTING_SECTION")
	}
	if req.Section == "user" {
		if len(values) != 1 {
			return nil, biz.CustomerError("INVALID_SETTING_FIELD")
		}
		enabled, ok := values["enabled"].(bool)
		if !ok {
			return nil, biz.CustomerError("INVALID_SETTING_FIELD")
		}
		if _, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "enabled"); err != nil {
			return nil, err
		}
		if _, err := r.UpdateRegistration(ctx, &pb.UpdateRegistrationSettingRequest{Data: &pb.RegistrationSetting{Enabled: enabled}, UpdateMask: req.UpdateMask, Revision: req.Revision}); err != nil {
			return nil, err
		}
		return r.GetSection(ctx, req.Section)
	}
	if req.Section == "mail" {
		raw, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		dto := &pb.MailSetting{}
		if err = protojson.Unmarshal(raw, dto); err != nil {
			return nil, biz.CustomerError("INVALID_SETTING_FIELD")
		}
		if _, err = r.UpdateMail(ctx, &pb.UpdateMailSettingRequest{Data: dto, Password: req.Secret, UpdateMask: req.UpdateMask, Revision: req.Revision}); err != nil {
			return nil, err
		}
		return r.GetSection(ctx, req.Section)
	}
	keys := append(biz.SystemSettingKeys(req.Section), "secret")
	allowed := make([]string, len(keys))
	for i, key := range keys {
		allowed[i] = stringcase.ToSnakeCase(key)
	}
	mask, err := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), allowed...)
	if err != nil {
		return nil, err
	}
	// FieldMask uses proto snake_case; Struct values retain their approved JSON keys.
	fields := make(map[string]bool, len(mask))
	for _, key := range keys {
		if mask[stringcase.ToSnakeCase(key)] {
			fields[key] = true
		}
	}
	if req.Secret != nil && (!slices.Contains(biz.SecretSections, req.Section) || !fields["secret"]) {
		return nil, biz.CustomerError("INVALID_SETTING_FIELD")
	}
	if fields["secret"] && (!slices.Contains(biz.SecretSections, req.Section) || req.Secret == nil) {
		return nil, biz.CustomerError("INVALID_SETTING_FIELD")
	}
	for key := range values {
		if !fields[key] {
			return nil, biz.CustomerError("INVALID_SETTING_FIELD")
		}
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		updateArrears := req.Section == "misc" && fields["arrearsStopEnabled"] && r.Arrears != nil
		if updateArrears {
			if r.License != nil {
				if e := r.License.CheckWriteClient(ctx, tx.Client()); e != nil {
					return e
				}
			}
			if e := r.Arrears.nodes.lockInventoryTx(ctx, tx); e != nil {
				return e
			}
		}
		q := tx.CDNSetting.Query().Where(cdnsetting.SectionEQ(req.Section), cdnsetting.KeyEQ("default"))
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
		previousArrears, _ := row.ValueJSON["arrearsStopEnabled"].(bool)
		next := row.ValueJSON
		for key := range fields {
			if key == "secret" {
				continue
			}
			value, ok := values[key]
			if !ok {
				return biz.CustomerError("INVALID_SETTING_FIELD")
			}
			next[key] = value
		}
		validationValues := next
		if req.Section == "site" {
			validationValues = maps.Clone(next)
			delete(validationValues, "adminDomain")
			delete(validationValues, "userDomain")
		}
		if e = biz.ValidateSystemSetting(req.Section, validationValues); e != nil {
			return e
		}
		update := tx.CDNSetting.UpdateOneID(row.ID).SetValueJSON(next).AddRevision(1)
		if fields["secret"] {
			if *req.Secret == "" {
				update.ClearSecretCiphertext()
			} else {
				sealed, e := r.secrets.Seal("master:settings:"+req.Section+":secret", []byte(*req.Secret))
				if e != nil {
					return e
				}
				update.SetSecretCiphertext(sealed)
			}
		}
		if e = update.Exec(ctx); e != nil {
			return e
		}
		enabled, _ := next["arrearsStopEnabled"].(bool)
		if updateArrears && enabled != previousArrears {
			return r.Arrears.ApplySettingTx(ctx, tx, enabled)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return r.GetSection(ctx, req.Section)
}
