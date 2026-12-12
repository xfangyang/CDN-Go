// Package installation maintains locally confirmed component repair bindings. / U-050.
package installation

import (
	"cdn-go/agent/internal/client"
	"cdn-go/agent/internal/config"
	"cdn-go/agent/internal/ownership"
	"cdn-go/agent/internal/state"
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/pkg/crypto"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"google.golang.org/protobuf/proto"
	"os"
	"path/filepath"
)

func Verify(rows []*pb.InstallationComponent, keyFile string) error {
	key, e := nodeartifacts.LoadPublicKey(keyFile)
	if e != nil {
		return e
	}
	if len(rows) != 3 {
		return fmt.Errorf("NODE_COMPONENTS_INVALID")
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if r == nil || seen[r.Component] || r.Size > 8<<30 {
			return fmt.Errorf("NODE_COMPONENTS_INVALID")
		}
		seen[r.Component] = true
		b := nodeartifacts.Binding{Component: r.Component, Version: r.Version, ManifestSHA256: r.ManifestSha256, File: licenseproto.ReleaseFile{Name: r.Name, SHA256: r.Sha256, Size: int64(r.Size)}, Signed: licenseproto.SignedRelease{Manifest: r.Manifest, Signature: r.Signature}}
		if e = b.Verify(key); e != nil {
			return e
		}
	}
	return nil
}

// Confirm runs only after a per-node terminal acknowledgement. No heartbeat
// version or batch result can advance the local repair binding.
func Confirm(ctx context.Context, c *client.Client, cfg config.Config, version string) error {
	journal := filepath.Join(cfg.Root, "install/ownership.json")
	if _, e := os.Lstat(journal); os.IsNotExist(e) {
		return nil
	} else if e != nil {
		return e
	}
	if c == nil {
		return fmt.Errorf("NODE_REPAIR_CLIENT_REQUIRED")
	}
	var response pb.InstallationResponse
	if e := c.JSON(ctx, "GET", "/agent/v1/installation", "", nil, &response, ""); e != nil {
		return e
	}
	if e := Verify(response.Components, cfg.ReleasePublicKeyFile); e != nil {
		return e
	}
	path := filepath.Join(cfg.Root, "install/components.json")
	raw, e := crypto.ReadPrivateFile(path, 256<<10)
	if e != nil {
		return e
	}
	var previous []*pb.InstallationComponent
	if json.Unmarshal(raw, &previous) != nil || Verify(previous, cfg.ReleasePublicKeyFile) != nil {
		return fmt.Errorf("NODE_REPAIR_BINDING_INVALID")
	}
	old := map[string]*pb.InstallationComponent{}
	for _, r := range previous {
		old[r.Component] = r
	}
	var agent *pb.InstallationComponent
	for _, r := range response.Components {
		if r.Component == "agent" {
			agent = r
			if r.Version != version {
				return fmt.Errorf("NODE_REPAIR_BINDING_CONFLICT")
			}
		}
		if r.Component != "agent" && !proto.Equal(old[r.Component], r) {
			return fmt.Errorf("NODE_REPAIR_BINDING_CONFLICT")
		}
	}
	if agent == nil {
		return fmt.Errorf("NODE_REPAIR_BINDING_CONFLICT")
	}
	binary := filepath.Join(cfg.Root, "bin/cdn-agent")
	info, e := os.Lstat(binary)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || uint64(info.Size()) != agent.Size {
		return fmt.Errorf("NODE_REPAIR_BINARY_CONFLICT")
	}
	content, e := os.ReadFile(binary)
	if e != nil {
		return e
	}
	sum := sha256.Sum256(content)
	if uint64(len(content)) != agent.Size || hex.EncodeToString(sum[:]) != agent.Sha256 {
		return fmt.Errorf("NODE_REPAIR_BINARY_CONFLICT")
	}
	if e = state.AtomicWrite(filepath.Join(cfg.Root, "install/artifacts", agent.Sha256), content); e != nil {
		return e
	}
	if e = ownership.Record(binary, false, false); e != nil {
		return e
	}
	raw, e = json.Marshal(response.Components)
	if e != nil {
		return e
	}
	return state.AtomicWrite(path, raw)
}
