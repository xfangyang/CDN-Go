package monitorproto

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

var capabilityPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func ValidUUID(raw string) bool {
	v, e := uuid.Parse(raw)
	return e == nil && v != uuid.Nil && v.String() == raw
}
func validText(raw string, maximum int) bool {
	return len(raw) > 0 && len(raw) <= maximum && strings.TrimSpace(raw) == raw && !strings.ContainsAny(raw, "\x00\r\n")
}
func ValidID(v uint64) bool { return v > 0 && v <= math.MaxInt64 }
func ValidateCapabilities(values []string) error {
	if len(values) == 0 || len(values) > 64 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !capabilityPattern.MatchString(v) || seen[v] {
			return ErrInvalid
		}
		seen[v] = true
	}
	return nil
}
func ValidateRuntime(r *pb.RuntimeParameters) error {
	if r == nil || r.HeartbeatIntervalSeconds == 0 || r.HeartbeatIntervalSeconds > 60 || r.PollIntervalSeconds == 0 || r.PollIntervalSeconds > 3600 || r.RequestTimeoutMs == 0 || r.RequestTimeoutMs > 300000 || r.Concurrency == 0 || r.Concurrency > 128 {
		return ErrInvalid
	}
	return nil
}
func ValidateRegister(r *pb.RegisterRequest) error {
	if r == nil || !ValidToken(r.InstallToken) || !ValidUUID(r.InstallationId) || !ValidUUID(r.RegistrationRequestId) || len(r.Credential) != CredentialBytes || !validText(r.Hostname, 100) || r.Os != "linux" || r.Arch != "amd64" || !validText(r.MonitorVersion, 128) {
		return ErrInvalid
	}
	return ValidateCapabilities(r.Capabilities)
}
func ValidateHeartbeat(r *pb.HeartbeatRequest) error {
	if r == nil || !validText(r.MonitorVersion, 128) {
		return ErrInvalid
	}
	return ValidateCapabilities(r.Capabilities)
}
func ValidateAssignment(a *pb.Assignment) error {
	if a == nil || !ValidID(a.TargetId) || !ValidID(a.RoundId) || !ValidID(a.TargetVersion) || !ValidID(a.PolicyVersion) || !ValidID(a.AssignmentVersion) || a.TimeoutMs == 0 || a.TimeoutMs > 300000 || a.Deadline == nil || a.Deadline.CheckValid() != nil || a.Deadline.Seconds <= 0 {
		return ErrInvalid
	}
	ip, e := netip.ParseAddr(a.Ip)
	if e != nil || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() || ip.String() != a.Ip {
		return ErrInvalid
	}
	if !slices.Contains([]string{"HTTP", "HTTPS", "TCP", "PING"}, a.Protocol) {
		return ErrInvalid
	}
	if a.Protocol == "PING" {
		return nil
	}
	if a.Port == 0 || a.Port > 65535 {
		return ErrInvalid
	}
	if a.Protocol == "TCP" {
		return nil
	}
	u, e := url.ParseRequestURI(a.Path)
	if e != nil || !strings.HasPrefix(a.Path, "/") || strings.HasPrefix(a.Path, "//") || u.IsAbs() || u.Host != "" || u.Fragment != "" || strings.ContainsAny(a.Path, "\r\n#") || len(a.Path) > 4096 || a.ExpectedStatus < 100 || a.ExpectedStatus > 599 {
		return ErrInvalid
	}
	if len(a.Host) > 253 || strings.ContainsAny(a.Host, " \t\r\n\x00/\\@?#") {
		return ErrInvalid
	}
	return nil
}
func AssignmentKey(a *pb.Assignment) string {
	return strconv.FormatUint(a.TargetId, 10) + ":" + strconv.FormatUint(a.RoundId, 10)
}
func ResultKey(a *pb.ProbeResult) string {
	return strconv.FormatUint(a.TargetId, 10) + ":" + strconv.FormatUint(a.RoundId, 10)
}
func ValidateResult(r *pb.ProbeResult) error {
	if r == nil || !ValidID(r.TargetId) || !ValidID(r.RoundId) || !ValidID(r.TargetVersion) || !ValidID(r.PolicyVersion) || !ValidID(r.AssignmentVersion) || r.LatencyMs > math.MaxInt64 || r.CheckedAt == nil || r.CheckedAt.CheckValid() != nil || r.CheckedAt.Seconds <= 0 || len(r.ErrorCode) > 64 {
		return ErrInvalid
	}
	if r.Success && r.ErrorCode != "" || !r.Success && !regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`).MatchString(r.ErrorCode) {
		return ErrInvalid
	}
	return nil
}
func ValidateResults(r *pb.ResultsRequest) error {
	if r == nil || len(r.Results) == 0 || len(r.Results) > 1024 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, result := range r.Results {
		if ValidateResult(result) != nil || seen[ResultKey(result)] {
			return ErrInvalid
		}
		seen[ResultKey(result)] = true
	}
	return nil
}
func ResultDigest(r *pb.ResultsRequest) (string, error) {
	if e := ValidateResults(r); e != nil {
		return "", e
	}
	raw, e := (proto.MarshalOptions{Deterministic: true}).Marshal(r)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}
func ValidateReceipts(r *pb.ResultsRequest, ack *pb.ResultsResponse) error {
	digest, e := ResultDigest(r)
	if e != nil || ack == nil || ack.Sha256 != digest || len(ack.Receipts) != len(r.Results) {
		return ErrInvalid
	}
	wanted := map[string]bool{}
	for _, v := range r.Results {
		wanted[ResultKey(v)] = true
	}
	for _, receipt := range ack.Receipts {
		if receipt == nil {
			return ErrInvalid
		}
		key := strconv.FormatUint(receipt.TargetId, 10) + ":" + strconv.FormatUint(receipt.RoundId, 10)
		if !wanted[key] || !slices.Contains([]string{"ACCEPTED", "DUPLICATE", "LATE", "INVALIDATED"}, receipt.Status) {
			return ErrInvalid
		}
		delete(wanted, key)
	}
	return nil
}
