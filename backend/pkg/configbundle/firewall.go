package configbundle

import (
	"bytes"
	"encoding/json"

	"cdn-go/pkg/firewallsetting"
)

// ValidateFirewall checks the bundle's firewall section: "cc", the resolved 全局 CC 配置 for
// this node, and "waf", the resolved 全局 WAF 配置, each present when an operator configured it.
// / §9.12, §9.14, R-CFG-01
func ValidateFirewall(section map[string]json.RawMessage) error {
	for key, raw := range section {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		switch key {
		case "cc":
			var cc firewallsetting.CC
			if decoder.Decode(&cc) != nil || decoder.More() || cc.Validate() != nil {
				return ErrInvalid
			}
		case "waf":
			var waf firewallsetting.WAF
			if decoder.Decode(&waf) != nil || decoder.More() || waf.Validate() != nil {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}
