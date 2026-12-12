package data

import (
	pb "cdn-go/api/gen/go/cdn/agent/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/installtoken"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/nodeagent"
	"cdn-go/app/admin/service/internal/data/ent/nodetask"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/pkg/agentproto"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/nodeartifacts"
	"context"
	"crypto/subtle"
	"errors"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/proto"
)

// AgentVersions is supplied by M3-03's real published-version repository. / 尚无发布版本时返回零。
type AgentVersions interface {
	DesiredVersion(context.Context, uint64) (uint64, error)
}
type NodeAgentRepo struct {
	Monitors             *MonitorRepo
	Store                *NodeRepo
	Secrets              biz.SecretStore
	Catalog              *nodeartifacts.Catalog
	Versions             AgentVersions
	Metrics              *NodeMetricRepo
	StorePackageActivity func(context.Context, *ent.Tx, uint64, uint64, time.Time, *pb.PackageActivity) error
}

func NewNodeAgentRepo(store *NodeRepo, secrets biz.SecretStore, catalog *nodeartifacts.Catalog) *NodeAgentRepo {
	return &NodeAgentRepo{Store: store, Secrets: secrets, Catalog: catalog}
}
func (r *NodeAgentRepo) transaction(ctx context.Context, run func(context.Context, *ent.Tx) error) (err error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	tx, err := r.Store.client.Tx(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err = run(ctx, tx); err != nil {
		return err
	}
	err = tx.Commit()
	committed = err == nil
	return err
}

// RegisterAgent atomically creates one counted node and consumes one token. / R-AGENT-02 / R-LIC-06。
func (r *NodeAgentRepo) RegisterAgent(ctx context.Context, req *pb.RegisterRequest) (id uint64, err error) {
	if agentproto.ValidateRegister(req) != nil {
		return 0, biz.AgentError("INVALID_REQUEST")
	}
	if r.Store.License != nil {
		if _, _, _, e := r.Store.License.state(ctx); e != nil {
			return 0, e
		}
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		// The same order as inventory mutations: license row, then inventory fence.
		var licenseRow *ent.LicenseRuntime
		if r.Store.License != nil {
			var e error
			licenseRow, e = r.Store.License.row(ctx, tx.Client(), true)
			if e != nil {
				return e
			}
		}
		if r.Store.driver == "postgres" {
			if _, e := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); e != nil {
				return e
			}
		}
		q := tx.InstallToken.Query().Where(installtoken.TokenHashEQ(biz.InstallTokenHash(req.InstallToken)))
		if r.Store.driver == "postgres" {
			q.ForUpdate()
		}
		token, e := q.Only(ctx)
		if ent.IsNotFound(e) {
			return biz.AgentError("TOKEN_INVALID")
		}
		if e != nil {
			return e
		}
		hash := agentproto.CredentialHash(req.Credential)
		if token.ConsumedAt != nil {
			if token.ConsumedNodeID == nil {
				return biz.AgentError("REGISTRATION_CONFLICT")
			}
			a, e := tx.NodeAgent.Query().Where(nodeagent.NodeIDEQ(*token.ConsumedNodeID), nodeagent.InstallationIDEQ(req.InstallationId), nodeagent.RegistrationRequestIDEQ(req.RegistrationRequestId), nodeagent.CredentialHashEQ(hash), nodeagent.CredentialRevokedAtIsNil()).Only(ctx)
			if ent.IsNotFound(e) {
				return biz.AgentError("REGISTRATION_CONFLICT")
			}
			if e != nil {
				return e
			}
			n, e := tx.Node.Query().Where(node.IDEQ(a.NodeID), node.DeletedAtIsNil()).Only(ctx)
			if ent.IsNotFound(e) {
				return biz.AgentError("REGISTRATION_CONFLICT")
			}
			if e != nil {
				return e
			}
			id = n.ID
			return nil
		}
		now := r.Store.Now().UTC()
		if !biz.InstallTokenUsable(token.ExpiresAt, token.ConsumedAt, now) {
			return biz.AgentError("TOKEN_INVALID")
		}
		if r.Store.License == nil {
			return biz.AgentError("UNAVAILABLE")
		}
		if e = r.Store.License.CheckWriteClient(ctx, tx.Client()); e != nil {
			return e
		}
		grant, mode, _ := r.Store.License.evaluate(licenseRow, r.Store.License.Now())
		if grant == nil || !mode.Writable() {
			return biz.LicenseDenied()
		}
		count, e := tx.Node.Query().Where(node.DeletedAtIsNil()).Count(ctx)
		if e != nil {
			return e
		}
		if uint64(count) >= uint64(grant.NodeLimit) {
			return biz.AgentError("NODE_LIMIT")
		}
		duplicate, e := tx.NodeAgent.Query().Where(nodeagent.Or(nodeagent.InstallationIDEQ(req.InstallationId), nodeagent.RegistrationRequestIDEQ(req.RegistrationRequestId), nodeagent.CredentialHashEQ(hash))).Exist(ctx)
		if e != nil {
			return e
		}
		if duplicate {
			return biz.AgentError("REGISTRATION_CONFLICT")
		}
		if e = requireNodeArea(ctx, tx.Client(), token.AreaID, true); e != nil {
			return e
		}
		n, e := tx.Node.Create().SetAreaID(token.AreaID).SetName(req.Hostname).SetMainIP(req.MainIp).SetStatus(node.StatusPENDING_INIT).Save(ctx)
		if e != nil {
			return e
		}
		sealed, e := r.Secrets.Seal(biz.NodeAgentCredentialAAD(n.ID), req.Credential)
		if e != nil {
			return e
		}
		if e = tx.NodeAgent.Create().SetNodeID(n.ID).SetInstallationID(req.InstallationId).SetRegistrationRequestID(req.RegistrationRequestId).SetCredentialHash(hash).SetCredentialCiphertext(sealed).SetAgentVersion(req.AgentVersion).SetOpenrestyVersion(req.OpenrestyVersion).SetCapabilities(append([]string{}, req.Capabilities...)).SetSupportedSchemaVersions(append([]uint32{}, req.SupportedSchemaVersions...)).SetReportedIps(append([]string{}, req.Ips...)).SetOs(req.Os).SetArch(req.Arch).Exec(ctx); e != nil {
			return e
		}
		if e = tx.InstallToken.UpdateOneID(token.ID).SetConsumedAt(now).SetConsumedNodeID(n.ID).Exec(ctx); e != nil {
			return e
		}
		id = n.ID
		return nil
	})
	return id, err
}
func (r *NodeAgentRepo) active(ctx context.Context, c *ent.Client, id uint64, lock bool) (*ent.NodeAgent, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.AgentError("AUTHENTICATION_FAILED")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	q := c.NodeAgent.Query().Where(nodeagent.NodeIDEQ(id), nodeagent.CredentialRevokedAtIsNil())
	if lock && r.Store.driver == "postgres" {
		q.ForUpdate()
	}
	a, e := q.Only(ctx)
	if ent.IsNotFound(e) {
		return nil, biz.AgentError("AUTHENTICATION_FAILED")
	}
	if e != nil {
		return nil, e
	}
	exists, e := c.Node.Query().Where(node.IDEQ(id), node.DeletedAtIsNil()).Exist(ctx)
	if e != nil {
		return nil, e
	}
	if !exists {
		return nil, biz.AgentError("AUTHENTICATION_FAILED")
	}
	return a, nil
}
func (r *NodeAgentRepo) Credential(ctx context.Context, id uint64) ([]byte, error) {
	a, err := r.active(ctx, r.Store.client, id, false)
	if err != nil {
		return nil, err
	}
	plain, err := r.Secrets.Open(biz.NodeAgentCredentialAAD(id), a.CredentialCiphertext)
	if err != nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	if len(plain) != agentproto.CredentialBytes || subtle.ConstantTimeCompare([]byte(agentproto.CredentialHash(plain)), []byte(a.CredentialHash)) != 1 {
		clear(plain)
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return plain, nil
}
func (r *NodeAgentRepo) HeartbeatAgent(ctx context.Context, id uint64, req *pb.HeartbeatRequest) error {
	if agentproto.ValidateHeartbeat(req) != nil {
		return biz.AgentError("INVALID_REQUEST")
	}
	ctx = biz.WithAgentIngest(ctx)
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		recordPackageActivity := r.StorePackageActivity != nil && req.PackageActivity != nil
		if r.Monitors != nil || recordPackageActivity {
			if e := r.Store.lockInventoryTx(ctx, tx); e != nil {
				return e
			}
		}
		a, err := r.active(ctx, tx.Client(), id, true)
		if err != nil {
			return err
		}
		now := r.Store.Now().UTC()
		if err = tx.NodeAgent.UpdateOneID(a.ID).SetLastHeartbeatAt(now).SetOnline(true).SetAgentVersion(req.AgentVersion).SetOpenrestyVersion(req.OpenrestyVersion).SetCapabilities(append([]string{}, req.Capabilities...)).SetSupportedSchemaVersions(append([]uint32{}, req.SupportedSchemaVersions...)).SetReportedAppliedVersion(req.AppliedVersion).SetMetrics(proto.Clone(req.Metrics).(*pb.Metrics)).Exec(ctx); err != nil {
			return err
		}
		if r.Metrics != nil {
			if err = r.Metrics.HeartbeatTx(ctx, tx, id, req, now); err != nil {
				return err
			}
		}
		if recordPackageActivity {
			if err = r.StorePackageActivity(ctx, tx, id, req.AppliedVersion, now, req.PackageActivity); err != nil {
				return err
			}
		}
		if r.Monitors != nil {
			return r.Monitors.BandwidthTx(ctx, tx, id, req)
		}
		return nil
	})
}
func (r *NodeAgentRepo) DesiredVersion(ctx context.Context, id uint64) (uint64, error) {
	if _, err := r.active(ctx, r.Store.client, id, false); err != nil {
		return 0, err
	}
	n, e := nodeRow(appViewer.NewSystemViewerContext(ctx), r.Store.client, id)
	if e != nil {
		return 0, e
	}
	if n.Status != node.StatusENABLED {
		return 0, nil
	}
	if r.Versions != nil {
		return r.Versions.DesiredVersion(ctx, id)
	}
	return 0, nil
}
func (r *NodeAgentRepo) HasNodeTasks(ctx context.Context, id uint64) (bool, error) {
	if _, err := r.active(ctx, r.Store.client, id, false); err != nil {
		return false, err
	}
	enabled, err := nodeAllowsTasks(ctx, r.Store.client, id)
	if err != nil || !enabled {
		return false, err
	}
	return r.Store.client.Outbox.Query().Where(outbox.StatusIn(outbox.StatusPENDING, outbox.StatusRETRY, outbox.StatusRUNNING), func(s *entsql.Selector) {
		t := entsql.Table(nodetask.Table)
		sub := entsql.Select(t.C(nodetask.FieldOutboxID)).From(t).Where(entsql.EQ(t.C(nodetask.FieldNodeID), id))
		s.Where(entsql.In(s.C(outbox.FieldID), sub))
	}).Exist(ctx)

}
func (r *NodeAgentRepo) OpenArtifact(ctx context.Context, id uint64, token, name string) (*nodeartifacts.Download, error) {
	if id != 0 {
		bindings, e := r.Installation(ctx, id, token)
		if e != nil {
			return nil, e
		}
		for _, b := range bindings {
			if b.File.Name == name {
				return r.Catalog.Open(b.Version, name, b.ManifestSHA256)
			}
		}
		return nil, biz.AgentError("NOT_FOUND")
	}
	var binding *ent.InstallToken
	var err error
	if !agentproto.ValidToken(token) {
		return nil, biz.AgentError("TOKEN_INVALID")
	}
	binding, err = r.Store.client.InstallToken.Query().Where(installtoken.TokenHashEQ(biz.InstallTokenHash(token))).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.AgentError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	if id == 0 && !biz.InstallTokenUsable(binding.ExpiresAt, binding.ConsumedAt, r.Store.Now()) {
		return nil, biz.AgentError("TOKEN_INVALID")
	}
	allowed := false
	for _, file := range binding.Files {
		if file.Name == name {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, biz.AgentError("NOT_FOUND")
	}
	// M3-08 will add explicit upgrade-target grants; M3-02 can only read this registration's release.
	reader, err := r.Catalog.Open(binding.ReleaseVersion, name, binding.ManifestSha256)
	if err != nil {
		return nil, biz.AgentError("UNAVAILABLE")
	}
	return reader, nil
}
