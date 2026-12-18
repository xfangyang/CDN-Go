package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/area"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/resourcelimit"
	"cdn-go/app/admin/service/internal/data/ent/scopedsetting"
	"cdn-go/pkg/configbundle"
	"cdn-go/pkg/configvalue"
	"cdn-go/pkg/edgepages"
	viewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/firewallsetting"
	"cdn-go/pkg/nginxsetting"
	"context"
	"encoding/json"
	"strconv"
)

type settingRow struct {
	ID, Revision uint64
	Values       map[string]json.RawMessage
}

func readSetting(ctx context.Context, c *ent.Client, category, scope string, id uint64) (settingRow, error) {
	if category == "RESOURCE" {
		row, e := c.ResourceLimit.Query().Where(resourcelimit.ScopeEQ(resourcelimit.Scope(scope)), resourcelimit.ScopeIDEQ(id)).Only(ctx)
		if ent.IsNotFound(e) {
			return settingRow{Values: map[string]json.RawMessage{}}, nil
		}
		if e != nil {
			return settingRow{}, e
		}
		return settingRow{row.ID, row.Revision, row.ValuesJSON}, nil
	}
	row, e := c.ScopedSetting.Query().Where(scopedsetting.CategoryEQ(scopedsetting.Category(category)), scopedsetting.ScopeEQ(scopedsetting.Scope(scope)), scopedsetting.ScopeIDEQ(id)).Only(ctx)
	if ent.IsNotFound(e) {
		return settingRow{Values: map[string]json.RawMessage{}}, nil
	}
	if e != nil {
		return settingRow{}, e
	}
	return settingRow{row.ID, row.Revision, row.ValuesJSON}, nil
}
func writeSetting(ctx context.Context, c *ent.Client, category, scope string, id uint64, row settingRow, values map[string]json.RawMessage, operator uint32) error {
	if category == "RESOURCE" {
		if row.ID == 0 {
			return c.ResourceLimit.Create().SetScope(resourcelimit.Scope(scope)).SetScopeID(id).SetValuesJSON(values).SetUpdatedBy(operator).Exec(ctx)
		}
		return c.ResourceLimit.UpdateOneID(row.ID).SetValuesJSON(values).SetUpdatedBy(operator).AddRevision(1).Exec(ctx)
	}
	if row.ID == 0 {
		return c.ScopedSetting.Create().SetCategory(scopedsetting.Category(category)).SetScope(scopedsetting.Scope(scope)).SetScopeID(id).SetValuesJSON(values).SetUpdatedBy(operator).Exec(ctx)
	}
	return c.ScopedSetting.UpdateOneID(row.ID).SetValuesJSON(values).SetUpdatedBy(operator).AddRevision(1).Exec(ctx)
}
func scopedLayers(ctx context.Context, c *ent.Client, category, scope string, id uint64) ([]map[string]json.RawMessage, []string, settingRow, error) {
	if e := biz.ValidateSettingScope(category, scope, id); e != nil {
		return nil, nil, settingRow{}, e
	}
	areaID := id
	if scope == "NODE" {
		n, e := nodeRow(ctx, c, id)
		if e != nil {
			return nil, nil, settingRow{}, e
		}
		areaID = n.AreaID
	}
	if scope != "GLOBAL" {
		if e := requireNodeArea(ctx, c, areaID, false); e != nil {
			return nil, nil, settingRow{}, e
		}
	}
	layers := []map[string]json.RawMessage{}
	sources := []string{}
	var row settingRow
	for _, level := range []string{"GLOBAL", "AREA", "NODE"} {
		target := uint64(0)
		if level == "AREA" {
			target = areaID
		}
		if level == "NODE" {
			target = id
		}
		var e error
		row, e = readSetting(ctx, c, category, level, target)
		if e != nil {
			return nil, nil, row, e
		}
		layers = append(layers, row.Values)
		sources = append(sources, level+":"+strconv.FormatUint(target, 10))
		if level == scope {
			break
		}
	}
	return layers, sources, row, nil
}
func getScoped(ctx context.Context, c *ent.Client, req *pb.GetScopedSettingRequest) (*pb.ScopedSetting, error) {
	layers, sources, row, e := scopedLayers(ctx, c, req.Category, req.Scope, req.ScopeId)
	if e != nil {
		return nil, e
	}
	effective, origins, e := biz.ResolveScoped(req.Category, layers...)
	if e != nil {
		return nil, e
	}
	schema, _ := biz.ScopedSchema(req.Category)
	raw, _ := json.Marshal(row.Values)
	value, _ := json.Marshal(effective)
	metadata, _ := json.Marshal(schema)
	dto := &pb.ScopedSetting{Category: req.Category, Scope: req.Scope, ScopeId: req.ScopeId, Revision: row.Revision, ValuesJson: string(raw), EffectiveJson: string(value), SchemaJson: string(metadata), Sources: map[string]string{}}
	if req.Category == "ERROR_PAGE" {
		dto.DefaultPages = edgepages.Files
	}
	for key, index := range origins {
		source := "DEFAULT"
		if index >= 0 {
			source = sources[index]
		}
		dto.Sources[key] = source
	}
	return dto, nil
}
func (r *NodeRepo) GetScoped(ctx context.Context, req *pb.GetScopedSettingRequest) (*pb.ScopedSetting, error) {
	if req == nil {
		return nil, biz.ConfigError("INVALID_REQUEST")
	}
	return getScoped(viewer.NewSystemViewerContext(ctx), r.client, req)
}
func (r *NodeRepo) UpdateScoped(ctx context.Context, req *pb.UpdateScopedSettingRequest, operator uint32) (result *pb.ScopedSetting, err error) {
	if req == nil {
		return nil, biz.ConfigError("INVALID_REQUEST")
	}
	if e := biz.ValidateSettingScope(req.Category, req.Scope, req.ScopeId); e != nil {
		return nil, e
	}
	if _, e := biz.CustomerUpdateFields(req.GetUpdateMask().GetPaths(), "values_json"); e != nil {
		return nil, e
	}
	values, e := configvalue.Object([]byte(req.ValuesJson))
	if e != nil {
		return nil, biz.ConfigError("INVALID_VALUE")
	}
	schema, _ := biz.ScopedSchema(req.Category)
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		_, _, row, e := scopedLayers(ctx, tx.Client(), req.Category, req.Scope, req.ScopeId)
		if e != nil {
			return e
		}
		if row.Revision != req.Revision {
			return biz.NodeError("CONFLICT_REVISION")
		}
		if req.Scope == "NODE" {
			if _, e = editableNode(ctx, tx.Client(), req.ScopeId); e != nil {
				return e
			}
		}
		next, e := schema.Patch(row.Values, values, req.RemovePaths)
		if e != nil {
			return biz.ConfigError("INVALID_VALUE")
		}
		if e = writeSetting(ctx, tx.Client(), req.Category, req.Scope, req.ScopeId, row, next, operator); e != nil {
			return e
		}
		result, e = getScoped(ctx, tx.Client(), &pb.GetScopedSettingRequest{Category: req.Category, Scope: req.Scope, ScopeId: req.ScopeId})
		if e != nil {
			return e
		}
		if req.Category == "RESOURCE" {
			return nil
		}
		q := tx.Node.Query().Where(node.DeletedAtIsNil())
		if req.Scope == "NODE" {
			q.Where(node.IDEQ(req.ScopeId))
		}
		if req.Scope == "AREA" {
			q.Where(node.AreaIDEQ(req.ScopeId))
		}
		nodes, e := q.All(ctx)
		if e != nil {
			return e
		}
		ids := []uint64{}
		for _, n := range nodes {
			if _, e = getScoped(ctx, tx.Client(), &pb.GetScopedSettingRequest{Category: req.Category, Scope: "NODE", ScopeId: n.ID}); e != nil {
				return e
			}
			ids = append(ids, n.ID)
		}
		if req.Category == "NGINX" && req.Scope == "GLOBAL" {
			areas, e := tx.Area.Query().Select(area.FieldID).All(ctx)
			if e != nil {
				return e
			}
			for _, a := range areas {
				if _, e = getScoped(ctx, tx.Client(), &pb.GetScopedSettingRequest{Category: "NGINX", Scope: "AREA", ScopeId: a.ID}); e != nil {
					return e
				}
			}
		}
		if req.Category == "NGINX" && req.Scope == "NODE" {
			u := tx.Node.UpdateOneID(req.ScopeId).AddRevision(1)
			projectNodeSettings(u, next)
			if e = u.Exec(ctx); e != nil {
				return e
			}
		}
		return RecordConfigChangeTx(ctx, tx, "scoped_setting", req.ScopeId, req.Category+"_UPDATED", ids, r.Now())
	})
	return result, err
}
func projectNodeSettings(u *ent.NodeUpdateOne, v map[string]json.RawMessage) {
	if b, ok := v["cache_dir"]; ok {
		var value string
		_ = json.Unmarshal(b, &value)
		u.SetCacheDir(value)
	} else {
		u.ClearCacheDir()
	}
	if b, ok := v["log_dir"]; ok {
		var value string
		_ = json.Unmarshal(b, &value)
		u.SetLogDir(value)
	} else {
		u.ClearLogDir()
	}
	if b, ok := v["proxy_cache_max_size"]; ok {
		var value uint64
		_ = json.Unmarshal(b, &value)
		u.SetCacheMaxSize(value)
	} else {
		u.ClearCacheMaxSize()
	}
}

// syncLegacySettings joins the caller's inventory transaction, before its sole outbox event. / U-048.
func syncLegacySettings(ctx context.Context, tx *ent.Tx, n *ent.Node, d *pb.Node, fields map[string]bool) error {
	if !fields["cache_dir"] && !fields["cache_max_size"] && !fields["log_dir"] {
		return nil
	}
	row, e := readSetting(ctx, tx.Client(), "NGINX", "NODE", n.ID)
	if e != nil {
		return e
	}
	overrides, e := biz.LegacyNodeOverrides(d.CacheDir, d.LogDir, d.CacheMaxSize)
	if e != nil {
		return e
	}
	next := map[string]json.RawMessage{}
	for k, v := range row.Values {
		next[k] = v
	}
	for _, key := range []string{"cache_dir", "log_dir", "proxy_cache_max_size"} {
		delete(next, key)
	}
	for k, v := range overrides {
		next[k] = v
	}
	return writeSetting(ctx, tx.Client(), "NGINX", "NODE", n.ID, row, next, 0)
}

type ScopedSnapshot struct{}

func (ScopedSnapshot) Snapshot(ctx context.Context, c *ent.Client, b *configbundle.Bundle) ([]string, error) {
	id, e := strconv.ParseUint(b.Node.ID, 10, 64)
	if e != nil {
		return nil, e
	}
	required := []string{}
	for _, category := range []string{"NGINX", "FIREWALL_CC", "FIREWALL_WAF", "ERROR_PAGE"} {
		layers, _, _, e := scopedLayers(ctx, c, category, "NODE", id)
		if e != nil {
			return nil, e
		}
		schema, _ := biz.ScopedSchema(category)
		explicit := map[string]json.RawMessage{}
		for _, v := range layers {
			explicit, e = schema.Patch(explicit, v, nil)
			if e != nil {
				return nil, e
			}
		}
		if category == "NGINX" {
			if _, e = nginxsetting.Resolve(explicit); e != nil {
				return nil, e
			}
			b.Nginx = explicit
			if len(explicit) > 0 {
				required = append(required, nginxsetting.Capability)
			}
		} else if category == "FIREWALL_CC" {
			// Sent only when an operator configured it, so nodes that predate the section keep working.
			// The node gets the resolved values: lists are parsed here, once. / R-CC-02, R-CC-07
			if len(explicit) == 0 {
				continue
			}
			cc, e := firewallsetting.Resolve(explicit)
			if e != nil {
				return nil, e
			}
			raw, e := json.Marshal(cc)
			if e != nil {
				return nil, e
			}
			b.Firewall["cc"] = raw
			required = append(required, firewallsetting.Capability)
			if cc.NeedsIPSet() {
				required = append(required, firewallsetting.IPSetCapability)
			}
		} else if category == "FIREWALL_WAF" {
			// Same rule as CC: only an operator's setting reaches the node, which needs the WAF
			// capability to read it (added by the bundle). / §9.14, M7-10
			if len(explicit) == 0 {
				continue
			}
			waf, e := firewallsetting.ResolveWAF(explicit)
			if e != nil {
				return nil, e
			}
			raw, e := json.Marshal(waf)
			if e != nil {
				return nil, e
			}
			b.Firewall["waf"] = raw
			required = append(required, configbundle.WAFCapability)
		} else {
			b.ErrorPages = map[string]string{}
			for key, raw := range explicit {
				var html string
				if json.Unmarshal(raw, &html) != nil {
					return nil, biz.ConfigError("INVALID_VALUE")
				}
				b.ErrorPages[key] = html
			}
		}
	}
	return required, nil
}
