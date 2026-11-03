package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const monitorBandwidthReceiptVersion = "m405-bw-v1"

func monitorBandwidthDigestValid(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	raw, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(raw) == value
}
func monitorBandwidthReceiptChecksum(nodeID uint64, bootID, stamp, digest string) string {
	// Binding the exact identity detects corrupt or transplanted internal receipts.
	raw := monitorBandwidthReceiptVersion + "\n" + strconv.FormatUint(nodeID, 10) + "\n" + strconv.Quote(bootID) + "\n" + stamp + "\n" + digest
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
func encodeMonitorBandwidthReceipt(nodeID uint64, previous biz.MonitorBandwidthCounters) (string, error) {
	if previous.SampledAt.IsZero() && previous.Digest == "" && previous.BootID == "" {
		return "", nil
	}
	if nodeID == 0 || previous.SampledAt.Unix() <= 0 || previous.BootID == "" || !monitorBandwidthDigestValid(previous.Digest) {
		return "", biz.MonitorFailure("BANDWIDTH_RECEIPT_INVALID")
	}
	stamp := previous.SampledAt.UTC().Format(time.RFC3339Nano)
	return strings.Join([]string{monitorBandwidthReceiptVersion, stamp, previous.Digest, monitorBandwidthReceiptChecksum(nodeID, previous.BootID, stamp, previous.Digest)}, "|"), nil
}

// U-063: PostgreSQL timestamptz stores microseconds, never the complete sample identity.
// The private receipt preserves exact nanoseconds; unrepresentable old identities fail closed.
func decodeMonitorBandwidthReceipt(row *ent.MonitorBandwidthState) (biz.MonitorBandwidthCounters, error) {
	previous := biz.MonitorBandwidthCounters{Exceeded: row.ConsecutiveExceeded, Recovered: row.ConsecutiveRecovered, Paused: row.Paused, BootID: row.BootID}
	invalid := func() (biz.MonitorBandwidthCounters, error) {
		return biz.MonitorBandwidthCounters{}, biz.MonitorFailure("BANDWIDTH_RECEIPT_INVALID")
	}
	if row.SampledAt == nil {
		if row.SampleDigest != "" || row.BootID != "" {
			return invalid()
		}
		return previous, nil
	}
	if row.NodeID == 0 || row.SampledAt.Unix() <= 0 || row.BootID == "" {
		return invalid()
	}
	if monitorBandwidthDigestValid(row.SampleDigest) {
		// Only the explicitly retained whole-second legacy fixtures have recoverable identities.
		if row.SampledAt.Nanosecond() != 0 {
			return invalid()
		}
		previous.SampledAt = row.SampledAt.UTC()
		previous.Digest = row.SampleDigest
		return previous, nil
	}
	parts := strings.Split(row.SampleDigest, "|")
	if len(parts) != 4 || parts[0] != monitorBandwidthReceiptVersion || !monitorBandwidthDigestValid(parts[2]) || !monitorBandwidthDigestValid(parts[3]) {
		return invalid()
	}
	stamp, err := time.Parse(time.RFC3339Nano, parts[1])
	if err != nil || stamp.Unix() <= 0 || stamp.UTC().Format(time.RFC3339Nano) != parts[1] {
		return invalid()
	}
	if !row.SampledAt.Equal(stamp) && !row.SampledAt.Equal(stamp.Truncate(time.Microsecond)) {
		return invalid()
	}
	if parts[3] != monitorBandwidthReceiptChecksum(row.NodeID, row.BootID, parts[1], parts[2]) {
		return invalid()
	}
	previous.SampledAt = stamp
	previous.Digest = parts[2]
	return previous, nil
}
