package biz

import (
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/configvalue"
	"cdn-go/pkg/firewallsetting"
	"cdn-go/pkg/nginxsetting"
	"cdn-go/pkg/resourcelimit"
	"encoding/json"
	"unicode/utf8"
)

// ScopedSchema is shared by API validation, persistence and publication. / R-CFG-01.
func ScopedSchema(category string) (configvalue.Schema, error) {
	switch category {
	case "NGINX":
		return nginxsetting.Fields, nil
	case "RESOURCE":
		return resourcelimit.Fields, nil
	case "FIREWALL_CC":
		return firewallsetting.Fields, nil
	case "FIREWALL_WAF":
		return firewallsetting.WAFFields, nil
	case "ERROR_PAGE":
		fields := configvalue.Schema{}
		for _, name := range configbundle.PageNames {
			fields = append(fields, configvalue.Field{Path: name, Kind: "html", Max: 262144, Default: configvalue.Raw(""), Validate: func(raw json.RawMessage) error {
				if !utf8.Valid(raw) {
					return configvalue.ErrInvalid
				}
				return nil
			}})
		}
		return fields, nil
	}
	return nil, ConfigError("INVALID_CATEGORY")
}
func ValidateSettingScope(category, scope string, id uint64) error {
	if _, e := ScopedSchema(category); e != nil {
		return e
	}
	switch scope {
	case "GLOBAL":
		if id == 0 {
			return nil
		}
	case "AREA":
		if ValidNodeID(id) {
			return nil
		}
	case "NODE":
		if category != "RESOURCE" && ValidNodeID(id) {
			return nil
		}
	}
	return ConfigError("INVALID_SCOPE")
}
func ResolveScoped(category string, layers ...map[string]json.RawMessage) (map[string]json.RawMessage, map[string]int, error) {
	schema, e := ScopedSchema(category)
	if e != nil {
		return nil, nil, e
	}
	if category == "NGINX" {
		if _, e = nginxsetting.Resolve(layers...); e != nil {
			return nil, nil, ConfigError("INVALID_VALUE")
		}
	}
	if category == "RESOURCE" {
		return resourcelimit.Resolve(layers...)
	}
	if category == "FIREWALL_CC" {
		if _, e = firewallsetting.Resolve(layers...); e != nil {
			return nil, nil, ConfigError("INVALID_VALUE")
		}
	}
	if category == "FIREWALL_WAF" {
		if _, e = firewallsetting.ResolveWAF(layers...); e != nil {
			return nil, nil, ConfigError("INVALID_VALUE")
		}
	}
	return schema.Resolve(layers...)
}

// LegacyNodeOverrides preserves null/empty clearing while strictly checking nonempty values. / U-048.
func LegacyNodeOverrides(cacheDir, logDir *string, cacheSize *uint64) (map[string]json.RawMessage, error) {
	v := map[string]json.RawMessage{}
	if cacheDir != nil && *cacheDir != "" {
		v["cache_dir"] = configvalue.Raw(*cacheDir)
	}
	if logDir != nil && *logDir != "" {
		v["log_dir"] = configvalue.Raw(*logDir)
	}
	if cacheSize != nil {
		v["proxy_cache_max_size"] = configvalue.Raw(*cacheSize)
	}
	if _, e := nginxsetting.Fields.Flatten(v); e != nil {
		return nil, NodeError("INVALID_NODE_SETTING")
	}
	return v, nil
}
