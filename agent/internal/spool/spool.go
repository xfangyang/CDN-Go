// Package spool atomically owns final-minute snapshots until PG acknowledgement.
package spool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/usageproto"
)

type Summary struct {
	Rows         int    `json:"rows"`
	BodyBytesOut string `json:"body_bytes_out"`
	BytesOut     string `json:"bytes_out"`
	Incomplete   bool   `json:"incomplete"`
}
type Batch struct {
	NodeID         uint64           `json:"node_id"`
	InstallationID string           `json:"installation_id"`
	Kind           string           `json:"kind"`
	Minute         int64            `json:"minute"`
	Revision       uint64           `json:"revision"`
	SHA256         string           `json:"sha256"`
	Rows           []usageproto.Row `json:"rows,omitempty"`
	Cursor         int              `json:"cursor"`
	Released       bool             `json:"released"`
	Expired        bool             `json:"expired"`
	Alerted        bool             `json:"alerted"`
	Summary        Summary          `json:"summary"`
}

func (b *Batch) Key() string { return fmt.Sprintf("%d-%s.json", b.Minute, b.Kind) }

type Store struct {
	Directory      string
	NodeID         uint64
	InstallationID string
	Write          func(string, []byte) error
}

var batchName = regexp.MustCompile(`^[1-9][0-9]*-(site|stream)\.json$`)

func Open(dir string, node uint64, installation string) (*Store, error) {
	if node == 0 || installation == "" {
		return nil, fmt.Errorf("USAGE_SPOOL_IDENTITY_INVALID")
	}
	if e := state.PrivateDirectory(dir); e != nil {
		return nil, e
	}
	return &Store{Directory: dir, NodeID: node, InstallationID: installation, Write: state.AtomicWrite}, nil
}
func rowDigest(rows []usageproto.Row) (string, error) {
	raw, e := json.Marshal(rows)
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:]), nil
}
func summary(rows []usageproto.Row) Summary {
	billed, out := new(big.Int), new(big.Int)
	for _, r := range rows {
		billed.Add(billed, new(big.Int).SetUint64(r.BodyBytesOut))
		out.Add(out, new(big.Int).SetUint64(r.BytesOut))
	}
	return Summary{Rows: len(rows), BodyBytesOut: billed.String(), BytesOut: out.String()}
}
func (s *Store) New(kind string, minute int64, revision uint64, rows []usageproto.Row, now time.Time) (*Batch, error) {
	if (kind != "site" && kind != "stream") || !usageproto.ValidMinute(minute, now) || revision > usageproto.MaxCounter {
		return nil, fmt.Errorf("USAGE_SNAPSHOT_INVALID")
	}
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b usageproto.Row) int {
		if a.Key() < b.Key() {
			return -1
		}
		if a.Key() > b.Key() {
			return 1
		}
		return 0
	})
	previous := ""
	for _, r := range rows {
		if r.Minute != minute || r.ResourceType != kind || r.Key() == previous {
			return nil, fmt.Errorf("USAGE_SNAPSHOT_INVALID")
		}
		if e := r.Validate(now); e != nil {
			return nil, e
		}
		previous = r.Key()
	}
	digest, e := rowDigest(rows)
	if e != nil {
		return nil, e
	}
	b := &Batch{NodeID: s.NodeID, InstallationID: s.InstallationID, Kind: kind, Minute: minute, Revision: revision, Rows: rows, SHA256: digest, Summary: summary(rows)}
	if usageproto.Expired(minute, now) {
		b.Expired = true
		b.Rows = nil
	}
	if e = s.Save(b); e != nil {
		return nil, e
	}
	return b, nil
}
func (s *Store) Save(b *Batch) error {
	if b == nil || b.NodeID != s.NodeID || b.InstallationID != s.InstallationID || !batchName.MatchString(b.Key()) {
		return fmt.Errorf("USAGE_SPOOL_INVALID")
	}
	raw, e := json.Marshal(b)
	if e != nil {
		return e
	}
	if len(raw) > 64<<20 {
		return fmt.Errorf("USAGE_SPOOL_TOO_LARGE")
	}
	return s.Write(filepath.Join(s.Directory, b.Key()), raw)
}
func (s *Store) NewExpiry(kind string, minute int64, revision uint64, summary Summary, now time.Time) (*Batch, error) {
	validTotal := regexp.MustCompile(`^(unknown|[0-9]{1,32})$`)
	if (kind != "site" && kind != "stream") || !usageproto.ValidMinute(minute, now) || !usageproto.Expired(minute, now) || revision > usageproto.MaxCounter || summary.Rows < 0 || !validTotal.MatchString(summary.BodyBytesOut) || !validTotal.MatchString(summary.BytesOut) {
		return nil, fmt.Errorf("USAGE_EXPIRY_SUMMARY_INVALID")
	}
	b := &Batch{NodeID: s.NodeID, InstallationID: s.InstallationID, Kind: kind, Minute: minute, Revision: revision, Expired: true, Summary: summary}
	if e := s.Save(b); e != nil {
		return nil, e
	}
	return b, nil
}

// Keys lists durable batches without retaining a day of resource rows in RAM.
func (s *Store) Keys() ([]string, error) {
	entries, e := os.ReadDir(s.Directory)
	if e != nil {
		return nil, e
	}
	result := []string{}
	for _, entry := range entries {
		if entry.IsDir() {
			return nil, fmt.Errorf("USAGE_SPOOL_UNEXPECTED_DIRECTORY")
		}
		name := entry.Name()
		if name == "expired.jsonl" {
			continue
		}
		// Incomplete drafts were never acknowledged to Lua; the original stays durable.
		if len(name) > 9 && name[:9] == ".pending-" {
			if _, e = crypto.ReadPrivateFile(filepath.Join(s.Directory, name), 64<<20); e != nil {
				return nil, e
			}
			if e = s.remove(name); e != nil {
				return nil, e
			}
			continue
		}
		if !batchName.MatchString(name) {
			return nil, fmt.Errorf("USAGE_SPOOL_FILE_INVALID")
		}
		result = append(result, name)
	}
	slices.Sort(result)
	return result, nil
}
func (s *Store) Read(name string) (*Batch, error) {
	if !batchName.MatchString(name) {
		return nil, fmt.Errorf("USAGE_SPOOL_FILE_INVALID")
	}
	raw, e := crypto.ReadPrivateFile(filepath.Join(s.Directory, name), 64<<20)
	if e != nil {
		return nil, e
	}
	b := new(Batch)
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(b) != nil || d.Decode(new(any)) != io.EOF || b.Key() != name || b.NodeID != s.NodeID || b.InstallationID != s.InstallationID || b.Cursor < 0 || (!b.Expired && b.Cursor > len(b.Rows)) || !usageproto.ValidMinute(b.Minute, time.Unix(1<<40, 0)) {
		return nil, fmt.Errorf("USAGE_SPOOL_CORRUPT")
	}
	if b.Expired {
		if len(b.Rows) != 0 {
			return nil, fmt.Errorf("USAGE_EXPIRED_ROWS_PRESENT")
		}
	} else {
		digest, e := rowDigest(b.Rows)
		if e != nil || digest != b.SHA256 {
			return nil, fmt.Errorf("USAGE_SPOOL_CHECKSUM")
		}
	}
	return b, nil
}
func (s *Store) Load() ([]*Batch, error) {
	keys, e := s.Keys()
	if e != nil {
		return nil, e
	}
	result := make([]*Batch, 0, len(keys))
	for _, key := range keys {
		b, e := s.Read(key)
		if e != nil {
			return nil, e
		}
		result = append(result, b)
	}
	return result, nil
}
func (s *Store) Expire(b *Batch) error {
	if b.Expired {
		return nil
	}
	b.Summary = summary(b.Rows[b.Cursor:]) // Already acknowledged chunks aren't unconfirmed loss.
	b.Expired = true
	b.Rows = nil
	b.Cursor = 0
	return s.Save(b) // Atomic replacement removes the complete rows before any purge.
}
func (s *Store) remove(name string) (err error) {
	if e := os.Remove(filepath.Join(s.Directory, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	f, e := os.Open(s.Directory)
	if e != nil {
		return e
	}
	return errors.Join(f.Sync(), f.Close())
}
func (s *Store) Remove(b *Batch) error { return s.remove(b.Key()) }

// ArchiveExpiry is a local durable alarm ledger, never a billing/replay source.
func (s *Store) ArchiveExpiry(b *Batch) (err error) {
	path := filepath.Join(s.Directory, "expired.jsonl")
	if info, e := os.Lstat(path); e == nil && (!info.Mode().IsRegular() || info.Mode().Perm() != 0600) {
		return fmt.Errorf("USAGE_ALARM_FILE_UNSAFE")
	} else if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	raw, e := json.Marshal(struct {
		Code    string  `json:"code"`
		NodeID  uint64  `json:"node_id"`
		Kind    string  `json:"kind"`
		Minute  int64   `json:"minute"`
		Summary Summary `json:"summary"`
	}{"USAGE_UNCONFIRMED_EXPIRED", s.NodeID, b.Kind, b.Minute, b.Summary})
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if _, e = f.Write(append(raw, '\n')); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	return ownership.Record(path, false, true)
}
