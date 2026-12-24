package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cdnsetting"
	"cdn-go/pkg/mailtext"
	"context"
	"log/slog"
)

// Branding exposes only the two public fields of the site settings.
func (r *SystemRepo) Branding(ctx context.Context) (*pb.Branding, error) {
	return readBranding(ctx, r.client)
}

// BrandName feeds mail texts; an unreadable setting falls back to the built-in name.
func (r *SystemRepo) BrandName(ctx context.Context) string {
	branding, err := readBranding(ctx, r.client)
	if err != nil {
		slog.WarnContext(ctx, "read branding", "error", err)
		return ""
	}
	return branding.GetName()
}

func readBranding(ctx context.Context, client *ent.Client) (*pb.Branding, error) {
	row, err := client.CDNSetting.Query().Where(cdnsetting.SectionEQ("site"), cdnsetting.KeyEQ("default")).Only(ctx)
	if ent.IsNotFound(err) {
		return &pb.Branding{Name: mailtext.DefaultBrand}, nil
	}
	if err != nil {
		return nil, err
	}
	name, _ := row.ValueJSON["name"].(string)
	logo, _ := row.ValueJSON["logo"].(string)
	return &pb.Branding{Name: name, Logo: logo}, nil
}

// brandIn reads through the caller's client so that it can run inside a transaction.
func brandIn(ctx context.Context, client *ent.Client, locale mailtext.Locale) string {
	name := ""
	if branding, err := readBranding(ctx, client); err == nil {
		name = branding.GetName()
	} else {
		slog.WarnContext(ctx, "read branding", "error", err)
	}
	return mailtext.BrandFor(name, locale)
}
