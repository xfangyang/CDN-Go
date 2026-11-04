package main

import (
	"bytes"
	"cdn-go/agent/internal/state"
	"cdn-go/pkg/configbundle"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"
)

// This is an explicit one-group recovery tool, not Agent retention behavior.
// It archives only the eight files whose pre-GC hashes were already captured.
func recoverHistory(root string) error {
	fixtureRoot = filepath.Clean(root)
	receiptPath := filepath.Join(root, "evidence/protected-before-socket-fix.json")
	receiptRaw, err := os.ReadFile(receiptPath)
	if err != nil {
		return err
	}
	var receipt map[string]string
	if err = json.Unmarshal(receiptRaw, &receipt); err != nil {
		return err
	}
	var group struct {
		Group string `json:"group"`
	}
	if err = json.Unmarshal(read(filepath.Join(root, "manifest.json")), &group); err != nil {
		return err
	}
	if group.Group != "m406-edge-final-20261103a" {
		return fmt.Errorf("HISTORY_RECOVERY_GROUP_MISMATCH")
	}
	key := ed25519.PrivateKey(read("/fixture/material/signing.key"))
	if len(key) != ed25519.PrivateKeySize {
		return fmt.Errorf("HISTORY_RECOVERY_KEY_INVALID")
	}
	public := key.Public().(ed25519.PublicKey)
	type recovered struct {
		Role                                       string
		Version                                    uint64
		Name, OriginalPath, SHA256, SourceScenario string
		Bytes                                      []byte `json:"-"`
	}
	files := []recovered{}
	missing := map[string]bool{}
	for _, task := range []struct {
		role, scenario string
		id, version    uint64
	}{
		{"l1a", "single", 7, 11}, {"l1b", "origin_https", 17, 10},
		{"l2a", "origin_https", 8, 8}, {"l2b", "cache_only", 9, 6},
	} {
		var in input
		if err = json.Unmarshal(read(filepath.Join(root, "inputs", task.role+".json")), &in); err != nil {
			return err
		}
		if in.Role != task.role || in.ID != task.id {
			return fmt.Errorf("HISTORY_RECOVERY_NODE_MISMATCH")
		}
		src := &source{in: in, key: key, scenario: task.scenario}
		wire, metadata, err := src.Config(context.Background(), task.version, public)
		if err != nil {
			return err
		}
		if err = configbundle.Verify(public, metadata, wire); err != nil {
			return err
		}
		if _, err = configbundle.Decode(wire); err != nil {
			return err
		}
		meta, err := json.Marshal(metadata)
		if err != nil {
			return err
		}
		for _, file := range []struct {
			name string
			data []byte
		}{{"bundle.gz", wire}, {"metadata.json", meta}} {
			relative := filepath.ToSlash(filepath.Join(task.role, "agent/bundles", strconv.FormatUint(task.version, 10), file.name))
			expected, ok := receipt[relative]
			if !ok || !configbundle.ValidSHA(expected) {
				return fmt.Errorf("HISTORY_RECOVERY_RECEIPT_MISSING %s", relative)
			}
			if _, err = os.Lstat(filepath.Join(root, relative)); !os.IsNotExist(err) {
				return fmt.Errorf("HISTORY_RECOVERY_ACTIVE_PATH_NOT_MISSING %s", relative)
			}
			actual := configbundle.SHA256(file.data)
			if actual != expected {
				return fmt.Errorf("HISTORY_RECOVERY_SHA_MISMATCH %s expected=%s actual=%s", relative, expected, actual)
			}
			files = append(files, recovered{Role: task.role, Version: task.version, Name: file.name, OriginalPath: relative, SHA256: actual, SourceScenario: task.scenario, Bytes: file.data})
			missing[relative] = true
		}
	}
	// Verify every remaining pre-GC protected file. AppliedVersion and the test
	// executable intentionally advance; stable identity bindings were checked by fix-sockets.
	verified := 0
	for relative, expected := range receipt {
		if missing[relative] || relative == "l2-fixture" || filepath.Base(relative) == "identity.json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			return err
		}
		if configbundle.SHA256(data) != expected {
			return fmt.Errorf("HISTORY_RECOVERY_RETAINED_FILE_CHANGED %s", relative)
		}
		verified++
	}
	// Do not write any candidate until all eight original hashes and remaining
	// protected files have passed. Never restore files into the Agent's active store.
	archive := filepath.Join(root, "evidence/history-reconstructed-after-gc")
	if err = state.PrivateDirectory(archive); err != nil {
		return err
	}
	for _, file := range files {
		dir := filepath.Join(archive, file.Role, strconv.FormatUint(file.Version, 10))
		if err = state.PrivateDirectory(dir); err != nil {
			return err
		}
		path := filepath.Join(dir, file.Name)
		if info, err := os.Lstat(path); err == nil {
			if !info.Mode().IsRegular() || configbundle.SHA256(read(path)) != file.SHA256 {
				return fmt.Errorf("HISTORY_RECOVERY_ARCHIVE_CONFLICT")
			}
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if err = state.AtomicWrite(path, file.Bytes); err != nil {
			return err
		}
	}
	manifest := map[string]any{
		"scope":                           "Exactly eight M4-06 fixture files reconstructed after normal Agent latest-five GC",
		"provenance":                      "Rebuilt from original captured inputs/challenge/certificates/signing key; every byte equals the pre-GC SHA256 receipt",
		"not_original_physical_retention": true, "not_restored_to_active_store": true, "business_scenarios_replayed": false,
		"engineering_error": "The environment-only signed version advance was not preceded by a physical history archive; normal Agent GC removed one old directory per node",
		"receipt":           receiptPath, "receipt_sha256": configbundle.SHA256(receiptRaw), "files": files,
		"remaining_pre_gc_files_verified": verified, "verified_at": time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err = save(filepath.Join(archive, "manifest.json"), manifest); err != nil {
		return err
	}
	fmt.Println("HISTORY_RECONSTRUCTED_HASH_VERIFIED", len(files), "files; retained files verified", verified)
	return nil
}

func verifyActiveHistory(root string) error {
	key := ed25519.PrivateKey(read(filepath.Join(root, "material/signing.key")))
	if len(key) != ed25519.PrivateKeySize {
		return fmt.Errorf("ACTIVE_VERIFY_KEY_INVALID")
	}
	public := key.Public().(ed25519.PublicKey)
	var progress struct {
		Roles map[string]struct {
			Before struct{ Version uint64 }
			After  struct {
				Version        uint64
				InstallationID string `json:"installation_id"`
			}
		}
	}
	if err := json.Unmarshal(read(filepath.Join(root, "evidence/socket-fix-progress.json")), &progress); err != nil {
		return err
	}
	result := map[string]any{}
	for _, role := range []string{"l1a", "l1b", "l2a", "l2b"} {
		var in input
		if err := json.Unmarshal(read(filepath.Join(root, "inputs", role+".json")), &in); err != nil {
			return err
		}
		entry := progress.Roles[role]
		var identity struct {
			NodeID         string `json:"node_id"`
			AppliedVersion string `json:"applied_version"`
			InstallationID string `json:"installation_id"`
			Public         []byte `json:"config_signing_public_key"`
		}
		if err := json.Unmarshal(read(filepath.Join(root, role, "agent/state/identity.json")), &identity); err != nil {
			return err
		}
		if identity.NodeID != strconv.FormatUint(in.ID, 10) || identity.AppliedVersion != strconv.FormatUint(entry.After.Version, 10) || identity.InstallationID != entry.After.InstallationID || !bytes.Equal(identity.Public, public) {
			return fmt.Errorf("ACTIVE_VERIFY_IDENTITY_MISMATCH %s", role)
		}
		entries, err := os.ReadDir(filepath.Join(root, role, "agent/bundles"))
		if err != nil {
			return err
		}
		versions := []uint64{}
		for _, dir := range entries {
			version, err := strconv.ParseUint(dir.Name(), 10, 63)
			if err != nil || !dir.IsDir() || version == 0 || strconv.FormatUint(version, 10) != dir.Name() {
				return fmt.Errorf("ACTIVE_VERIFY_DIRECTORY_INVALID")
			}
			path := filepath.Join(root, role, "agent/bundles", dir.Name())
			wire := read(filepath.Join(path, "bundle.gz"))
			var metadata configbundle.Metadata
			if err = json.Unmarshal(read(filepath.Join(path, "metadata.json")), &metadata); err != nil {
				return err
			}
			if metadata.NodeID != in.ID || metadata.Version != version {
				return fmt.Errorf("ACTIVE_VERIFY_METADATA_MISMATCH")
			}
			if err = configbundle.Verify(public, metadata, wire); err != nil {
				return err
			}
			bundle, err := configbundle.Decode(wire)
			if err != nil {
				return err
			}
			if bundle.Node.ID != identity.NodeID || bundle.SchemaVersion != metadata.Schema {
				return fmt.Errorf("ACTIVE_VERIFY_BUNDLE_MISMATCH")
			}
			versions = append(versions, version)
		}
		slices.Sort(versions)
		if !slices.Contains(versions, entry.After.Version) || !slices.Contains(versions, entry.Before.Version) {
			return fmt.Errorf("ACTIVE_VERIFY_CURRENT_ROLLBACK_MISSING")
		}
		pointer, err := os.Readlink(filepath.Join(root, role, "edge/current"))
		if err != nil {
			return err
		}
		if pointer != filepath.Join("/fixture", role, "agent/bundles", strconv.FormatUint(entry.After.Version, 10), "runtime") {
			return fmt.Errorf("ACTIVE_VERIFY_POINTER_MISMATCH")
		}
		result[role] = map[string]any{"current": entry.After.Version, "rollback": entry.Before.Version, "installation_id": identity.InstallationID, "all_signatures_and_canonical_bundles_verified": versions}
	}
	if err := save(filepath.Join(root, "evidence/active-current-rollback-verified.json"), result); err != nil {
		return err
	}
	fmt.Println("ACTIVE_CURRENT_ROLLBACK_SIGNATURES_VERIFIED", len(result), "nodes")
	return nil
}
