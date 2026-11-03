//go:build integration && linux

package probe

import (
	"os"
	"testing"
	"time"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// M4-05: this entry requires actual Linux CAP_NET_RAW; no fake ping or sysctl change.
func TestM405LinuxPING(t *testing.T) {
	if os.Getenv("CDN_MONITOR_PING_LINUX") != "1" {
		t.Skip("requires explicitly isolated Linux CAP_NET_RAW fixture")
	}
	if e := CheckPINGCapability(); e != nil {
		t.Fatal(e)
	}
	for _, ip := range []string{"127.0.0.1", "::1"} {
		t.Run(ip, func(t *testing.T) {
			p := &Prober{}
			a := &pb.Assignment{TargetId: 1, RoundId: 1, TargetVersion: 1, PolicyVersion: 1, AssignmentVersion: 1, Ip: ip, Protocol: "PING", TimeoutMs: 1000, Deadline: timestamppb.New(time.Now().Add(time.Second))}
			if r := p.Check(t.Context(), a); !r.Success {
				t.Fatal(r)
			}
		})
	}
}
