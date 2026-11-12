package agentproto

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"math"
	"net/netip"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

var capabilityPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func Encode(m proto.Message) ([]byte, error) {
	return (protojson.MarshalOptions{UseProtoNames: true}).Marshal(m)
}
func Decode(raw []byte, m proto.Message) error {
	if len(raw) > MaxBodyBytes {
		return ErrInvalid
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(raw, m); err != nil {
		return ErrInvalid
	}
	return nil
}
func CredentialHash(raw []byte) string { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func ValidToken(raw string) bool {
	value, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(value) == 32 && base64.RawURLEncoding.EncodeToString(value) == raw
}

// MainIPv4 never discovers or substitutes an address. / U-040：显式地址可以是 NAT/EIP 或受控内网。
func MainIPv4(raw string) (string, error) {
	a, err := netip.ParseAddr(raw)
	if err != nil || !a.Is4() || !a.IsGlobalUnicast() || a.IsLoopback() || a.IsLinkLocalUnicast() || raw != a.String() {
		return "", ErrInvalid
	}
	return a.String(), nil
}
func validUUID(raw string) bool {
	u, err := uuid.Parse(raw)
	return err == nil && u != uuid.Nil && u.String() == raw
}
func ValidateCapabilities(capabilities []string, versions []uint32) error {
	if len(capabilities) > 64 || len(versions) == 0 || len(versions) > 16 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, c := range capabilities {
		if !capabilityPattern.MatchString(c) || seen[c] {
			return ErrInvalid
		}
		seen[c] = true
	}
	prior := map[uint32]bool{}
	for _, v := range versions {
		if v == 0 || prior[v] {
			return ErrInvalid
		}
		prior[v] = true
	}
	return nil
}
func ValidateRegister(r *pb.RegisterRequest) error {
	if r == nil || !ValidToken(r.InstallToken) || !validUUID(r.InstallationId) || !validUUID(r.RegistrationRequestId) || len(r.Credential) != CredentialBytes || len(r.Hostname) == 0 || len(r.Hostname) > 100 || strings.TrimSpace(r.Hostname) != r.Hostname || strings.ContainsAny(r.Hostname, "\x00\r\n") || r.Os != "linux" || r.Arch != "amd64" || !validVersion(r.AgentVersion) || !validVersion(r.OpenrestyVersion) {
		return ErrInvalid
	}
	if _, err := MainIPv4(r.MainIp); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, ip := range r.Ips {
		a, err := netip.ParseAddr(ip)
		if err != nil || a.Zone() != "" || ip != a.String() || seen[ip] {
			return ErrInvalid
		}
		seen[ip] = true
	}
	return ValidateCapabilities(r.Capabilities, r.SupportedSchemaVersions)
}
func validVersion(s string) bool {
	return len(s) > 0 && len(s) <= 128 && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n")
}
func ValidateHeartbeat(r *pb.HeartbeatRequest) error {
	if r == nil || r.AppliedVersion > math.MaxInt64 || !validVersion(r.AgentVersion) || !validVersion(r.OpenrestyVersion) {
		return ErrInvalid
	}
	if err := ValidateCapabilities(r.Capabilities, r.SupportedSchemaVersions); err != nil {
		return err
	}
	m := r.Metrics
	if m == nil || math.IsNaN(m.CpuPercent) || math.IsInf(m.CpuPercent, 0) || m.CpuPercent < 0 || m.CpuPercent > 100 || math.IsNaN(m.LoadOne) || math.IsInf(m.LoadOne, 0) || m.LoadOne < 0 || m.MemoryUsedBytes > m.MemoryTotalBytes || m.DiskUsedBytes > m.DiskTotalBytes {
		return ErrInvalid
	}
	for _, v := range []uint64{m.MemoryTotalBytes, m.MemoryUsedBytes, m.DiskTotalBytes, m.DiskUsedBytes, m.Connections, m.NetworkReceivedBytes, m.NetworkSentBytes} {
		if v > math.MaxInt64 {
			return ErrInvalid
		}
	}
	if m.SampledAt != nil && (m.SampledAt.CheckValid() != nil || m.SampledAt.Seconds <= 0 || !validUUID(m.BootId)) {
		return ErrInvalid
	}
	if m.SampledAt == nil && (m.BootId != "" || m.NetworkReceivedBps != nil || m.NetworkSentBps != nil || m.NetworkIntervalMs != 0 || m.NetworkCounterReset) {
		return ErrInvalid
	}
	if (m.NetworkReceivedBps == nil) != (m.NetworkSentBps == nil) {
		return ErrInvalid
	}
	if m.NetworkReceivedBps != nil {
		if m.NetworkCounterReset || m.NetworkIntervalMs == 0 || m.NetworkIntervalMs > math.MaxInt64 {
			return ErrInvalid
		}
		for _, v := range []float64{*m.NetworkReceivedBps, *m.NetworkSentBps} {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > math.MaxInt64 {
				return ErrInvalid
			}
		}
	} else if m.NetworkIntervalMs != 0 {
		return ErrInvalid
	}
	return ValidatePackageActivity(r.AppliedVersion, r.PackageActivity)
}
func Online(lastUnixNano, nowUnixNano int64) bool {
	return lastUnixNano > 0 && nowUnixNano >= lastUnixNano && nowUnixNano-lastUnixNano <= int64(OfflineAfter)
}
