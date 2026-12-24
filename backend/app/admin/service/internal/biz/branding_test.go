package biz

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// M7：上传的 Logo 只接受内容与声明一致的位图，拒绝可携带脚本的 SVG。
func TestM7LogoValidation(t *testing.T) {
	for value, ok := range map[string]bool{
		"":                                    true,
		"/assets/logo.png":                    true,
		"data:image/png;base64,iVBORw0KGgo=":  true,
		"data:image/svg+xml;base64,PHN2Zz4=":  false,
		"data:image/jpeg;base64,iVBORw0KGgo=": false,
		"data:image/png;base64,not base64":    false,
		"data:image/png;base64,":              false,
		"javascript:alert(1)":                 false,
		"data:image/png;base64,iVBORw0KGgo" + strings.Repeat("A", maxLogoDataURL): false,
	} {
		err := ValidateSystemSetting("site", map[string]any{"logo": value})
		require.Equal(t, ok, err == nil, "%.60s", value)
	}
}
