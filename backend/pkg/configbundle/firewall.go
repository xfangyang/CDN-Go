package configbundle

import (
	"bytes"
	"encoding/json"

	"cdn-go/pkg/firewallsetting"
)

// ValidateFirewall checks the bundle's firewall section: today only "cc", the resolved
// 全局 CC 配置 for this node, present when an operator configured it. / §9.12, R-CFG-01
func ValidateFirewall(section map[string]json.RawMessage) error {
	for key, raw := range section {
		if key != "cc" {
			return ErrInvalid
		}
		var cc firewallsetting.CC
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&cc) != nil || decoder.More() || cc.Validate() != nil {
			return ErrInvalid
		}
	}
	return nil
}
