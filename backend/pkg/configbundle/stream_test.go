package configbundle

import (
	"encoding/json"
	"testing"
)

func m609Stream() StreamRuntimePolicy {
	return StreamRuntimePolicy{
		StreamPolicy: StreamPolicy{ID: "3", UserID: "1", UserPackageID: "2", Listens: []StreamListen{{Port: 9000, Protocol: "TCP"}}},
		Origins:      []StreamOrigin{{IP: "192.0.2.20", Port: 80, Weight: 1}}, Balance: "ROUND_ROBIN", ACL: []StreamACLRule{},
	}
}

// M6-09 / R-STREAM-01: the signed stream is strict; ACL entries are canonical.
func TestM609ParseV2Stream(t *testing.T) {
	raw, _ := json.Marshal(m609Stream())
	if _, err := ParseV2Stream(raw); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*StreamRuntimePolicy){
		"no origins":    func(s *StreamRuntimePolicy) { s.Origins = []StreamOrigin{} },
		"hostname":      func(s *StreamRuntimePolicy) { s.Origins[0].IP = "origin.test" },
		"loopback":      func(s *StreamRuntimePolicy) { s.Origins[0].IP = "127.0.0.1" },
		"weight":        func(s *StreamRuntimePolicy) { s.Origins[0].Weight = 0 },
		"balance":       func(s *StreamRuntimePolicy) { s.Balance = "LEAST_CONN" },
		"acl host bits": func(s *StreamRuntimePolicy) { s.ACL = []StreamACLRule{{CIDR: "198.51.100.7/24", Action: "DENY"}} },
		"acl /32":       func(s *StreamRuntimePolicy) { s.ACL = []StreamACLRule{{CIDR: "198.51.100.7/32", Action: "DENY"}} },
		"acl action":    func(s *StreamRuntimePolicy) { s.ACL = []StreamACLRule{{CIDR: "198.51.100.7", Action: "LOG"}} },
		"duplicate":     func(s *StreamRuntimePolicy) { s.Listens = append(s.Listens, s.Listens[0]) },
	} {
		s := m609Stream()
		mutate(&s)
		raw, _ := json.Marshal(s)
		if _, err := ParseV2Stream(raw); err == nil {
			t.Fatal(name)
		}
	}
	if _, err := ParseV2Stream([]byte(`{"id":"3","user_id":"1","user_package_id":"2","listens":[{"port":1,"protocol":"TCP"}],"disabled":false,"origins":[{"ip":"192.0.2.1","port":1,"weight":1}],"balance":"ROUND_ROBIN","proxy_protocol":false,"conn_limit_per_ip":0,"acl":[],"x":1}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

// M6-09: schema 1 never carries streams; schema 2 only on L1 with unique
// listeners and the stream capability.
func TestM609BundleStreams(t *testing.T) {
	raw, _ := json.Marshal(m609Stream())
	b := Bundle{SchemaVersion: L2SchemaVersion, Streams: []json.RawMessage{raw, raw}, Node: Node{Type: "L1"}}
	if b.validateStreams() == nil {
		t.Fatal("duplicate stream accepted")
	}
	b.Streams = []json.RawMessage{raw}
	if b.validateStreams() != nil {
		t.Fatal("valid stream refused")
	}
	b.Node.Type = "L2"
	if b.validateStreams() == nil {
		t.Fatal("stream on L2 accepted")
	}
	caps := RequiredCapabilities(b)
	if caps[len(caps)-1] != StreamCapability {
		t.Fatal(caps)
	}
}
