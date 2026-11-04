package data

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"cdn-go/pkg/configbundle"
)

// ConfigSnapshotSource is a read-only extension for M4-M7 real domains.
// Its writers must join the config/inventory fence; no production fake site or DNS adapters are installed.
type ConfigSnapshotSource interface {
	Snapshot(context.Context, *ent.Client, *configbundle.Bundle) ([]string, error)
}

func (r *NodeConfigRepo) snapshot(ctx context.Context, tx *ent.Tx, n *ent.Node, s *ent.ConfigState) (configbundle.Bundle, []string, error) {
	keys := configbundle.Keys{}
	if s.KeysCiphertext != "" {
		raw, e := r.System.secrets.Open(biz.ConfigKeysAAD(n.ID), s.KeysCiphertext)
		if e != nil {
			return configbundle.Bundle{}, nil, e
		}
		e = json.Unmarshal(raw, &keys)
		clear(raw)
		if e != nil {
			return configbundle.Bundle{}, nil, e
		}
	}
	day := r.Store.Now().UTC().Format("2006-01-02")
	if keys.Day != day {
		next := make([]byte, 32)
		if _, e := rand.Read(next); e != nil {
			return configbundle.Bundle{}, nil, e
		}
		keys = configbundle.Keys{Day: day, Current: base64.RawURLEncoding.EncodeToString(next), Previous: keys.Current}
		clear(next)
		raw, e := json.Marshal(keys)
		if e != nil {
			return configbundle.Bundle{}, nil, e
		}
		sealed, e := r.System.secrets.Seal(biz.ConfigKeysAAD(n.ID), raw)
		clear(raw)
		if e != nil {
			return configbundle.Bundle{}, nil, e
		}
		if e = tx.ConfigState.UpdateOneID(s.ID).SetKeyDay(day).SetKeysCiphertext(sealed).Exec(ctx); e != nil {
			return configbundle.Bundle{}, nil, e
		}
	}
	return r.snapshotInputs(ctx, tx.Client(), n, keys)
}

// snapshotInputs is read-only and shared by publication and retry capability checks.
// It never rotates keys or persists a speculative configuration. / M4-06。
func (r *NodeConfigRepo) snapshotInputs(ctx context.Context, c *ent.Client, n *ent.Node, keys configbundle.Keys) (configbundle.Bundle, []string, error) {
	ips, e := c.NodeIP.Query().Where(nodeip.NodeIDEQ(n.ID), nodeip.EnabledEQ(true)).Order(nodeip.ByIP()).All(ctx)
	if e != nil {
		return configbundle.Bundle{}, nil, e
	}
	addresses := []string{n.MainIP}
	for _, ip := range ips {
		if !slices.Contains(addresses, ip.IP) {
			addresses = append(addresses, ip.IP)
		}
	}
	b := configbundle.Empty(configbundle.Node{ID: strconv.FormatUint(n.ID, 10), Type: string(*n.Type), AreaID: strconv.FormatUint(n.AreaID, 10), Name: n.Name, IPs: addresses}, keys)
	required := []string{}
	for _, source := range r.Sources {
		caps, e := source.Snapshot(ctx, c, &b)
		if e != nil {
			return b, nil, e
		}
		required = append(required, caps...)
	}
	required = append(required, configbundle.RequiredCapabilities(b)...)
	slices.Sort(required)
	required = slices.Compact(required)
	return b, required, nil
}
