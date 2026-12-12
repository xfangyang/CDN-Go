package state

import (
	"bytes"
	"cdn-go/agent/internal/ownership"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/crypto"
	"crypto/hmac"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"syscall"

	"github.com/google/uuid"
)

type Identity struct {
	Schema                 int    `json:"schema"`
	InstallationID         string `json:"installation_id"`
	RequestID              string `json:"request_id"`
	NodeID                 uint64 `json:"node_id,string"`
	ConfigSigningPublicKey []byte `json:"config_signing_public_key,omitempty"`
	PendingCiphertext      string `json:"pending_ciphertext,omitempty"`
	AppliedVersion         uint64 `json:"applied_version,string"`
}
type Store struct {
	Root string
	lock *os.File
	keys *crypto.Keyring
}

func Open(root string) (*Store, error) {
	if err := PrivateDirectory(root); err != nil {
		return nil, err
	}
	for _, part := range []string{"state", "conf"} {
		if err := PrivateDirectory(filepath.Join(root, part)); err != nil {
			return nil, err
		}
	}
	path := filepath.Join(root, "state", "process.lock")
	_, previous := os.Lstat(path)
	if info, err := os.Lstat(path); err == nil && (!info.Mode().IsRegular() || info.Mode().Perm() != 0600) {
		return nil, fmt.Errorf("AGENT_STATE_LOCK_INVALID")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(fmt.Errorf("AGENT_ALREADY_RUNNING"), f.Close())
	}
	if errors.Is(previous, os.ErrNotExist) {
		if e := ownership.Record(path, false, true); e != nil {
			return nil, errors.Join(e, f.Close())
		}
	}
	return &Store{Root: root, lock: f}, nil
}
func (s *Store) Close() error {
	if s == nil || s.lock == nil {
		return nil
	}
	f := s.lock
	s.lock = nil
	return errors.Join(syscall.Flock(int(f.Fd()), syscall.LOCK_UN), f.Close())
}
func (s *Store) path(parts ...string) string {
	return filepath.Join(append([]string{s.Root}, parts...)...)
}
func (s *Store) loadKeys(existing bool) error {
	path := s.path("state", "local-key.json")
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if existing {
			return fmt.Errorf("AGENT_LOCAL_KEY_MISSING")
		}
		key := make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return err
		}
		defer clear(key)
		raw, err := json.Marshal(struct {
			Active string            `json:"active"`
			Keys   map[string][]byte `json:"keys"`
		}{"local", map[string][]byte{"local": key}})
		if err != nil {
			return err
		}
		defer clear(raw)
		if err = AtomicWrite(path, raw); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	s.keys, err = crypto.LoadKeyringFile(path)
	return err
}
func (s *Store) Load() (*Identity, error) {
	path := s.path("state", "identity.json")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	raw, err := crypto.ReadPrivateFile(path, agentproto.MaxBodyBytes*2)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	var identity Identity
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&identity); err != nil || decoder.Decode(new(any)) != io.EOF || identity.Schema != 1 || identity.NodeID > math.MaxInt64 || identity.AppliedVersion > math.MaxInt64 || !validIdentityID(identity.InstallationID) || !validIdentityID(identity.RequestID) || identity.NodeID == 0 && identity.PendingCiphertext == "" || identity.NodeID != 0 && (len(identity.ConfigSigningPublicKey) != 32 || identity.PendingCiphertext != "") {
		return nil, fmt.Errorf("AGENT_STATE_CORRUPT")
	}
	return &identity, nil
}
func (s *Store) Save(identity *Identity) error {
	raw, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	defer clear(raw)
	return AtomicWrite(s.path("state", "identity.json"), raw)
}
func (s *Store) Credential() ([]byte, error) {
	raw, err := crypto.ReadPrivateFile(s.path("conf", "credential"), 32)
	if err != nil {
		return nil, err
	}
	if len(raw) != 32 {
		clear(raw)
		return nil, fmt.Errorf("AGENT_CREDENTIAL_INVALID")
	}
	return raw, nil
}
func pendingAAD(i *Identity) string { return "agent:pending:" + i.InstallationID + ":" + i.RequestID }

// Prepare completes all durable identity and pending-token writes before the caller may create a network request. / R-AGENT-01。
func (s *Store) Prepare(template *pb.RegisterRequest, repair bool) (identity *Identity, pending *pb.RegisterRequest, err error) {
	identity, err = s.Load()
	if err != nil {
		return nil, nil, err
	}
	if repair && (identity == nil || template.InstallToken != "") {
		return nil, nil, fmt.Errorf("AGENT_REPAIR_REQUIRES_EXISTING_IDENTITY_WITHOUT_TOKEN")
	}
	credentialPath := s.path("conf", "credential")
	_, credErr := os.Lstat(credentialPath)
	if credErr != nil && !errors.Is(credErr, os.ErrNotExist) {
		return nil, nil, credErr
	}
	existing := identity != nil || credErr == nil
	if err = s.loadKeys(existing); err != nil {
		return nil, nil, err
	}
	if identity != nil {
		if identity.NodeID != 0 {
			if template.InstallToken != "" {
				return nil, nil, fmt.Errorf("AGENT_ALREADY_REGISTERED")
			}
			return identity, nil, nil
		}
		raw, e := s.keys.Open(pendingAAD(identity), identity.PendingCiphertext)
		if e != nil {
			return nil, nil, fmt.Errorf("AGENT_PENDING_STATE_CORRUPT")
		}
		defer clear(raw)
		request := new(pb.RegisterRequest)
		if agentproto.Decode(raw, request) != nil || agentproto.ValidateRegister(request) != nil || request.InstallationId != identity.InstallationID || request.RegistrationRequestId != identity.RequestID {
			return nil, nil, fmt.Errorf("AGENT_PENDING_STATE_CORRUPT")
		}
		credential, e := s.Credential()
		if e != nil {
			return nil, nil, e
		}
		defer clear(credential)
		if !hmac.Equal(credential, request.Credential) || template.InstallToken != "" && template.InstallToken != request.InstallToken || template.MainIp != request.MainIp {
			clear(request.Credential)
			return nil, nil, fmt.Errorf("AGENT_PENDING_IDENTITY_MISMATCH")
		}
		return identity, request, nil
	}
	if !agentproto.ValidToken(template.InstallToken) {
		return nil, nil, fmt.Errorf("AGENT_INSTALL_TOKEN_REQUIRED")
	}
	credential := make([]byte, 32)
	if existing {
		credential, err = s.Credential()
		if err != nil {
			return nil, nil, err
		}
	} else {
		if _, err = rand.Read(credential); err != nil {
			return nil, nil, err
		}
		if err = AtomicWrite(credentialPath, credential); err != nil {
			clear(credential)
			return nil, nil, err
		}
	}
	defer clear(credential)
	template.InstallationId = uuid.NewString()
	template.RegistrationRequestId = uuid.NewString()
	template.Credential = append([]byte{}, credential...)
	if agentproto.ValidateRegister(template) != nil {
		clear(template.Credential)
		return nil, nil, fmt.Errorf("AGENT_REGISTRATION_INVALID")
	}
	identity = &Identity{Schema: 1, InstallationID: template.InstallationId, RequestID: template.RegistrationRequestId}
	raw, err := agentproto.Encode(template)
	if err != nil {
		return nil, nil, err
	}
	defer clear(raw)
	identity.PendingCiphertext, err = s.keys.Seal(pendingAAD(identity), raw)
	if err != nil {
		return nil, nil, err
	}
	if err = s.Save(identity); err != nil {
		return nil, nil, err
	}
	return identity, template, nil
}
func (s *Store) Registered(identity *Identity, response *pb.RegisterResponse) error {
	if identity == nil || response == nil || response.NodeId == 0 || response.NodeId > math.MaxInt64 || len(response.ConfigSigningPublicKey) != 32 || response.HeartbeatIntervalSeconds != 15 {
		return fmt.Errorf("AGENT_REGISTRATION_RESPONSE_INVALID")
	}
	copy := *identity
	copy.NodeID = response.NodeId
	copy.ConfigSigningPublicKey = append([]byte{}, response.ConfigSigningPublicKey...)
	copy.PendingCiphertext = ""
	if err := s.Save(&copy); err != nil {
		return err
	}
	*identity = copy
	return nil
}
func (s *Store) SaveResult(result *pb.TaskResultRequest) error {
	if agentproto.ValidateResult(result) != nil {
		return fmt.Errorf("AGENT_RESULT_INVALID")
	}
	raw, err := agentproto.Encode(result)
	if err != nil {
		return err
	}
	defer clear(raw)
	sealed, err := s.keys.Seal("agent:task-result", raw)
	if err != nil {
		return err
	}
	return AtomicWrite(s.path("state", "task-result"), []byte(sealed))
}
func (s *Store) PendingResult() (*pb.TaskResultRequest, error) {
	path := s.path("state", "task-result")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	raw, err := crypto.ReadPrivateFile(path, agentproto.MaxBodyBytes*2)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	plain, err := s.keys.Open("agent:task-result", string(raw))
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	result := new(pb.TaskResultRequest)
	if agentproto.Decode(plain, result) != nil || agentproto.ValidateResult(result) != nil {
		return nil, fmt.Errorf("AGENT_RESULT_STATE_CORRUPT")
	}
	return result, nil
}
func (s *Store) ClearResult() error { return os.Remove(s.path("state", "task-result")) }

func validIdentityID(raw string) bool {
	id, err := uuid.Parse(raw)
	return err == nil && id != uuid.Nil && id.String() == raw
}

// ConfigState is encrypted with a purpose distinct from registration and task results.
func (s *Store) ConfigState() ([]byte, error) {
	path := s.path("state", "config-apply")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	raw, err := crypto.ReadPrivateFile(path, 262144)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	return s.keys.Open("agent:config-apply", string(raw))
}
func (s *Store) SaveConfigState(raw []byte) error {
	sealed, err := s.keys.Seal("agent:config-apply", raw)
	if err != nil {
		return err
	}
	return AtomicWrite(s.path("state", "config-apply"), []byte(sealed))
}
func (s *Store) SetApplied(version uint64) error {
	i, err := s.Load()
	if err != nil {
		return err
	}
	if i == nil || i.NodeID == 0 || version > math.MaxInt64 {
		return fmt.Errorf("AGENT_APPLIED_STATE_INVALID")
	}
	if i.AppliedVersion == version {
		return nil
	}
	i.AppliedVersion = version
	return s.Save(i)
}
