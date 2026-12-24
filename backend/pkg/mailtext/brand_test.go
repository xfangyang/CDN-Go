package mailtext

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

// M7：邮件使用配置的产品名称；未改名时中文为“羽驿”，英文为“Yuyi”。
func TestM7ConfiguredBrand(t *testing.T) {
	assert.Equal(t, "Yuyi", BrandFor("", LocaleEnUS))
	assert.Equal(t, DefaultBrand, BrandFor(DefaultBrand, LocaleZhCN))
	assert.Equal(t, "Yuyi", BrandFor(DefaultBrand, LocaleEnUS))

	SetBrandResolver(func(context.Context) string { return "Test-only 100%" })
	t.Cleanup(func() { SetBrandResolver(func(context.Context) string { return "" }) })
	title, body := ChannelTestEmail(context.Background(), 1, 2)
	assert.Contains(t, title, "Test-only 100%")
	assert.Contains(t, body, "Test-only 100%")
	assert.NotContains(t, body, "%!")
	title, _ = PasswordResetCode(context.Background(), "000000")
	assert.Contains(t, title, "Test-only 100%")
	assert.NotContains(t, title, "{brand}")
}
