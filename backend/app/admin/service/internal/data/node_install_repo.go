package data

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/installtoken"
	"cdn-go/app/admin/service/internal/data/ent/upgradetarget"
	"cdn-go/pkg/agentproto"
	"cdn-go/pkg/nodeartifacts"
	"context"
)

// Installation derives the current component binding from durable, verified
// installation and per-node terminal upgrade records; heartbeat text is not authority. / U-050。
func (r *NodeAgentRepo) Installation(ctx context.Context, id uint64, token string) ([]nodeartifacts.Binding, error) {
	rows, pending, err := r.InstallationMetadata(ctx, id, token)
	if err == nil && pending {
		return nil, biz.AgentError("REPAIR_UPGRADE_PENDING")
	}
	return rows, err
}

func (r *NodeAgentRepo) InstallationMetadata(ctx context.Context, id uint64, token string) (result []nodeartifacts.Binding, pending bool, err error) {
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if r.Store.driver == "postgres" {
			if _, e := tx.Client().ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(493921436752901)); e != nil {
				return e
			}
		}
		query := tx.InstallToken.Query()
		if id != 0 {
			if token != "" {
				return biz.AgentError("INVALID_REQUEST")
			}
			if _, e := r.active(ctx, tx.Client(), id, false); e != nil {
				return e
			}
			query.Where(installtoken.ConsumedNodeIDEQ(id), installtoken.ConsumedAtNotNil())
		} else {
			if !agentproto.ValidToken(token) {
				return biz.AgentError("TOKEN_INVALID")
			}
			query.Where(installtoken.TokenHashEQ(biz.InstallTokenHash(token)))
		}
		initial, e := query.Only(ctx)
		if ent.IsNotFound(e) {
			return biz.AgentError("NOT_FOUND")
		}
		if e != nil {
			return e
		}
		if id == 0 && !biz.InstallTokenUsable(initial.ExpiresAt, initial.ConsumedAt, r.Store.Now()) {
			return biz.AgentError("TOKEN_INVALID")
		}
		for _, component := range []string{"agent", "openresty", "filebeat"} {
			binding, e := r.Catalog.Binding(initial.ReleaseVersion, component, initial.ManifestSha256)
			if e != nil {
				return biz.AgentError("UNAVAILABLE")
			}
			found := false
			for _, f := range initial.Files {
				if f.Component == component && f.Name == binding.File.Name && f.SHA256 == binding.File.SHA256 && f.Size == binding.File.Size {
					found = true
				}
			}
			if !found {
				return biz.AgentError("UNAVAILABLE")
			}
			result = append(result, binding)
		}
		if id == 0 {
			return nil
		}
		targets, e := tx.UpgradeTarget.Query().Where(upgradetarget.NodeIDEQ(id)).Order(upgradetarget.ByID()).All(ctx)
		if e != nil {
			return e
		}
		for _, t := range targets {
			if !upgradeTargetTerminal(t.Status) {
				pending = true
				continue
			}
			if t.StartedAt == nil {
				continue
			}
			if t.SourceVersion != result[0].Version {
				return biz.AgentError("REPAIR_BINDING_CONFLICT")
			}
			switch t.Status {
			case "ROLLED_BACK":
				if t.RollbackVersion != result[0].Version {
					return biz.AgentError("REPAIR_BINDING_CONFLICT")
				}
			case "SUCCEEDED":
				if t.HealthyAt == nil {
					return biz.AgentError("REPAIR_BINDING_CONFLICT")
				}
				b, e := tx.UpgradeBatch.Get(ctx, t.BatchID)
				if e != nil {
					return e
				}
				next, e := r.Catalog.Binding(b.Version, "agent", b.ManifestSha256)
				if e != nil || next.File.Name != b.AgentName || next.File.SHA256 != b.AgentSha256 || next.File.Size != b.AgentSize {
					return biz.AgentError("UNAVAILABLE")
				}
				result[0] = next
			default:
				return biz.AgentError("REPAIR_BINDING_CONFLICT")
			}
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return result, pending, nil
}
