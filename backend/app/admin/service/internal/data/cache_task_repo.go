package data

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/cachequotausage"
	"cdn-go/app/admin/service/internal/data/ent/cachetask"
	"cdn-go/app/admin/service/internal/data/ent/cachetasknode"
	"cdn-go/app/admin/service/internal/data/ent/l2member"
	"cdn-go/app/admin/service/internal/data/ent/node"
	"cdn-go/app/admin/service/internal/data/ent/outbox"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitedomain"
	"cdn-go/pkg/listquery"
	"cdn-go/pkg/resourcelimit"

	appViewer "cdn-go/pkg/entgo/viewer"

	paging "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// CacheTaskRepo stores purge/preload submissions and fans them out as node
// tasks to every enabled node carrying the sites. / §9.11, R-CACHE-01～03
type CacheTaskRepo struct {
	sites *SiteRepo
	tasks NodeTaskQueue
}

// NodeTaskQueue is NodeTaskRepo.Queue: an idempotent per-node outbox task.
type NodeTaskQueue interface {
	Queue(ctx context.Context, nodeID uint64, key, kind string, payload []byte, opts biz.TaskOptions) (uint64, error)
}

func NewCacheTaskRepo(sites *SiteRepo, tasks NodeTaskQueue) *CacheTaskRepo {
	return &CacheTaskRepo{sites: sites, tasks: tasks}
}

func (r *CacheTaskRepo) client() *ent.Client { return r.sites.nodes().client }
func (r *CacheTaskRepo) now() time.Time      { return r.sites.nodes().Now() }

func cacheTypeName(t pb.CacheTaskType) string {
	switch t {
	case pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_URL:
		return biz.CachePurgeURL
	case pb.CacheTaskType_CACHE_TASK_TYPE_PURGE_DIR:
		return biz.CachePurgeDir
	case pb.CacheTaskType_CACHE_TASK_TYPE_PRELOAD_URL:
		return biz.CachePreloadURL
	}
	return ""
}

func cacheTypeEnum(name string) pb.CacheTaskType {
	return pb.CacheTaskType(pb.CacheTaskType_value["CACHE_TASK_TYPE_"+name])
}

// cacheDailyLimits reads the global resource configuration. / R-CACHE-02
func cacheDailyLimits(ctx context.Context, c *ent.Client) (map[string]int64, error) {
	layers, _, _, err := scopedLayers(ctx, c, "RESOURCE", "GLOBAL", 0)
	if err != nil {
		return nil, err
	}
	values, _, err := resourcelimit.Fields.Resolve(layers...)
	if err != nil {
		return nil, err
	}
	flat, err := resourcelimit.Fields.Flatten(values)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, kind := range []string{biz.CachePurgeURL, biz.CachePurgeDir, biz.CachePreloadURL} {
		var n int64
		if raw, ok := flat[biz.CacheQuotaField(kind)]; ok {
			if err = json.Unmarshal(raw, &n); err != nil {
				return nil, err
			}
		}
		out[kind] = n
	}
	return out, nil
}

func cacheDay(now time.Time) string { return now.UTC().Format("2006-01-02") }

// ownedSites maps each target to the caller's site serving its host.
func ownedSites(ctx context.Context, c *ent.Client, owner uint64, targets []biz.CacheTarget) (map[uint64][]string, error) {
	rows, err := c.Site.Query().Where(site.UserIDEQ(owner), site.DeletedAtIsNil()).Order(site.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	domains, err := c.SiteDomain.Query().Where(sitedomain.SiteIDIn(ids...)).Order(sitedomain.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uint64][]string{}
	for _, t := range targets {
		var match uint64
		for _, d := range domains {
			if d.Domain == t.Host {
				match = d.SiteID
				break
			}
			if match == 0 && biz.MatchSiteDomain(d.Domain, t.Host) {
				match = d.SiteID
			}
		}
		if match == 0 {
			return nil, biz.CacheTaskError("DOMAIN_NOT_OWNED", t.Line)
		}
		out[match] = append(out[match], t.URL)
	}
	return out, nil
}

// siteNodes lists the enabled nodes that carry the site: its package's line
// nodes and, when it caches through L2, the L2 members. / R-CACHE-03
func (r *CacheTaskRepo) siteNodes(ctx context.Context, c *ent.Client, row *ent.Site, now time.Time) ([]uint64, error) {
	return siteServingNodes(ctx, c, row, now)
}

// siteServingNodes is shared with ACME HTTP-01, which must reach the same nodes.
func siteServingNodes(ctx context.Context, c *ent.Client, row *ent.Site, now time.Time) ([]uint64, error) {
	pkg, err := readUserPackage(ctx, c, row.UserPackageID, uint32(row.UserID))
	if err != nil {
		return nil, err
	}
	placement, err := readPackageConfigPlacement(ctx, c, pkg, now)
	if err != nil {
		return nil, err
	}
	ids, err := placement.nodes(ctx, c)
	if err != nil {
		return nil, err
	}
	if row.L2ConfigID != 0 {
		var l2 []uint64
		if err = c.L2Member.Query().Where(l2member.L2ConfigIDEQ(row.L2ConfigID)).Select(l2member.FieldNodeID).Scan(ctx, &l2); err != nil {
			return nil, err
		}
		ids = unionDNSIDs(ids, l2)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return c.Node.Query().Where(node.IDIn(ids...), node.DeletedAtIsNil(), node.StatusEQ(node.StatusENABLED), node.TypeNotNil()).Order(node.ByID()).IDs(ctx)
}

// Create validates, reserves the daily quota and queues one node task per
// node. ownerScope 0 is the admin portal, which names the user in the request.
func (r *CacheTaskRepo) Create(ctx context.Context, ownerScope uint32, req *pb.CreateCacheTaskRequest) (*pb.CacheTask, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	owner := uint64(ownerScope)
	if owner == 0 {
		if req.GetUserId() == 0 || req.GetUserId() > uint64(^uint32(0)) {
			return nil, biz.CacheTaskError("INVALID_REQUEST")
		}
		owner = req.GetUserId()
	}
	kind := cacheTypeName(req.GetType())
	targets, err := biz.ParseCacheTargets(kind, []string{req.GetTargets()})
	if err != nil {
		return nil, err
	}
	c := r.client()
	bySite, err := ownedSites(ctx, c, owner, targets)
	if err != nil {
		return nil, err
	}
	now := r.now()
	perNode := map[uint64][]string{}
	for siteID, urls := range bySite {
		row, err := c.Site.Get(ctx, siteID)
		if err != nil {
			return nil, err
		}
		nodes, err := r.siteNodes(ctx, c, row, now)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			perNode[n] = append(perNode[n], urls...)
		}
	}
	if len(perNode) == 0 {
		return nil, biz.CacheTaskError("NO_NODES")
	}
	limits, err := cacheDailyLimits(ctx, c)
	if err != nil {
		return nil, err
	}
	urls := make([]string, 0, len(targets))
	for _, t := range targets {
		urls = append(urls, t.URL)
	}
	var task *ent.CacheTask
	err = r.sites.packages.dns.Nodes.transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		if e := reserveCacheQuota(ctx, tx, owner, kind, cacheDay(now), int64(len(urls)), limits[kind]); e != nil {
			return e
		}
		var e error
		task, e = tx.CacheTask.Create().SetUserID(owner).SetType(cachetask.Type(kind)).SetTargets(urls).SetNodeTotal(uint32(len(perNode))).Save(ctx)
		return e
	})
	if err != nil {
		return nil, err
	}
	nodeIDs := make([]uint64, 0, len(perNode))
	for id := range perNode {
		nodeIDs = append(nodeIDs, id)
	}
	slices.Sort(nodeIDs)
	for _, nodeID := range nodeIDs {
		list := perNode[nodeID]
		slices.Sort(list)
		payload, err := json.Marshal(biz.CacheTaskPayload{CacheTaskID: task.ID, URLs: slices.Compact(list)})
		if err != nil {
			return nil, err
		}
		key := fmt.Sprintf("cache-task:%d:%d", task.ID, nodeID)
		id, err := r.tasks.Queue(ctx, nodeID, key, kind, payload, biz.TaskOptions{Name: "cache-task:" + strconv.FormatUint(task.ID, 10)})
		if err != nil {
			return nil, err
		}
		if err = c.CacheTaskNode.Create().SetCacheTaskID(task.ID).SetNodeID(nodeID).SetNodeTaskID(id).Exec(ctx); err != nil {
			return nil, err
		}
	}
	return r.dto(ctx, c, task)
}

// reserveCacheQuota adds n to today's counter or fails with what is left.
func reserveCacheQuota(ctx context.Context, tx *ent.Tx, owner uint64, kind, day string, n, limit int64) error {
	row, err := tx.CacheQuotaUsage.Query().Where(cachequotausage.UserIDEQ(owner), cachequotausage.DateEQ(day), cachequotausage.TypeEQ(cachequotausage.Type(kind))).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		// Bulk insert tolerates the no-row result of a concurrent insert.
		err = tx.CacheQuotaUsage.CreateBulk(tx.CacheQuotaUsage.Create().SetUserID(owner).SetDate(day).SetType(cachequotausage.Type(kind)).SetCount(0)).
			OnConflictColumns(cachequotausage.FieldUserID, cachequotausage.FieldDate, cachequotausage.FieldType).DoNothing().Exec(ctx)
		if err != nil {
			return err
		}
		row, err = tx.CacheQuotaUsage.Query().Where(cachequotausage.UserIDEQ(owner), cachequotausage.DateEQ(day), cachequotausage.TypeEQ(cachequotausage.Type(kind))).ForUpdate().Only(ctx)
	}
	if err != nil {
		return err
	}
	if row.Count+n > limit {
		return biz.CacheTaskError("QUOTA_EXCEEDED", max(limit-row.Count, 0))
	}
	return tx.CacheQuotaUsage.UpdateOneID(row.ID).AddCount(n).Exec(ctx)
}

// Quota reports today's limits and usage for the caller. / R-CACHE-02
func (r *CacheTaskRepo) Quota(ctx context.Context, owner uint32) (*pb.CacheQuota, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.client()
	limits, err := cacheDailyLimits(ctx, c)
	if err != nil {
		return nil, err
	}
	rows, err := c.CacheQuotaUsage.Query().Where(cachequotausage.UserIDEQ(uint64(owner)), cachequotausage.DateEQ(cacheDay(r.now()))).All(ctx)
	if err != nil {
		return nil, err
	}
	used := map[string]int64{}
	for _, row := range rows {
		used[string(row.Type)] = row.Count
	}
	out := &pb.CacheQuota{}
	for _, kind := range []string{biz.CachePurgeURL, biz.CachePurgeDir, biz.CachePreloadURL} {
		out.Items = append(out.Items, &pb.CacheQuotaItem{Type: cacheTypeEnum(kind), Limit: limits[kind], Used: used[kind], Remaining: max(limits[kind]-used[kind], 0)})
	}
	return out, nil
}

func (r *CacheTaskRepo) dto(ctx context.Context, c *ent.Client, row *ent.CacheTask) (*pb.CacheTask, error) {
	links, err := c.CacheTaskNode.Query().Where(cachetasknode.CacheTaskIDEQ(row.ID)).All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(links))
	for _, l := range links {
		ids = append(ids, l.NodeTaskID)
	}
	var done, failed uint32
	if len(ids) > 0 {
		rows, err := c.Outbox.Query().Where(outbox.IDIn(ids...)).Select(outbox.FieldStatus).Strings(ctx)
		if err != nil {
			return nil, err
		}
		for _, s := range rows {
			switch outbox.Status(s) {
			case outbox.StatusSUCCEEDED:
				done++
			case outbox.StatusFAILED, outbox.StatusCANCELLED:
				failed++
			}
		}
	}
	status := pb.CacheTaskStatus_CACHE_TASK_STATUS_RUNNING
	if done+failed >= row.NodeTotal && int(row.NodeTotal) == len(links) {
		status = pb.CacheTaskStatus_CACHE_TASK_STATUS_SUCCEEDED
		if failed > 0 {
			status = pb.CacheTaskStatus_CACHE_TASK_STATUS_FAILED
		}
	}
	return &pb.CacheTask{Id: row.ID, UserId: row.UserID, Type: cacheTypeEnum(string(row.Type)), Targets: row.Targets, Status: status,
		NodeTotal: row.NodeTotal, NodeDone: done, NodeFailed: failed, CreatedAt: timestamppb.New(row.CreatedAt)}, nil
}

// List shows the newest records first. / 操作记录。
func (r *CacheTaskRepo) List(ctx context.Context, ownerScope uint32, req *paging.PagingRequest) (*pb.ListCacheTasksResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	fields := []string{"id", "user_id", "type", "created_at"}
	scope := listquery.Scope{Portal: "admin"}
	if ownerScope != 0 {
		scope = listquery.Scope{Portal: "user", UserID: uint64(ownerScope)}
	}
	checked, err := listquery.Prepare(req, listquery.Policy{FilterFields: fields, SortFields: fields,
		UnsignedFields: map[string]int{"id": 64, "user_id": 64}}, scope)
	if err != nil {
		return nil, err
	}
	c := r.client()
	q := c.CacheTask.Query()
	if ownerScope != 0 {
		q.Where(cachetask.UserIDEQ(uint64(ownerScope)))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, err
	}
	page, size := int(checked.GetPage()), int(checked.GetPageSize())
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	rows, err := q.Order(ent.Desc(cachetask.FieldID)).Offset((page - 1) * size).Limit(size).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &pb.ListCacheTasksResponse{Total: uint64(total), Items: []*pb.CacheTask{}}
	for _, row := range rows {
		d, err := r.dto(ctx, c, row)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}
