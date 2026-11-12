package metering

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// U-082: each subsystem supplies complete coverage of its applied packages.
// Idle rows stay present, while partial and mismatched evidence stays absent.
func TestM509CombinePackageActivity(t *testing.T) {
	now := time.Unix(1801, 0).UTC()
	digest := strings.Repeat("a", 64)
	parse := func(body string) *packageReceipt {
		t.Helper()
		var receipt packageReceipt
		raw := fmt.Sprintf(`{"config_version":"7","config_sha256":%q,%s}`, digest, body)
		if err := json.Unmarshal([]byte(raw), &receipt); err != nil {
			t.Fatal(err)
		}
		return &receipt
	}
	http := parse(`"user_package_ids":["9007199254740993","2"],"sampled_at_ms":"1800500",
		"connections":[{"user_package_id":"9007199254740993","connections":"2"},{"user_package_id":"2","connections":"0"}],
		"traffic_minutes":[{"minute":1740,"packages":[{"user_package_id":"9007199254740993","bytes_out":"13"},{"user_package_id":"2","bytes_out":"0"}]}]`)
	stream := parse(`"user_package_ids":["9007199254740993","3"],"sampled_at_ms":"1800600",
		"connections":[{"user_package_id":"9007199254740993","connections":"3"},{"user_package_id":"3","connections":"0"}],
		"traffic_minutes":[{"minute":1740,"packages":[{"user_package_id":"9007199254740993","bytes_out":"7"},{"user_package_id":"3","bytes_out":"0"}]}]`)
	got, err := combinePackageActivity(http, stream, 7, digest, now)
	if err != nil || got == nil || len(got.Connections) != 3 || len(got.TrafficMinutes) != 3 {
		t.Fatalf("missing activity envelope: %v, %v", got, err)
	}
	if !got.SampledAt.AsTime().Equal(time.UnixMilli(1800500)) || got.Connections[0].Connections == nil ||
		got.Connections[0].GetConnections() != 0 || got.Connections[2].GetUserPackageId() != 9007199254740993 ||
		got.Connections[2].GetConnections() != 5 || got.TrafficMinutes[0].BytesOut == nil ||
		got.TrafficMinutes[0].GetBytesOut() != 0 || got.TrafficMinutes[2].GetBytesOut() != 20 {
		t.Fatal("exact IDs, concurrent counts, or explicit zero were lost", got)
	}
	stream.Minutes = nil
	if got, err := combinePackageActivity(http, stream, 7, digest, now); got != nil || err == nil {
		t.Fatal("missing receipt section did not fail closed")
	}
	stream.Minutes = luaList[packageMinute]{}
	stream.Connections = nil
	if got, err := combinePackageActivity(http, stream, 7, digest, now); got != nil || err != nil {
		t.Fatal("missing coverage was converted to a sample", got, err)
	}
	if got, err := combinePackageActivity(http, stream, 8, digest, now); got != nil || err != nil {
		t.Fatal("stale runtime version was accepted", got, err)
	}
	empty := parse(`"user_package_ids":{},"sampled_at_ms":"1800600","connections":{},
		"traffic_minutes":[{"minute":1740,"packages":{}}]`)
	got, err = combinePackageActivity(http, empty, 7, digest, now)
	if err != nil || got == nil || len(got.Connections) != 2 || len(got.TrafficMinutes) != 2 {
		t.Fatal("known empty Stream evidence must allow valid HTTP totals", got, err)
	}
}
