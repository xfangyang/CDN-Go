package spool

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"cdn-go/pkg/crypto"
	"cdn-go/pkg/usageproto"
)

// CheckPurge shares the actual spool decoder/checksum and U-044 clock. It never
// acknowledges, expires, truncates or removes a batch as a side effect. / U-049.
func CheckPurge(directory string, node uint64, installation string, now time.Time) error {
	entries, e := os.ReadDir(directory)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	store := &Store{Directory: directory, NodeID: node, InstallationID: installation}
	for _, entry := range entries {
		if entry.Name() == "expired.jsonl" {
			if _, e = crypto.ReadPrivateFile(filepath.Join(directory, entry.Name()), 64<<20); e != nil {
				return e
			}
			continue
		}
		if entry.IsDir() || !batchName.MatchString(entry.Name()) {
			return fmt.Errorf("USAGE_PURGE_UNPROVEN_FILE")
		}
		batch, e := store.Read(entry.Name())
		if e != nil {
			return e
		}
		if !batch.Expired && !usageproto.Expired(batch.Minute, now) && (batch.Cursor < len(batch.Rows) || !batch.Released) {
			return fmt.Errorf("USAGE_UNCONFIRMED_BLOCKS_PURGE")
		}
	}
	return nil
}
