package data

import (
	"context"
	"crypto/ed25519"
	"errors"
	"strconv"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/nodeconfigversion"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/configbundle"
)

type PackageUsageQueryRepo struct {
	configs *NodeConfigRepo
	reader  PackageUsageHistoryReader
}

func NewPackageUsageQueryRepo(configs *NodeConfigRepo, reader PackageUsageHistoryReader) *PackageUsageQueryRepo {
	return &PackageUsageQueryRepo{configs: configs, reader: reader}
}

type appliedPackageConfig struct {
	version  uint64
	sha      string
	nodeType string
	owners   map[uint64]uint64
}

// Load the confirmed applied version and verify the original signed bytes.
// U-082 / R-CFG-03：只使用已确认应用的配置，核验节点、版本和签名。
func (r *PackageUsageQueryRepo) appliedConfig(ctx context.Context, client *ent.Client, nodeID uint64, evidence *ent.NodePackageActivity) (*appliedPackageConfig, error) {
	state, err := configStateRow(ctx, client, nodeID, false)
	if ent.IsNotFound(err) || (err == nil && state.AppliedVersion == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if evidence != nil && evidence.ConfigVersion != state.AppliedVersion {
		return nil, nil
	}
	version, err := r.configs.version(ctx, client, nodeID, state.AppliedVersion)
	if err != nil {
		return nil, errors.Join(biz.ConfigError("INVALID_BLOB"), err)
	}
	if evidence != nil && evidence.ConfigSha256 != version.BlobSha256 {
		return nil, nil
	}
	if version.Status != nodeconfigversion.StatusSYNCED || len(r.configs.Signer) != ed25519.PrivateKeySize || r.configs.System == nil {
		return nil, biz.ConfigError("INVALID_BLOB")
	}
	blob, err := client.ConfigBlob.Get(ctx, version.BlobSha256)
	if err != nil {
		return nil, errors.Join(biz.ConfigError("INVALID_BLOB"), err)
	}
	raw, err := r.configs.System.secrets.Open(biz.ConfigBlobAAD(blob.ID), blob.ContentCiphertext)
	if err != nil {
		return nil, errors.Join(biz.ConfigError("INVALID_BLOB"), err)
	}
	defer clear(raw)
	metadata := configbundle.Metadata{NodeID: nodeID, Version: version.Version, SHA256: blob.ID,
		Schema: version.SchemaVersion, Size: blob.Size, Signature: version.Signature}
	if err = configbundle.Verify(r.configs.Signer.Public().(ed25519.PublicKey), metadata, raw); err != nil {
		return nil, errors.Join(biz.ConfigError("INVALID_BLOB"), err)
	}
	bundle, err := configbundle.Decode(raw)
	if err != nil {
		return nil, errors.Join(biz.ConfigError("INVALID_BLOB"), err)
	}
	if bundle.Node.ID != strconv.FormatUint(nodeID, 10) || bundle.SchemaVersion != version.SchemaVersion {
		return nil, biz.ConfigError("INVALID_BLOB")
	}
	owners, err := packageBundleOwners(bundle)
	if err != nil {
		return nil, errors.Join(biz.ConfigError("INVALID_BLOB"), err)
	}
	return &appliedPackageConfig{version: version.Version, sha: blob.ID, nodeType: bundle.Node.Type, owners: owners}, nil
}

// Configuration binds a package to its resource owner. Conflicting bindings
// make that package's aggregate unprovable. / U-082：配置中归属冲突的套餐不采信。
func packageBundleOwners(bundle configbundle.Bundle) (map[uint64]uint64, error) {
	owners := make(map[uint64]uint64)
	add := func(packageID, userID string) error {
		pkg, pkgErr := agentproto.ParseID(packageID)
		user, userErr := agentproto.ParseID(userID)
		if pkgErr != nil || userErr != nil || !biz.ValidNodeID(pkg) || !biz.ValidNodeID(user) {
			return configbundle.ErrInvalid
		}
		if previous, exists := owners[pkg]; exists && previous != user {
			owners[pkg] = 0
		} else {
			owners[pkg] = user
		}
		return nil
	}
	for _, raw := range bundle.Sites {
		if bundle.SchemaVersion == configbundle.L2SchemaVersion {
			site, err := configbundle.ParseV2Site(raw)
			if err != nil {
				return nil, err
			}
			if err = add(site.UserPackageID, site.UserID); err != nil {
				return nil, err
			}
		} else {
			site, err := configbundle.ParseSite(raw)
			if err != nil {
				return nil, err
			}
			if err = add(site.UserPackageID, site.UserID); err != nil {
				return nil, err
			}
		}
	}
	for _, raw := range bundle.Streams {
		parse := configbundle.ParseStream
		if bundle.SchemaVersion == configbundle.L2SchemaVersion {
			parse = func(raw []byte) (configbundle.StreamPolicy, error) {
				v, err := configbundle.ParseV2Stream(raw)
				return v.StreamPolicy, err
			}
		}
		stream, err := parse(raw)
		if err != nil {
			return nil, err
		}
		if err = add(stream.UserPackageID, stream.UserID); err != nil {
			return nil, err
		}
	}
	return owners, nil
}
