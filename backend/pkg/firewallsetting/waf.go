package firewallsetting

import (
	"encoding/json"

	"cdn-go/pkg/configvalue"
)

// WAFLimitNames are the per-request limits of 全局配置 → WAF (§9.14), in the order of the table.
// Their names are the keys the node's cdn.waf.limits reads.
var WAFLimitNames = []string{"param_checks", "request_checks", "detections", "json_fields", "json_total", "json_depth",
	"json_item_bytes", "json_body_bytes", "form_fields", "scan_bytes"}

// wafLimits holds the recommended value and the upper bound of each limit. A value over the
// bound is refused so one typo cannot switch the check off.
var wafLimits = map[string][2]int64{
	"param_checks":    {1024, 1_000_000},
	"request_checks":  {4096, 10_000_000},
	"detections":      {8192, 10_000_000},
	"json_fields":     {512, 10_000_000},
	"json_total":      {8192, 10_000_000},
	"json_depth":      {64, 1000},
	"json_item_bytes": {262_144, 1 << 30},
	"json_body_bytes": {1_048_576, 1 << 30},
	"form_fields":     {128, 1_000_000},
	"scan_bytes":      {16_777_216, 1 << 30},
}

// WAFFields is the 全局 WAF 配置: the master switch and the limits (category FIREWALL_WAF).
var WAFFields = func() configvalue.Schema {
	out := configvalue.Schema{{Path: "enabled", Kind: "boolean", Default: configvalue.Raw(true)}}
	for _, name := range WAFLimitNames {
		out = append(out, integer("limits."+name, 1, wafLimits[name][1], wafLimits[name][0]))
	}
	return out
}()

// WAFLimits is what a node enforces per request.
type WAFLimits struct {
	ParamChecks   int `json:"param_checks"`
	RequestChecks int `json:"request_checks"`
	Detections    int `json:"detections"`
	JSONFields    int `json:"json_fields"`
	JSONTotal     int `json:"json_total"`
	JSONDepth     int `json:"json_depth"`
	JSONItemBytes int `json:"json_item_bytes"`
	JSONBodyBytes int `json:"json_body_bytes"`
	FormFields    int `json:"form_fields"`
	ScanBytes     int `json:"scan_bytes"`
}

// WAF is the resolved global WAF configuration a node enforces (`firewall.waf`).
type WAF struct {
	Enabled bool      `json:"enabled"`
	Limits  WAFLimits `json:"limits"`
}

// ResolveWAF merges layers (global, area, node) over the defaults. / R-CFG-01
func ResolveWAF(layers ...map[string]json.RawMessage) (WAF, error) {
	values, _, err := WAFFields.Resolve(layers...)
	if err != nil {
		return WAF{}, ErrInvalid
	}
	flat, err := WAFFields.Flatten(values)
	if err != nil {
		return WAF{}, ErrInvalid
	}
	number := func(name string) int {
		n, _ := configvalue.Number(flat["limits."+name], 1, wafLimits[name][1])
		return int(n)
	}
	return WAF{Enabled: string(flat["enabled"]) == "true", Limits: WAFLimits{
		ParamChecks: number("param_checks"), RequestChecks: number("request_checks"), Detections: number("detections"),
		JSONFields: number("json_fields"), JSONTotal: number("json_total"), JSONDepth: number("json_depth"),
		JSONItemBytes: number("json_item_bytes"), JSONBodyBytes: number("json_body_bytes"), FormFields: number("form_fields"),
		ScanBytes: number("scan_bytes")}}, nil
}

// Validate checks a resolved value, as a node receives it.
func (w WAF) Validate() error {
	for name, value := range map[string]int{"param_checks": w.Limits.ParamChecks, "request_checks": w.Limits.RequestChecks,
		"detections": w.Limits.Detections, "json_fields": w.Limits.JSONFields, "json_total": w.Limits.JSONTotal,
		"json_depth": w.Limits.JSONDepth, "json_item_bytes": w.Limits.JSONItemBytes, "json_body_bytes": w.Limits.JSONBodyBytes,
		"form_fields": w.Limits.FormFields, "scan_bytes": w.Limits.ScanBytes} {
		if value < 1 || int64(value) > wafLimits[name][1] {
			return ErrInvalid
		}
	}
	return nil
}
