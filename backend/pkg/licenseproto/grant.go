package licenseproto

import (
	"encoding/json"
	"math"
	"net/netip"
	"regexp"
	"time"
	"unicode/utf8"
)

// Error 是不含请求秘密的稳定协议原因。 / Error is a stable protocol reason without request secrets.
type Error string

func (e Error) Error() string { return string(e) }

const (
	ErrInvalid       Error = "LICENSE_PROTOCOL_INVALID"
	ErrSchema        Error = "LICENSE_SCHEMA_UNSUPPORTED"
	ErrSignature     Error = "LICENSE_SIGNATURE_INVALID"
	ErrKey           Error = "LICENSE_KEY_INVALID"
	ErrTimestamp     Error = "LICENSE_TIMESTAMP_INVALID"
	ErrReplay        Error = "LICENSE_NONCE_REPLAY"
	ErrNonceStore    Error = "LICENSE_NONCE_UNAVAILABLE"
	ErrMachineID     Error = "LICENSE_MACHINE_ID_UNAVAILABLE"
	GrantPurpose           = "cdn-go-license-grant-v1\n"
	MaxDocumentBytes       = 1 << 20
)

var (
	uuidPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	hashPattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
)

// Grant 使用整数和显式 UTC 秒字符串，避免浮点与隐式时间截断。 / Grant avoids floats and implicit timestamp truncation.
type Grant struct {
	Schema            string   `json:"schema"`
	LicenseID         uint64   `json:"license_id,string"`
	CustomerName      string   `json:"customer_name"`
	DeploymentID      string   `json:"deployment_id"`
	BoundIP           string   `json:"bound_ip"`
	MachineCodeHash   string   `json:"machine_code_hash"`
	NodeLimit         int32    `json:"node_limit"`
	Features          []string `json:"features"`
	ValidFrom         string   `json:"valid_from"`
	ExpiresAt         string   `json:"expires_at"`
	GraceDays         int32    `json:"grace_days"`
	OfflineLeaseUntil string   `json:"offline_lease_until"`
	IssuedAt          string   `json:"issued_at"`
	BindingGeneration uint64   `json:"binding_generation,string"`
}

var grantFields = []string{"schema", "license_id", "customer_name", "deployment_id", "bound_ip", "machine_code_hash", "node_limit", "features", "valid_from", "expires_at", "grace_days", "offline_lease_until", "issued_at", "binding_generation"}

func validUUID(s string) bool {
	return uuidPattern.MatchString(s) && s != "00000000-0000-0000-0000-000000000000"
}

func protocolTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || t.Year() < 1 || t.Format("2006-01-02T15:04:05Z") != s {
		return time.Time{}, ErrInvalid
	}
	return t, nil
}

// Validate 只检查格式和内部时间关系，不读取当前时间或裁定宽限状态。 / Validate checks structure, not current entitlement.
func (g Grant) Validate() error {
	if g.Schema != "v1" {
		return ErrSchema
	}
	if g.LicenseID == 0 || g.LicenseID > math.MaxInt64 || g.BindingGeneration == 0 || g.BindingGeneration > math.MaxInt64 || !validUUID(g.DeploymentID) {
		return ErrInvalid
	}
	ip, err := netip.ParseAddr(g.BoundIP)
	if err != nil || ip.Zone() != "" || ip.Unmap().String() != g.BoundIP {
		return ErrInvalid
	}
	if g.CustomerName == "" || !utf8.ValidString(g.CustomerName) || !hashPattern.MatchString(g.MachineCodeHash) || g.NodeLimit <= 0 || g.GraceDays < 0 || g.Features == nil {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(g.Features))
	for _, feature := range g.Features {
		if feature == "" || !utf8.ValidString(feature) || seen[feature] {
			return ErrInvalid
		}
		seen[feature] = true
	}
	from, err := protocolTime(g.ValidFrom)
	if err != nil {
		return err
	}
	expires, err := protocolTime(g.ExpiresAt)
	if err != nil {
		return err
	}
	issued, err := protocolTime(g.IssuedAt)
	if err != nil {
		return err
	}
	lease, err := protocolTime(g.OfflineLeaseUntil)
	if err != nil {
		return err
	}
	if !expires.After(from) || issued.Before(from) || !lease.After(issued) {
		return ErrInvalid
	}
	return nil
}

// DecodeGrant 拒绝缺字段、重复键、未知字段和宽松的数字编码。 / DecodeGrant rejects ambiguous wire encodings.
func DecodeGrant(raw []byte) (Grant, error) {
	fields, err := strictObject(raw, grantFields)
	if err != nil {
		return Grant{}, err
	}
	for _, name := range []string{"license_id", "binding_generation"} {
		var value string
		if json.Unmarshal(fields[name], &value) != nil || !decimalPattern.MatchString(value) {
			return Grant{}, ErrInvalid
		}
	}
	var g Grant
	if json.Unmarshal(raw, &g) != nil {
		return Grant{}, ErrInvalid
	}
	if err = g.Validate(); err != nil {
		return Grant{}, err
	}
	return g, nil
}
