package data

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	agentpb "cdn-go/api/gen/go/cdn/agent/service/v1"
	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/activeban"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitedomain"
	"cdn-go/app/admin/service/internal/data/ent/unblocktask"

	appViewer "cdn-go/pkg/entgo/viewer"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// BanRepo keeps the bans the nodes report and lifts them early with node tasks.
// / §9.12 拉黑日志、§8.10 cdn_active_ban、cdn_unblock_task，M7-07
type BanRepo struct {
	nodes *NodeRepo
	tasks NodeTaskQueue
}

func NewBanRepo(nodes *NodeRepo, tasks NodeTaskQueue) *BanRepo {
	return &BanRepo{nodes: nodes, tasks: tasks}
}

func (r *BanRepo) client() *ent.Client { return r.nodes.client }
func (r *BanRepo) now() time.Time      { return r.nodes.Now() }

// Ingest records the bans one node reported. A ban of the same client on the same site that is
// still running is extended and gains the node instead of becoming a second row, so a report
// that is sent twice changes nothing. A report that is not valid, or names a site that does not
// exist, is skipped. Bans that ended long ago are removed. It returns how many were accepted.
func (r *BanRepo) Ingest(ctx context.Context, nodeID uint64, events []*agentpb.BanEvent) (uint32, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.now().UTC()
	c := r.client()
	owners := map[uint64]uint64{} // site id -> owner, 0 when the site does not exist
	var accepted uint32
	for _, event := range events {
		in, ok := biz.NormalizeBanEvent(event, now)
		if !ok {
			continue
		}
		var owner uint64
		if in.SiteID != 0 {
			var known bool
			if owner, known = owners[in.SiteID]; !known {
				row, err := c.Site.Query().Where(site.IDEQ(in.SiteID), site.DeletedAtIsNil()).Only(ctx)
				if err != nil && !ent.IsNotFound(err) {
					return accepted, err
				}
				if row != nil {
					owner = row.UserID
				}
				owners[in.SiteID] = owner
			}
			if owner == 0 {
				continue
			}
		}
		if err := r.record(ctx, c, nodeID, owner, in); err != nil {
			return accepted, err
		}
		accepted++
	}
	cutoff := now.AddDate(0, 0, -biz.BanHistoryDays)
	if _, err := c.ActiveBan.Delete().Where(activeban.ExpiresAtLT(cutoff)).Exec(ctx); err != nil {
		return accepted, err
	}
	return accepted, nil
}

func (r *BanRepo) record(ctx context.Context, c *ent.Client, nodeID, owner uint64, in biz.BanInput) error {
	scope := activeban.ScopeSITE
	if in.SiteID == 0 {
		scope = activeban.ScopeGLOBAL
	}
	running, err := c.ActiveBan.Query().Where(activeban.SiteIDEQ(in.SiteID), activeban.NetworkEQ(in.Network),
		activeban.UnbannedAtIsNil(), activeban.ExpiresAtGT(in.BannedAt)).Order(ent.Desc(activeban.FieldID)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if running != nil {
		update := running.Update().SetNodeIds(biz.MergeNodeIDs(running.NodeIds, nodeID)).SetIP(in.IP)
		if expires := in.ExpiresAt(); expires.After(running.ExpiresAt) {
			update.SetExpiresAt(expires)
		}
		return update.Exec(ctx)
	}
	return c.ActiveBan.Create().SetScope(scope).SetSiteID(in.SiteID).SetUserID(owner).SetIP(in.IP).SetNetwork(in.Network).
		SetReason(activeban.Reason(in.Reason)).SetRuleRef(in.RuleRef).SetNodeIds([]uint64{nodeID}).
		SetBannedAt(in.BannedAt).SetExpiresAt(in.ExpiresAt()).Exec(ctx)
}

// bans narrows the stored bans to what the caller may see and asked for.
func (r *BanRepo) bans(c *ent.Client, owner uint64, siteID, userID uint64) *ent.ActiveBanQuery {
	q := c.ActiveBan.Query()
	if owner != 0 {
		userID = owner
	}
	if userID != 0 {
		q.Where(activeban.UserIDEQ(userID))
	}
	if siteID != 0 {
		q.Where(activeban.SiteIDEQ(siteID))
	}
	return q
}

// List shows the current or the past bans, newest first. owner 0 is the admin portal.
func (r *BanRepo) List(ctx context.Context, owner uint64, req *pb.ListBansRequest) (*pb.ListBansResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.now().UTC()
	c := r.client()
	q := r.bans(c, owner, req.GetSiteId(), req.GetUserId())
	if ip := req.GetIp(); ip != "" {
		network, err := biz.BanNetwork(ip)
		if err != nil {
			return nil, err
		}
		q.Where(activeban.NetworkEQ(network))
	}
	if req.GetView() == pb.BanView_BAN_VIEW_HISTORY {
		q.Where(activeban.Or(activeban.UnbannedAtNotNil(), activeban.ExpiresAtLTE(now)))
	} else {
		q.Where(activeban.UnbannedAtIsNil(), activeban.ExpiresAtGT(now))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, err
	}
	page, size := int(req.GetPage()), int(req.GetPageSize())
	if page < 1 {
		page = 1
	}
	if size < 1 || size > biz.MaxBanPage {
		size = 20
	}
	rows, err := q.Order(ent.Desc(activeban.FieldBannedAt), ent.Desc(activeban.FieldID)).Offset((page - 1) * size).Limit(size).All(ctx)
	if err != nil {
		return nil, err
	}
	domains, err := r.domains(ctx, c, rows)
	if err != nil {
		return nil, err
	}
	out := &pb.ListBansResponse{Total: uint64(total), Items: make([]*pb.Ban, 0, len(rows))}
	for _, row := range rows {
		item := &pb.Ban{Id: row.ID, SiteId: row.SiteID, SiteDomain: domains[row.SiteID], UserId: row.UserID, Ip: row.IP, Network: row.Network,
			Reason: string(row.Reason), RuleRef: row.RuleRef, NodeIds: row.NodeIds,
			BannedAt: timestamppb.New(row.BannedAt), ExpiresAt: timestamppb.New(row.ExpiresAt)}
		if row.UnbannedAt != nil {
			item.UnbannedAt = timestamppb.New(*row.UnbannedAt)
		}
		switch biz.BanState(row.UnbannedAt, row.ExpiresAt, now) {
		case "ACTIVE":
			item.State = pb.BanState_BAN_STATE_ACTIVE
		case "EXPIRED":
			item.State = pb.BanState_BAN_STATE_EXPIRED
		default:
			item.State = pb.BanState_BAN_STATE_LIFTED
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// domains maps the sites of the bans to one of their domains, for display.
func (r *BanRepo) domains(ctx context.Context, c *ent.Client, rows []*ent.ActiveBan) (map[uint64]string, error) {
	ids := []uint64{}
	for _, row := range rows {
		if row.SiteID != 0 && !slices.Contains(ids, row.SiteID) {
			ids = append(ids, row.SiteID)
		}
	}
	out := map[uint64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := c.SiteDomain.Query().Where(sitedomain.SiteIDIn(ids...)).Order(sitedomain.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		if _, ok := out[d.SiteID]; !ok {
			out[d.SiteID] = d.Domain
		}
	}
	return out, nil
}

// Unblock lifts bans early: the bans stop being current at once, and each node that carried them
// receives UNBLOCK_IP or UNBLOCK_SITE node tasks. owner 0 is the admin portal, which may act on
// any site; otherwise the site must be the caller's. / §8.10 cdn_unblock_task
func (r *BanRepo) Unblock(ctx context.Context, owner, operator uint64, req *pb.UnblockRequest) (*pb.UnblockTask, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	kind, taskType := unblockKind(req.GetKind())
	if kind == "" {
		return nil, biz.BanError("INVALID_KIND")
	}
	now := r.now().UTC()
	c := r.client()
	row, err := c.Site.Query().Where(site.IDEQ(req.GetSiteId()), site.DeletedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) || (err == nil && owner != 0 && row.UserID != owner) {
		return nil, biz.BanError("SITE_NOT_FOUND")
	}
	if err != nil {
		return nil, err
	}
	q := c.ActiveBan.Query().Where(activeban.SiteIDEQ(row.ID), activeban.UnbannedAtIsNil(), activeban.ExpiresAtGT(now))
	if kind == "IP" {
		network, err := biz.BanNetwork(req.GetIp())
		if err != nil {
			return nil, err
		}
		q.Where(activeban.NetworkEQ(network))
	}
	bans, err := q.Order(ent.Asc(activeban.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(bans) == 0 {
		return nil, biz.BanError("NOT_FOUND")
	}
	var ips []string
	var nodes []uint64
	for _, b := range bans {
		if !slices.Contains(ips, b.IP) {
			ips = append(ips, b.IP)
		}
		for _, n := range b.NodeIds {
			if !slices.Contains(nodes, n) {
				nodes = append(nodes, n)
			}
		}
	}
	slices.Sort(nodes)
	task, err := c.UnblockTask.Create().SetUserID(row.UserID).SetRequestedBy(operator).SetKind(unblocktask.Kind(kind)).
		SetSiteID(row.ID).SetIps(ips).SetNodeTaskIds([]uint64{}).Save(ctx)
	if err != nil {
		return nil, err
	}
	var queued []uint64
	for part, chunk := range biz.ChunkStrings(ips, biz.MaxUnblockIPs) {
		payload, err := json.Marshal(biz.UnblockPayload{SiteID: row.ID, IPs: chunk})
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			id, err := r.tasks.Queue(ctx, node, biz.UnblockNodeKey(task.ID, node, part), taskType, payload, biz.TaskOptions{Name: "unblock:" + kind})
			if err != nil {
				return nil, err
			}
			queued = append(queued, id)
		}
	}
	if err = task.Update().SetNodeTaskIds(queued).Exec(ctx); err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(bans))
	for _, b := range bans {
		ids = append(ids, b.ID)
	}
	if err = c.ActiveBan.Update().Where(activeban.IDIn(ids...)).SetUnbannedAt(now).Exec(ctx); err != nil {
		return nil, err
	}
	return &pb.UnblockTask{Id: task.ID, Kind: req.GetKind(), SiteId: row.ID, Ips: ips, NodeTotal: uint32(len(nodes)), CreatedAt: timestamppb.New(task.CreatedAt)}, nil
}

func unblockKind(k pb.UnblockKind) (kind, taskType string) {
	switch k {
	case pb.UnblockKind_UNBLOCK_KIND_IP:
		return "IP", "UNBLOCK_IP"
	case pb.UnblockKind_UNBLOCK_KIND_SITE:
		return "SITE", "UNBLOCK_SITE"
	}
	return "", ""
}

// maxStatRows bounds the rows read for the daily chart.
const maxStatRows = 100000

// Stats counts the bans of the last days: how many are current, how many started in the range,
// from how many addresses, by reason and by day. / 拉黑统计
func (r *BanRepo) Stats(ctx context.Context, owner uint64, req *pb.BanStatsRequest) (*pb.BanStats, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	now := r.now().UTC()
	days := biz.BanStatsRange(req.GetDays())
	from := now.Truncate(24*time.Hour).AddDate(0, 0, -(days - 1))
	c := r.client()
	scope := func() *ent.ActiveBanQuery { return r.bans(c, owner, req.GetSiteId(), req.GetUserId()) }
	out := &pb.BanStats{Reasons: []*pb.BanReasonCount{}}
	currentCount, err := scope().Where(activeban.UnbannedAtIsNil(), activeban.ExpiresAtGT(now)).Count(ctx)
	if err != nil {
		return nil, err
	}
	out.Current = uint64(currentCount)
	ranged := func() *ent.ActiveBanQuery { return scope().Where(activeban.BannedAtGTE(from)) }
	total, err := ranged().Count(ctx)
	if err != nil {
		return nil, err
	}
	out.Total = uint64(total)
	ips, err := ranged().Unique(true).Select(activeban.FieldIP).Strings(ctx)
	if err != nil {
		return nil, err
	}
	out.DistinctIps = uint64(len(ips))
	var byReason []struct {
		Reason string `json:"reason"`
		Count  int    `json:"count"`
	}
	if err = ranged().GroupBy(activeban.FieldReason).Aggregate(ent.Count()).Scan(ctx, &byReason); err != nil {
		return nil, err
	}
	for _, item := range byReason {
		out.Reasons = append(out.Reasons, &pb.BanReasonCount{Reason: item.Reason, Count: uint64(item.Count)})
	}
	slices.SortFunc(out.Reasons, func(a, b *pb.BanReasonCount) int { return -int(a.Count) + int(b.Count) })
	var rows []struct {
		BannedAt time.Time `json:"banned_at"`
	}
	if err = ranged().Order(ent.Desc(activeban.FieldBannedAt)).Limit(maxStatRows).Select(activeban.FieldBannedAt).Scan(ctx, &rows); err != nil {
		return nil, err
	}
	times := make([]time.Time, 0, len(rows))
	for _, row := range rows {
		times = append(times, row.BannedAt)
	}
	for _, d := range biz.BanDays(now, days, times) {
		out.Days = append(out.Days, &pb.BanDayCount{Date: d.Date, Count: d.Count})
	}
	return out, nil
}
