package state

import (
	"crypto/x509"
	"fmt"
	"math"
	"net/url"
	"os"
	"strings"

	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/crypto"
)

func validESCredential(value *pb.ESCredentialResponse) bool {
	if value == nil || value.Generation == 0 || value.Generation > math.MaxInt64 || value.KeyId == "" || len(value.KeyId) > 512 || value.ApiKey == "" || len(value.ApiKey) > 512 || len(value.CaPem) > 128<<10 || strings.ContainsAny(value.KeyId+value.ApiKey, ":\r\n\x00") {
		return false
	}
	u, e := url.Parse(value.Url)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && x509.NewCertPool().AppendCertsFromPEM(value.CaPem)
}

func esCredentialAAD(identity *Identity) string {
	return fmt.Sprintf("agent:es-credential:%d:%s", identity.NodeID, identity.InstallationID)
}

// ESCredential stays encrypted at rest; M3-10 will produce Filebeat's private
// config. Missing state is normal before initialization, damaged state is not.
func (s *Store) ESCredential() (*pb.ESCredentialResponse, error) {
	identity, e := s.Load()
	if e != nil || identity == nil || identity.NodeID == 0 || s.keys == nil {
		return nil, fmt.Errorf("AGENT_ES_IDENTITY_REQUIRED")
	}
	path := s.path("state", "es-credential")
	if _, e = os.Lstat(path); os.IsNotExist(e) {
		return nil, nil
	} else if e != nil {
		return nil, e
	}
	sealed, e := crypto.ReadPrivateFile(path, 256<<10)
	if e != nil {
		return nil, e
	}
	defer clear(sealed)
	raw, e := s.keys.Open(esCredentialAAD(identity), string(sealed))
	if e != nil {
		return nil, fmt.Errorf("AGENT_ES_CREDENTIAL_CORRUPT")
	}
	defer clear(raw)
	value := new(pb.ESCredentialResponse)
	if agentproto.Decode(raw, value) != nil || !validESCredential(value) {
		return nil, fmt.Errorf("AGENT_ES_CREDENTIAL_CORRUPT")
	}
	return value, nil
}

func (s *Store) SaveESCredential(value *pb.ESCredentialResponse) error {
	if !validESCredential(value) {
		return fmt.Errorf("AGENT_ES_CREDENTIAL_INVALID")
	}
	identity, e := s.Load()
	if e != nil || identity == nil || identity.NodeID == 0 || s.keys == nil {
		return fmt.Errorf("AGENT_ES_IDENTITY_REQUIRED")
	}
	previous, e := s.ESCredential()
	if e != nil {
		return e
	}
	if previous != nil && (previous.Generation > value.Generation || previous.Generation == value.Generation && (previous.KeyId != value.KeyId || previous.ApiKey != value.ApiKey)) {
		return fmt.Errorf("AGENT_ES_CREDENTIAL_GENERATION_CONFLICT")
	}
	raw, e := agentproto.Encode(value)
	if e != nil {
		return e
	}
	defer clear(raw)
	sealed, e := s.keys.Seal(esCredentialAAD(identity), raw)
	if e != nil {
		return e
	}
	return AtomicWrite(s.path("state", "es-credential"), []byte(sealed))
}
