package agentproto

import (
	"encoding/hex"
	"math"
	"strings"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
)

// U-082: validate envelope shape before storage. Freshness and the applied
// configuration's ownership are checked by the authenticated receiver.
func ValidatePackageActivity(appliedVersion uint64, activity *pb.PackageActivity) error {
	if activity == nil {
		return nil
	}
	digest := activity.ConfigSha256
	if appliedVersion == 0 || appliedVersion > math.MaxInt64 || activity.ConfigVersion != appliedVersion ||
		len(digest) != 64 || digest != strings.ToLower(digest) {
		return ErrInvalid
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return ErrInvalid
	}
	if len(activity.Connections)+len(activity.TrafficMinutes) == 0 {
		return ErrInvalid
	}
	if sampled := activity.SampledAt; len(activity.Connections) > 0 {
		if sampled.CheckValid() != nil || sampled.Seconds <= 0 {
			return ErrInvalid
		}
	} else if sampled != nil {
		return ErrInvalid
	}
	seenPackages := make(map[uint64]bool, len(activity.Connections))
	for _, sample := range activity.Connections {
		if sample == nil || sample.UserPackageId == 0 || sample.UserPackageId > math.MaxInt64 ||
			sample.Connections == nil || sample.GetConnections() > math.MaxInt64 || seenPackages[sample.UserPackageId] {
			return ErrInvalid
		}
		seenPackages[sample.UserPackageId] = true
	}
	type minuteKey struct {
		packageID uint64
		minute    int64
	}
	seenMinutes := make(map[minuteKey]bool, len(activity.TrafficMinutes))
	for _, sample := range activity.TrafficMinutes {
		if sample == nil || sample.UserPackageId == 0 || sample.UserPackageId > math.MaxInt64 ||
			sample.BytesOut == nil || sample.GetBytesOut() > math.MaxInt64 || sample.Minute.CheckValid() != nil ||
			sample.Minute.Seconds <= 0 || sample.Minute.Seconds%60 != 0 || sample.Minute.Nanos != 0 {
			return ErrInvalid
		}
		key := minuteKey{sample.UserPackageId, sample.Minute.Seconds}
		if seenMinutes[key] {
			return ErrInvalid
		}
		seenMinutes[key] = true
	}
	return nil
}
