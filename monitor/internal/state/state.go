package state

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	pb "cdn-go/api/gen/go/cdn/monitor/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorproto"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
)

var ErrState = errors.New("MONITOR_STATE_INVALID")

type Pending struct {
	Result   *pb.ProbeResult `json:"result"`
	Deadline int64           `json:"deadline"`
}
type Journal struct {
	Schema         int                   `json:"schema"`
	InstallationID string                `json:"installation_id"`
	PointID        uint64                `json:"point_id,string"`
	MasterURL      string                `json:"master_url"`
	CASHA256       string                `json:"ca_sha256"`
	Credential     []byte                `json:"credential"`
	Register       []byte                `json:"registration,omitempty"`
	Runtime        *pb.RuntimeParameters `json:"runtime"`
	Pending        []Pending             `json:"pending"`
	Completed      map[string]int64      `json:"completed"`
}
type Store struct {
	Root    string
	lock    *os.File
	keys    *crypto.Keyring
	Current *Journal
}

func Open(root string) (*Store, error) {
	if e := PrivateDirectory(root); e != nil {
		return nil, e
	}
	dir := filepath.Join(root, "state")
	if e := PrivateDirectory(dir); e != nil {
		return nil, e
	}
	p := filepath.Join(dir, "process.lock")
	if e := SafePath(p); e != nil {
		return nil, e
	}
	fd, e := syscall.Open(p, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(fd), p)
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return nil, errors.Join(ErrState, f.Close())
	}
	if e = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return nil, errors.Join(errors.New("MONITOR_ALREADY_RUNNING"), f.Close())
	}
	s := &Store{Root: root, lock: f}
	if e = s.load(); e != nil {
		return nil, errors.Join(e, s.Close())
	}
	return s, nil
}
func (s *Store) Close() error {
	if s == nil || s.lock == nil {
		return nil
	}
	f := s.lock
	s.lock = nil
	if s.Current != nil {
		clear(s.Current.Credential)
		clear(s.Current.Register)
	}
	return errors.Join(syscall.Flock(int(f.Fd()), syscall.LOCK_UN), f.Close())
}
func (s *Store) path(name string) string { return filepath.Join(s.Root, "state", name) }
func (s *Store) load() error             { return s.loadMode(true) }
func (s *Store) loadMode(allowInitialize bool) error {
	p := s.path("identity.json")
	_, e := os.Lstat(p)
	existing := e == nil
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if !existing && !allowInitialize {
		return ErrState
	}
	k := s.path("local-key.json")
	if _, e = os.Lstat(k); errors.Is(e, os.ErrNotExist) {
		if existing || !allowInitialize {
			return ErrState
		}
		key := make([]byte, 32)
		if _, e = rand.Read(key); e != nil {
			return e
		}
		raw, e := json.Marshal(struct {
			Active string            `json:"active"`
			Keys   map[string][]byte `json:"keys"`
		}{"local", map[string][]byte{"local": key}})
		clear(key)
		if e != nil {
			return e
		}
		defer clear(raw)
		if e = AtomicWrite(k, raw); e != nil {
			return e
		}
	} else if e != nil {
		return e
	}
	s.keys, e = crypto.LoadKeyringFile(k)
	if e != nil {
		return e
	}
	if !existing {
		return nil
	}
	raw, e := crypto.ReadPrivateFile(p, 16<<20)
	if e != nil {
		return e
	}
	defer clear(raw)
	var envelope struct {
		InstallationID string `json:"installation_id"`
		Ciphertext     string `json:"ciphertext"`
	}
	if strict(raw, &envelope) != nil || !monitorproto.ValidUUID(envelope.InstallationID) {
		return ErrState
	}
	plain, e := s.keys.Open("monitor:journal:"+envelope.InstallationID, envelope.Ciphertext)
	if e != nil {
		return ErrState
	}
	defer clear(plain)
	var j Journal
	if strict(plain, &j) != nil || j.InstallationID != envelope.InstallationID || validate(&j) != nil {
		return ErrState
	}
	s.Current = &j
	return nil
}
func strict(raw []byte, value any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(value) != nil || d.Decode(new(any)) != io.EOF {
		return ErrState
	}
	return nil
}
func validate(j *Journal) error {
	if j.Schema != 1 || !monitorproto.ValidUUID(j.InstallationID) || len(j.Credential) != 32 || monitorproto.ValidateRuntime(j.Runtime) != nil || j.Completed == nil || len(j.Pending) > 1024 || len(j.Completed) > 65536 {
		return ErrState
	}
	if j.PointID == 0 {
		q := new(pb.RegisterRequest)
		if monitorproto.Decode(j.Register, q) != nil || monitorproto.ValidateRegister(q) != nil || q.InstallationId != j.InstallationID || !bytes.Equal(q.Credential, j.Credential) {
			return ErrState
		}
	} else if !monitorproto.ValidID(j.PointID) || len(j.Register) != 0 {
		return ErrState
	}
	keys := map[string]bool{}
	for _, p := range j.Pending {
		if monitorproto.ValidateResult(p.Result) != nil || p.Deadline <= 0 || keys[monitorproto.ResultKey(p.Result)] {
			return ErrState
		}
		keys[monitorproto.ResultKey(p.Result)] = true
	}
	return nil
}
func (s *Store) save(j *Journal) error {
	if validate(j) != nil {
		return ErrState
	}
	raw, e := json.Marshal(j)
	if e != nil {
		return e
	}
	defer clear(raw)
	sealed, e := s.keys.Seal("monitor:journal:"+j.InstallationID, raw)
	if e != nil {
		return e
	}
	out, e := json.Marshal(struct {
		InstallationID string `json:"installation_id"`
		Ciphertext     string `json:"ciphertext"`
	}{j.InstallationID, sealed})
	if e != nil {
		return e
	}
	if e = AtomicWrite(s.path("identity.json"), out); e != nil {
		return e
	}
	s.Current = j
	return nil
}
func (s *Store) Prepare(master, ca string, runtime *pb.RuntimeParameters, template *pb.RegisterRequest, repair bool) (*pb.RegisterRequest, error) {
	if template == nil || monitorproto.ValidateRuntime(runtime) != nil {
		return nil, ErrState
	}
	if s.Current != nil {
		j := s.Current
		if j.MasterURL != master || j.CASHA256 != ca || template.InstallToken != "" {
			return nil, ErrState
		}
		if j.PointID != 0 {
			return nil, nil
		}
		q := new(pb.RegisterRequest)
		if monitorproto.Decode(j.Register, q) != nil {
			return nil, ErrState
		}
		return q, nil
	}
	if repair || template == nil || !monitorproto.ValidToken(template.InstallToken) {
		return nil, errors.New("MONITOR_EXISTING_IDENTITY_REQUIRED_OR_INSTALL_TOKEN_MISSING")
	}
	q := proto.Clone(template).(*pb.RegisterRequest)
	q.InstallationId = uuid.NewString()
	q.RegistrationRequestId = uuid.NewString()
	q.Credential = make([]byte, 32)
	if _, e := rand.Read(q.Credential); e != nil {
		return nil, e
	}
	if e := monitorproto.ValidateRegister(q); e != nil {
		return nil, e
	}
	raw, e := monitorproto.Encode(q)
	if e != nil {
		return nil, e
	}
	j := &Journal{Schema: 1, InstallationID: q.InstallationId, MasterURL: master, CASHA256: ca, Credential: slices.Clone(q.Credential), Register: raw, Runtime: proto.Clone(runtime).(*pb.RuntimeParameters), Completed: map[string]int64{}, Pending: []Pending{}}
	if e = s.save(j); e != nil {
		return nil, e
	}
	return q, nil
}
func (s *Store) Registered(r *pb.RegisterResponse) error {
	if s.Current == nil || s.Current.PointID != 0 || r == nil || !monitorproto.ValidID(r.PointId) || monitorproto.ValidateRuntime(r.Runtime) != nil || r.ServerTime == nil || r.ServerTime.CheckValid() != nil {
		return ErrState
	}
	j := *s.Current
	j.PointID = r.PointId
	j.Register = nil
	j.Runtime = proto.Clone(r.Runtime).(*pb.RuntimeParameters)
	return s.save(&j)
}
func (s *Store) SetRuntime(runtime *pb.RuntimeParameters) error {
	if monitorproto.ValidateRuntime(runtime) != nil {
		return ErrState
	}
	j := *s.Current
	j.Runtime = proto.Clone(runtime).(*pb.RuntimeParameters)
	return s.save(&j)
}
func (s *Store) Seen(a *pb.Assignment) bool {
	k := monitorproto.AssignmentKey(a)
	if _, ok := s.Current.Completed[k]; ok {
		return true
	}
	return slices.ContainsFunc(s.Current.Pending, func(p Pending) bool { return monitorproto.ResultKey(p.Result) == k })
}
func (s *Store) Spool(a *pb.Assignment, r *pb.ProbeResult) error {
	if monitorproto.ValidateAssignment(a) != nil || monitorproto.ValidateResult(r) != nil || a.TargetId != r.TargetId || a.RoundId != r.RoundId || a.TargetVersion != r.TargetVersion || a.PolicyVersion != r.PolicyVersion || a.AssignmentVersion != r.AssignmentVersion {
		return ErrState
	}
	if s.Seen(a) {
		return ErrState
	}
	j := *s.Current
	j.Pending = append(slices.Clone(j.Pending), Pending{proto.Clone(r).(*pb.ProbeResult), a.Deadline.AsTime().UnixNano()})
	return s.save(&j)
}
func (s *Store) Batch() *pb.ResultsRequest {
	q := &pb.ResultsRequest{}
	for _, p := range s.Current.Pending {
		q.Results = append(q.Results, proto.Clone(p.Result).(*pb.ProbeResult))
	}
	return q
}
func (s *Store) Acknowledge(q *pb.ResultsRequest, ack *pb.ResultsResponse) error {
	if monitorproto.ValidateReceipts(q, ack) != nil {
		return ErrState
	}
	j := *s.Current
	j.Completed = maps.Clone(j.Completed)
	j.Pending = nil
	keys := map[string]bool{}
	for _, r := range q.Results {
		keys[monitorproto.ResultKey(r)] = true
	}
	for _, p := range s.Current.Pending {
		key := monitorproto.ResultKey(p.Result)
		if keys[key] {
			j.Completed[key] = p.Deadline
		} else {
			j.Pending = append(j.Pending, p)
		}
	}
	return s.save(&j)
}
func (s *Store) Prune(serverTime int64) error {
	j := *s.Current
	j.Completed = maps.Clone(j.Completed)
	for key, deadline := range j.Completed {
		if deadline <= serverTime {
			delete(j.Completed, key)
		}
	}
	return s.save(&j)
}
