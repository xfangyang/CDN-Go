package state

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"

	"cdn-go/pkg/crypto"
	"cdn-go/pkg/monitorproto"
)

// Snapshot contains only operational metadata. It never returns registration
// requests, credentials, local encryption keys or result bodies.
type Snapshot struct {
	PointID        uint64 `json:"pointId,string"`
	Registered     bool   `json:"registered"`
	IdentitySHA256 string `json:"identitySha256"`
	PendingCount   int    `json:"pendingCount"`
	PendingSHA256  string `json:"pendingSha256"`
	CompletedCount int    `json:"completedCount"`
}

// ReadSnapshot is read-only and can inspect an atomically replaced journal while
// the daemon holds its writer lock. Missing material is never initialized here.
func ReadSnapshot(root string) (Snapshot, error) {
	var result Snapshot
	for _, path := range []string{root, filepath.Join(root, "state")} {
		if e := SafePath(path); e != nil {
			return result, e
		}
		info, e := os.Lstat(path)
		if e != nil {
			return result, e
		}
		if !info.IsDir() || info.Mode().Perm() != 0700 {
			return result, ErrState
		}
	}
	for _, name := range []string{"identity.json", "local-key.json"} {
		raw, e := crypto.ReadPrivateFile(filepath.Join(root, "state", name), 16<<20)
		clear(raw)
		if e != nil {
			return result, e
		}
	}
	s := &Store{Root: root}
	if e := s.loadMode(false); e != nil {
		return result, e
	}
	if s.Current == nil {
		return result, ErrState
	}
	defer clear(s.Current.Credential)
	defer clear(s.Current.Register)
	h := sha256.Sum256([]byte(strconv.FormatUint(s.Current.PointID, 10) + "|" + s.Current.InstallationID))
	result = Snapshot{PointID: s.Current.PointID, Registered: s.Current.PointID != 0, IdentitySHA256: hex.EncodeToString(h[:]), PendingCount: len(s.Current.Pending), CompletedCount: len(s.Current.Completed)}
	if result.PendingCount > 0 {
		digest, e := monitorproto.ResultDigest(s.Batch())
		if e != nil {
			return Snapshot{}, e
		}
		result.PendingSHA256 = digest
	}
	return result, nil
}
