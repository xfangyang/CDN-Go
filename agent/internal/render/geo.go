package render

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"cdn-go/agent/internal/assets"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
)

// ensureGeo puts the region database once under geo/ of the Agent's directory (§15), where every
// configuration generation reads the same copy, and returns its path. It is rewritten only when the Agent
// carries another version or the copy was damaged. / M8, R-CC-06
func (r Renderer) ensureGeo() (string, error) {
	root := r.GeoRoot
	if root == "" {
		root = r.EdgeRoot
	}
	if !safePath(root) {
		return "", fmt.Errorf("CONFIG_RENDER_PATH_INVALID")
	}
	directory := filepath.Join(root, "geo")
	path := filepath.Join(directory, "ip2region_v4.xdb")
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() {
		current, e := os.ReadFile(path)
		if e != nil {
			return "", e
		}
		if sum := sha256.Sum256(current); hex.EncodeToString(sum[:]) == assets.GeoSHA256 {
			return path, nil
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	data, err := assets.Geo()
	if err != nil {
		return "", err
	}
	_, missing := os.Lstat(directory)
	if err = state.AtomicWrite(path, data); err != nil {
		return "", err
	}
	if errors.Is(missing, os.ErrNotExist) {
		if err = ownership.Record(directory, true, false); err != nil {
			return "", err
		}
	}
	return path, ownership.Record(path, false, false)
}
