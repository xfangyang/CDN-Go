package data

import (
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/nodeip"
	"context"
)

func (r *NodeRepo) AddIPs(ctx context.Context, req *pb.AddNodeIPsRequest) (result *pb.Node, err error) {
	if req == nil {
		return nil, biz.NodeError("INVALID_REQUEST")
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := editableNode(ctx, tx.Client(), req.NodeId)
		if e != nil {
			return e
		}
		if n.Revision != req.Revision {
			return biz.NodeError("CONFLICT_REVISION")
		}
		values, e := biz.AdditionalIPv4(n.MainIP, req.Ips)
		if e != nil {
			return e
		}
		for _, ip := range values {
			exists, e := tx.NodeIP.Query().Where(nodeip.NodeIDEQ(n.ID), nodeip.IPEQ(ip)).Exist(ctx)
			if e != nil {
				return e
			}
			if !exists {
				if e = tx.NodeIP.Create().SetNodeID(n.ID).SetIP(ip).Exec(ctx); e != nil {
					return e
				}
			}
		}
		n, e = tx.Node.UpdateOne(n).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = RecordConfigChangeTx(ctx, tx, "node", n.ID, "NODE_IP_CHANGED", []uint64{n.ID}, r.Now()); e != nil {
			return e
		}
		if e = recordL2InventoryChangeTx(ctx, tx, "node", n.ID, "L2_NODE_IP_CHANGED", r.Now()); e != nil {
			return e
		}
		result = nodeBaseDTO(n)
		return r.fillNodeDetails(ctx, tx.Client(), []*pb.Node{result})
	})
	return result, err
}
func ownedNodeIP(ctx context.Context, c *ent.Client, nodeID, id, revision uint64) (*ent.NodeIP, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	ip, err := c.NodeIP.Query().Where(nodeip.IDEQ(id), nodeip.NodeIDEQ(nodeID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.NodeError("NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	if ip.Revision != revision {
		return nil, biz.NodeError("CONFLICT_REVISION")
	}
	return ip, nil
}
func (r *NodeRepo) UpdateIP(ctx context.Context, req *pb.UpdateNodeIPRequest) (result *pb.Node, err error) {
	if req == nil || req.Data == nil || req.Data.Id != 0 || req.Data.NodeId != 0 || req.Data.Ip != "" || req.Data.Revision != 0 {
		return nil, biz.NodeError("READ_ONLY_FIELD")
	}
	fields, err := biz.NodeUpdateFields(req.GetUpdateMask().GetPaths(), "enabled", "sort", "remark")
	if err != nil {
		return nil, err
	}
	err = r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := editableNode(ctx, tx.Client(), req.NodeId)
		if e != nil {
			return e
		}
		ip, e := ownedNodeIP(ctx, tx.Client(), n.ID, req.Id, req.Revision)
		if e != nil {
			return e
		}
		previousEnabled := ip.Enabled
		d := nodeIPDTO(ip)
		mergeNodeFields(d, req.Data, fields)
		if len(d.GetRemark()) > 2000 {
			return biz.NodeError("INVALID_REQUEST")
		}
		if e = tx.NodeIP.UpdateOne(ip).SetEnabled(d.GetEnabled()).SetSort(d.GetSort()).SetRemark(d.GetRemark()).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
		if previousEnabled != d.GetEnabled() {
			changed, e := tx.NodeIP.Get(ctx, ip.ID)
			if e != nil {
				return e
			}
			for _, refs := range r.References {
				if project, ok := refs.(NodeIPReferenceChanges); ok {
					if e = project.NodeIPChangedTx(ctx, tx, changed); e != nil {
						return e
					}
				}
			}
		}
		n, e = tx.Node.UpdateOne(n).AddRevision(1).Save(ctx)
		if e != nil {
			return e
		}
		if e = RecordConfigChangeTx(ctx, tx, "node", n.ID, "NODE_IP_CHANGED", []uint64{n.ID}, r.Now()); e != nil {
			return e
		}
		if e = recordL2InventoryChangeTx(ctx, tx, "node", n.ID, "L2_NODE_IP_CHANGED", r.Now()); e != nil {
			return e
		}
		result = nodeBaseDTO(n)
		return r.fillNodeDetails(ctx, tx.Client(), []*pb.Node{result})
	})
	return result, err
}
func (r *NodeRepo) DeleteIP(ctx context.Context, req *pb.DeleteNodeIPRequest) error {
	if req == nil {
		return biz.NodeError("INVALID_REQUEST")
	}
	return r.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		n, e := editableNode(ctx, tx.Client(), req.NodeId)
		if e != nil {
			return e
		}
		ip, e := ownedNodeIP(ctx, tx.Client(), n.ID, req.Id, req.Revision)
		if e != nil {
			return e
		}
		// R-NODE-04: future real line/DNS guards run before monitor soft deletion.
		if len(r.References) == 0 {
			if e = checkLifecycleReferenceTables(ctx, tx.Client(), r.driver); e != nil {
				return e
			}
		}
		for _, check := range r.References {
			if e = check.CheckIPDeletion(ctx, tx.Client(), ip); e != nil {
				return e
			}
		}
		for _, check := range r.References {
			if e = check.DeleteIPMonitorTargets(ctx, tx.Client(), ip); e != nil {
				return e
			}
		}
		if e = tx.NodeIP.DeleteOne(ip).Exec(ctx); e != nil {
			return e
		}
		if e = tx.Node.UpdateOne(n).AddRevision(1).Exec(ctx); e != nil {
			return e
		}
		if e = RecordConfigChangeTx(ctx, tx, "node", n.ID, "NODE_IP_REMOVED", []uint64{n.ID}, r.Now()); e != nil {
			return e
		}
		return recordL2InventoryChangeTx(ctx, tx, "node", n.ID, "L2_NODE_IP_REMOVED", r.Now())
	})
}
