package data

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/stream"
	"cdn-go/app/admin/service/internal/data/ent/streamdefault"
	"cdn-go/app/admin/service/internal/data/ent/streamlisten"
	appViewer "cdn-go/pkg/entgo/viewer"
	"cdn-go/pkg/resourcelimit"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// StreamRepo owns 四层转发 rules. Every write joins the inventory fence and
// records a configuration change for the package's nodes in the same
// transaction. ownerScope 0 is the admin portal; otherwise it is the
// customer's own user ID. / §9.15, R-STREAM-01～03
type StreamRepo struct {
	packages     *UserPackageRepo
	entitlements *PackageEntitlementsRepo
}

func NewStreamRepo(packages *UserPackageRepo, entitlements *PackageEntitlementsRepo) *StreamRepo {
	return &StreamRepo{packages: packages, entitlements: entitlements}
}

var streamKnownTables = []string{"cdn_stream", "cdn_stream_listen", "cdn_stream_group", "cdn_stream_default"}

func (r *StreamRepo) nodes() *NodeRepo { return r.packages.dns.Nodes }

// streamResourcePolicy is the global 资源配置 that applies to streams: the
// public allowed/forbidden ports plus the Stream forbidden ports (R-STREAM-03)
// and the ACL rule cap. / §9.16.3
type streamResourcePolicy struct {
	allowed  func(int) bool
	aclRules int
}

func readStreamResourcePolicy(ctx context.Context, c *ent.Client) (streamResourcePolicy, error) {
	layers, _, _, err := scopedLayers(ctx, c, "RESOURCE", "GLOBAL", 0)
	if err != nil {
		return streamResourcePolicy{}, err
	}
	values, _, err := resourcelimit.Fields.Resolve(layers...)
	if err != nil {
		return streamResourcePolicy{}, err
	}
	flat, err := resourcelimit.Fields.Flatten(values)
	if err != nil {
		return streamResourcePolicy{}, err
	}
	out := streamResourcePolicy{aclRules: biz.DefaultStreamACLRules}
	if raw, ok := flat["stream.acl_group_rules"]; ok {
		if err = json.Unmarshal(raw, &out.aclRules); err != nil {
			return streamResourcePolicy{}, err
		}
	}
	out.allowed = func(port int) bool {
		ok, e := resourcelimit.PortAllowed(port, true, values)
		return e == nil && ok
	}
	return out, nil
}

func streamRow(ctx context.Context, c *ent.Client, id uint64, ownerScope uint32, lock bool) (*ent.Stream, error) {
	if !biz.ValidNodeID(id) {
		return nil, biz.StreamError("NOT_FOUND")
	}
	q := c.Stream.Query().Where(stream.IDEQ(id), stream.DeletedAtIsNil())
	if ownerScope != 0 {
		q.Where(stream.UserIDEQ(uint64(ownerScope)))
	}
	if lock {
		q.ForUpdate()
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.StreamError("NOT_FOUND")
	}
	return row, err
}

func streamListens(ctx context.Context, c *ent.Client, id uint64) ([]biz.StreamListen, error) {
	rows, err := c.StreamListen.Query().Where(streamlisten.StreamIDEQ(id), streamlisten.DeletedAtIsNil()).
		Order(streamlisten.ByPort(), streamlisten.ByProtocol()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]biz.StreamListen, 0, len(rows))
	for _, row := range rows {
		out = append(out, biz.StreamListen{Port: row.Port, Protocol: string(row.Protocol)})
	}
	return out, nil
}

var streamReasonEnum = map[string]pb.StreamDisableReason{
	"ADMIN_LOCK": pb.StreamDisableReason_STREAM_DISABLE_REASON_ADMIN_LOCK, "USER": pb.StreamDisableReason_STREAM_DISABLE_REASON_USER,
	"PACKAGE_EXPIRED": pb.StreamDisableReason_STREAM_DISABLE_REASON_PACKAGE_EXPIRED, "TRAFFIC_EXHAUSTED": pb.StreamDisableReason_STREAM_DISABLE_REASON_TRAFFIC_EXHAUSTED,
	"ARREARS": pb.StreamDisableReason_STREAM_DISABLE_REASON_ARREARS,
}

var streamProtocolEnum = map[string]pb.StreamProtocol{"TCP": pb.StreamProtocol_STREAM_PROTOCOL_TCP, "UDP": pb.StreamProtocol_STREAM_PROTOCOL_UDP}

func streamProtocolName(p pb.StreamProtocol) string {
	if p == pb.StreamProtocol_STREAM_PROTOCOL_UDP {
		return "UDP"
	}
	return "TCP"
}

func streamBalanceName(b pb.StreamBalance) (string, error) {
	switch b {
	case pb.StreamBalance_STREAM_BALANCE_ROUND_ROBIN:
		return "ROUND_ROBIN", nil
	case pb.StreamBalance_STREAM_BALANCE_HASH_CLIENT_IP:
		return "HASH_CLIENT_IP", nil
	}
	return "", biz.StreamError("INVALID_BALANCE")
}

func streamBalanceEnum(s string) pb.StreamBalance {
	if s == "HASH_CLIENT_IP" {
		return pb.StreamBalance_STREAM_BALANCE_HASH_CLIENT_IP
	}
	return pb.StreamBalance_STREAM_BALANCE_ROUND_ROBIN
}

func streamOriginsIn(in []*pb.StreamOrigin) ([]biz.StreamOrigin, error) {
	out := make([]biz.StreamOrigin, 0, len(in))
	for _, o := range in {
		if o == nil || o.GetPort() > 65535 || o.GetWeight() > 100 {
			return nil, biz.StreamError("INVALID_ORIGIN")
		}
		out = append(out, biz.StreamOrigin{IP: o.GetIp(), Port: int(o.GetPort()), Weight: int(o.GetWeight())})
	}
	return biz.NormalizeStreamOrigins(out)
}

func streamACLIn(in []*pb.StreamACLRule, limit int) ([]biz.StreamACLRule, error) {
	out := make([]biz.StreamACLRule, 0, len(in))
	for _, r := range in {
		if r == nil {
			return nil, biz.StreamError("INVALID_ACL")
		}
		action := ""
		switch r.GetAction() {
		case pb.StreamACLAction_STREAM_ACL_ACTION_ALLOW:
			action = "ALLOW"
		case pb.StreamACLAction_STREAM_ACL_ACTION_DENY:
			action = "DENY"
		}
		out = append(out, biz.StreamACLRule{CIDR: r.GetCidr(), Action: action})
	}
	return biz.NormalizeStreamACL(out, limit)
}

func (r *StreamRepo) dto(ctx context.Context, c *ent.Client, row *ent.Stream) (*pb.Stream, error) {
	listens, err := streamListens(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	pkg, err := c.UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return nil, err
	}
	status := pb.StreamStatus_STREAM_STATUS_ENABLED
	if row.Status == stream.StatusDISABLED {
		status = pb.StreamStatus_STREAM_STATUS_DISABLED
	}
	reasons := []pb.StreamDisableReason{}
	for _, reason := range biz.PackageResourceReasons(row.DisableReasons, packageEffectiveReasons(pkg, r.nodes().Now())) {
		if v, ok := streamReasonEnum[reason]; ok && !slices.Contains(reasons, v) {
			reasons = append(reasons, v)
		}
	}
	out := &pb.Stream{Id: row.ID, UserId: &row.UserID, UserPackageId: &row.UserPackageID, GroupId: row.GroupID,
		Status: status, DisableReasons: reasons, Listens: []*pb.StreamListen{}, Origins: []*pb.StreamOrigin{}, AclIpRules: []*pb.StreamACLRule{},
		Balance: new(streamBalanceEnum(string(row.Balance))), ProxyProtocol: &row.ProxyProtocol, ConnLimitPerIp: &row.ConnLimitPerIP,
		Remark: &row.Remark, Revision: row.Revision, Cname: pkg.CnameFqdn,
		CreatedAt: timestamppb.New(row.CreatedAt), UpdatedAt: timestamppb.New(row.UpdatedAt)}
	text := biz.FormatStreamListens(listens)
	out.Listen = &text
	for _, l := range listens {
		out.Listens = append(out.Listens, &pb.StreamListen{Port: uint32(l.Port), Protocol: streamProtocolEnum[l.Protocol]})
	}
	for _, o := range row.Origins {
		out.Origins = append(out.Origins, &pb.StreamOrigin{Ip: o.IP, Port: uint32(o.Port), Weight: uint32(o.Weight)})
	}
	for _, a := range row.ACLIPRules {
		action := pb.StreamACLAction_STREAM_ACL_ACTION_ALLOW
		if a.Action == "DENY" {
			action = pb.StreamACLAction_STREAM_ACL_ACTION_DENY
		}
		out.AclIpRules = append(out.AclIpRules, &pb.StreamACLRule{Cidr: a.CIDR, Action: action})
	}
	return out, nil
}

// recordStreamConfig publishes to every node the package is placed on.
func (r *StreamRepo) recordStreamConfig(ctx context.Context, tx *ent.Tx, packageID, streamID uint64, reason string, now time.Time) error {
	pkg, err := tx.Client().UserPackage.Get(ctx, packageID)
	if err != nil {
		return err
	}
	placement, err := readPackageConfigPlacement(ctx, tx.Client(), pkg, now)
	if err != nil {
		return err
	}
	nodes, err := placement.nodes(ctx, tx.Client())
	if err != nil {
		return err
	}
	return RecordConfigChangeTx(ctx, tx, "stream", streamID, reason, nodes, now)
}

// sitePortsInUse returns every port a live website listens on. Sites share
// listeners across hosts, so any of them blocks a TCP stream. / R-STREAM-01
func sitePortsInUse(ctx context.Context, c *ent.Client) (map[int]bool, error) {
	rows, err := c.Site.Query().Where(site.DeletedAtIsNil()).Select(site.FieldHTTPPorts, site.FieldHTTPSPorts).All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int]bool{}
	for _, row := range rows {
		for _, p := range slices.Concat(row.HTTPPorts, row.HTTPSPorts) {
			out[p] = true
		}
	}
	return out, nil
}

// streamTCPPortTaken reports whether a live stream listens on one of the ports
// over TCP; site writes call it for the other direction of R-STREAM-01.
func streamTCPPortTaken(ctx context.Context, c *ent.Client, ports []int) (bool, error) {
	if len(ports) == 0 {
		return false, nil
	}
	return c.StreamListen.Query().Where(streamlisten.ProtocolEQ(streamlisten.ProtocolTCP),
		streamlisten.PortIn(ports...), streamlisten.DeletedAtIsNil()).Exist(ctx)
}

// checkStreamListens enforces R-STREAM-03 (allowed/forbidden ports) and
// R-STREAM-01 ((protocol, port) unique among live streams, TCP not on a site port).
func checkStreamListens(ctx context.Context, c *ent.Client, policy streamResourcePolicy, listens []biz.StreamListen, exceptStream uint64) error {
	for _, l := range listens {
		if !policy.allowed(l.Port) {
			return biz.StreamError("PORT_NOT_ALLOWED")
		}
	}
	sitePorts, err := sitePortsInUse(ctx, c)
	if err != nil {
		return err
	}
	for _, l := range listens {
		if l.Protocol == "TCP" && sitePorts[l.Port] {
			return biz.StreamError("PORT_USED_BY_SITE")
		}
		q := c.StreamListen.Query().Where(streamlisten.ProtocolEQ(streamlisten.Protocol(l.Protocol)),
			streamlisten.PortEQ(l.Port), streamlisten.DeletedAtIsNil())
		if exceptStream != 0 {
			q.Where(streamlisten.StreamIDNEQ(exceptStream))
		}
		taken, err := q.Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return biz.StreamError("PORT_TAKEN")
		}
	}
	return nil
}

// streamPortUsage counts the package's live listening ports, except one rule.
func streamPortUsage(ctx context.Context, c *ent.Client, owner, packageID, exceptStream uint64) (uint64, error) {
	q := c.Stream.Query().Where(stream.UserPackageIDEQ(packageID), stream.DeletedAtIsNil())
	if exceptStream != 0 {
		q.Where(stream.IDNEQ(exceptStream))
	}
	rows, err := q.Select(stream.FieldID, stream.FieldUserID).All(ctx)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	ids := make([]uint64, 0, len(rows))
	for _, row := range rows {
		if row.UserID != owner {
			return 0, biz.StreamError("INCONSISTENT_OWNER")
		}
		ids = append(ids, row.ID)
	}
	n, err := c.StreamListen.Query().Where(streamlisten.StreamIDIn(ids...), streamlisten.DeletedAtIsNil()).Count(ctx)
	return uint64(n), err
}

// checkQuota counts the package's other rules plus this one against
// stream_port_limit with upgrade grants; 0 means unlimited. / R-STREAM-02, U-085
func (r *StreamRepo) checkQuota(ctx context.Context, tx *ent.Tx, pkg *ent.UserPackage, exceptStream uint64, ports int) error {
	snapshot, err := soldPackageBaseSnapshot(pkg)
	if err != nil {
		return err
	}
	if r.entitlements != nil {
		quota, err := r.entitlements.UpgradeQuotaTx(ctx, tx, uint32(pkg.UserID), pkg.ID)
		if err != nil {
			return err
		}
		if snapshot, err = quota.ApplyTo(snapshot); err != nil {
			return err
		}
	}
	used, err := streamPortUsage(ctx, tx.Client(), pkg.UserID, pkg.ID, exceptStream)
	if err != nil {
		return err
	}
	if biz.StreamPortsOver(used+uint64(ports), snapshot.GetStreamPortLimit()) {
		return biz.StreamError("QUOTA_EXCEEDED")
	}
	return nil
}

func (r *StreamRepo) insertListens(ctx context.Context, tx *ent.Tx, streamID uint64, listens []biz.StreamListen, now time.Time) error {
	for _, l := range listens {
		err := tx.StreamListen.Create().SetStreamID(streamID).SetProtocol(streamlisten.Protocol(l.Protocol)).
			SetPort(l.Port).SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx)
		if ent.IsConstraintError(err) {
			return biz.StreamError("PORT_TAKEN")
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func checkStreamGroup(ctx context.Context, c *ent.Client, id, owner uint64) error {
	if id == 0 {
		return nil
	}
	ok, err := c.StreamGroup.Query().Where(streamGroupOwned(id, owner)...).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return biz.StreamError("GROUP_NOT_FOUND")
	}
	return nil
}

// readStreamDefaults returns the owner's 默认设置, or the built-in defaults.
func readStreamDefaults(ctx context.Context, c *ent.Client, owner uint64) (biz.StreamDefaults, error) {
	row, err := c.StreamDefault.Query().Where(streamdefault.UserIDEQ(owner)).Only(ctx)
	if ent.IsNotFound(err) {
		return biz.DefaultStreamDefaults(), nil
	}
	if err != nil {
		return biz.StreamDefaults{}, err
	}
	return biz.StreamDefaults{Protocol: string(row.Protocol), Balance: string(row.Balance), ProxyProtocol: row.ProxyProtocol}, nil
}

func streamOwner(ownerScope uint32, requested uint64) (uint64, error) {
	if ownerScope != 0 {
		return uint64(ownerScope), nil
	}
	if requested == 0 || requested > uint64(^uint32(0)) {
		return 0, biz.StreamError("INVALID_REQUEST")
	}
	return requested, nil
}

// Create adds one rule. Fields left out take the owner's 默认设置. / §9.15
func (r *StreamRepo) Create(ctx context.Context, ownerScope uint32, d *pb.Stream) (*pb.Stream, error) {
	if d == nil || d.Id != 0 || d.Revision != 0 || len(d.GetRemark()) > 255 {
		return nil, biz.StreamError("INVALID_REQUEST")
	}
	owner, err := streamOwner(ownerScope, d.GetUserId())
	if err != nil {
		return nil, err
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	policy, err := readStreamResourcePolicy(ctx, r.nodes().client)
	if err != nil {
		return nil, err
	}
	origins, err := streamOriginsIn(d.Origins)
	if err != nil {
		return nil, err
	}
	acl, err := streamACLIn(d.AclIpRules, policy.aclRules)
	if err != nil {
		return nil, err
	}
	var result *pb.Stream
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		defaults, err := readStreamDefaults(ctx, tx.Client(), owner)
		if err != nil {
			return err
		}
		listens, err := biz.ParseStreamListens(d.GetListen(), defaults.Protocol)
		if err != nil {
			return err
		}
		balance := defaults.Balance
		if d.Balance != nil {
			if balance, err = streamBalanceName(d.GetBalance()); err != nil {
				return err
			}
		}
		proxyProtocol := defaults.ProxyProtocol
		if d.ProxyProtocol != nil {
			proxyProtocol = d.GetProxyProtocol()
		}
		pkg, err := readUserPackage(ctx, tx.Client(), d.GetUserPackageId(), uint32(owner))
		if err != nil {
			return err
		}
		if err = writableUserPackage(pkg, pkg.Revision); err != nil || pkg.UserID != owner {
			return biz.UserPackageError("NOT_FOUND")
		}
		if err = checkStreamGroup(ctx, tx.Client(), d.GetGroupId(), owner); err != nil {
			return err
		}
		if err = checkStreamListens(ctx, tx.Client(), policy, listens, 0); err != nil {
			return err
		}
		if err = r.checkQuota(ctx, tx, pkg, 0, len(listens)); err != nil {
			return err
		}
		now := r.nodes().Now()
		row, err := tx.Stream.Create().SetUserID(owner).SetUserPackageID(pkg.ID).SetNillableGroupID(siteGroupID(d.GetGroupId())).
			SetOrigins(origins).SetBalance(stream.Balance(balance)).SetProxyProtocol(proxyProtocol).
			SetConnLimitPerIP(d.GetConnLimitPerIp()).SetACLIPRules(acl).SetRemark(d.GetRemark()).
			SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if err = r.insertListens(ctx, tx, row.ID, listens, now); err != nil {
			return err
		}
		if err = r.recordStreamConfig(ctx, tx, pkg.ID, row.ID, "STREAM_CREATED", now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// Update replaces the fields named by the mask. The package cannot be changed here.
func (r *StreamRepo) Update(ctx context.Context, ownerScope uint32, req *pb.UpdateStreamRequest) (*pb.Stream, error) {
	if req == nil || req.Data == nil || req.GetUpdateMask() == nil || len(req.GetUpdateMask().GetPaths()) == 0 {
		return nil, biz.StreamError("INVALID_REQUEST")
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	var result *pb.Stream
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := streamRow(ctx, tx.Client(), req.Id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != req.Revision {
			return biz.StreamError("CONFLICT_REVISION")
		}
		policy, err := readStreamResourcePolicy(ctx, tx.Client())
		if err != nil {
			return err
		}
		var listens []biz.StreamListen
		update := tx.Stream.UpdateOneID(row.ID)
		for _, path := range req.GetUpdateMask().GetPaths() {
			switch path {
			case "listen":
				defaults, err := readStreamDefaults(ctx, tx.Client(), row.UserID)
				if err != nil {
					return err
				}
				if listens, err = biz.ParseStreamListens(req.Data.GetListen(), defaults.Protocol); err != nil {
					return err
				}
			case "origins":
				origins, err := streamOriginsIn(req.Data.Origins)
				if err != nil {
					return err
				}
				update.SetOrigins(origins)
			case "balance":
				balance, err := streamBalanceName(req.Data.GetBalance())
				if err != nil {
					return err
				}
				update.SetBalance(stream.Balance(balance))
			case "proxy_protocol", "proxyProtocol":
				update.SetProxyProtocol(req.Data.GetProxyProtocol())
			case "conn_limit_per_ip", "connLimitPerIp":
				update.SetConnLimitPerIP(req.Data.GetConnLimitPerIp())
			case "acl_ip_rules", "aclIpRules":
				acl, err := streamACLIn(req.Data.AclIpRules, policy.aclRules)
				if err != nil {
					return err
				}
				update.SetACLIPRules(acl)
			case "group_id", "groupId":
				if err = checkStreamGroup(ctx, tx.Client(), req.Data.GetGroupId(), row.UserID); err != nil {
					return err
				}
				if req.Data.GetGroupId() == 0 {
					update.ClearGroupID()
				} else {
					update.SetGroupID(req.Data.GetGroupId())
				}
			case "remark":
				if len(req.Data.GetRemark()) > 255 {
					return biz.StreamError("INVALID_REQUEST")
				}
				update.SetRemark(req.Data.GetRemark())
			default:
				return biz.StreamError("UNSUPPORTED_FIELD")
			}
		}
		now := r.nodes().Now()
		if listens != nil {
			current, err := streamListens(ctx, tx.Client(), row.ID)
			if err != nil {
				return err
			}
			if !slices.Equal(current, listens) {
				if err = checkStreamListens(ctx, tx.Client(), policy, listens, row.ID); err != nil {
					return err
				}
				pkg, err := tx.Client().UserPackage.Get(ctx, row.UserPackageID)
				if err != nil {
					return err
				}
				// Only a port change counts against the package; other edits stay
				// possible after a downgrade. / R-STREAM-02, R-PKG-12
				if len(listens) > len(current) {
					if err = r.checkQuota(ctx, tx, pkg, row.ID, len(listens)); err != nil {
						return err
					}
				}
				if _, err = tx.StreamListen.Update().Where(streamlisten.StreamIDEQ(row.ID), streamlisten.DeletedAtIsNil()).SetDeletedAt(now).Save(ctx); err != nil {
					return err
				}
				if err = r.insertListens(ctx, tx, row.ID, listens, now); err != nil {
					return err
				}
			}
		}
		if row, err = update.SetRevision(row.Revision + 1).SetUpdatedAt(now).Save(ctx); err != nil {
			return err
		}
		if err = r.recordStreamConfig(ctx, tx, row.UserPackageID, row.ID, "STREAM_UPDATED", now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// BatchUpdate applies one masked change to every listed rule, each through
// Update in its own transaction. / §9.15 批量修改
func (r *StreamRepo) BatchUpdate(ctx context.Context, ownerScope uint32, req *pb.BatchUpdateStreamsRequest) (*pb.BatchUpdateStreamsResponse, error) {
	if req == nil || len(req.GetItems()) == 0 || len(req.GetItems()) > biz.MaxStreamBatchLines {
		return nil, biz.StreamError("INVALID_REQUEST")
	}
	for _, path := range req.GetUpdateMask().GetPaths() {
		if path == "listen" {
			return nil, biz.StreamError("UNSUPPORTED_FIELD") // ports are unique per rule
		}
	}
	out := &pb.BatchUpdateStreamsResponse{Results: []*pb.BatchUpdateStreamResult{}}
	for _, item := range req.GetItems() {
		res := &pb.BatchUpdateStreamResult{Id: item.GetId()}
		out.Results = append(out.Results, res)
		_, err := r.Update(ctx, ownerScope, &pb.UpdateStreamRequest{Id: item.GetId(), Revision: item.GetRevision(), Data: req.GetData(), UpdateMask: req.GetUpdateMask()})
		if err != nil {
			res.Reason, res.Message = errorReason(err)
			out.Failed++
			continue
		}
		out.Updated++
	}
	return out, nil
}

// SetEnabled toggles the actor's own reason: USER for a customer, ADMIN_LOCK
// for an administrator. A customer cannot lift an admin lock.
func (r *StreamRepo) SetEnabled(ctx context.Context, ownerScope uint32, id, revision uint64, enable bool) (*pb.Stream, error) {
	reason := "USER"
	if ownerScope == 0 {
		reason = "ADMIN_LOCK"
	}
	ctx = appViewer.NewSystemViewerContext(ctx)
	var result *pb.Stream
	err := r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := streamRow(ctx, tx.Client(), id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != revision {
			return biz.StreamError("CONFLICT_REVISION")
		}
		reasons := slices.DeleteFunc(slices.Clone(row.DisableReasons), func(s string) bool { return s == reason })
		if !enable {
			reasons = append(reasons, reason)
		}
		status := stream.StatusENABLED
		if len(reasons) > 0 {
			status = stream.StatusDISABLED
		}
		now := r.nodes().Now()
		row, err = tx.Stream.UpdateOneID(row.ID).SetDisableReasons(reasons).SetStatus(status).
			SetRevision(row.Revision + 1).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		if err = r.recordStreamConfig(ctx, tx, row.UserPackageID, row.ID, "STREAM_STATUS", now); err != nil {
			return err
		}
		result, err = r.dto(ctx, tx.Client(), row)
		return err
	})
	return result, err
}

// Delete writes the config outbox and soft-deletes in one transaction; nodes
// drop the listener on their next apply.
func (r *StreamRepo) Delete(ctx context.Context, ownerScope uint32, id, revision uint64) error {
	ctx = appViewer.NewSystemViewerContext(ctx)
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		row, err := streamRow(ctx, tx.Client(), id, ownerScope, true)
		if err != nil {
			return err
		}
		if row.Revision != revision {
			return biz.StreamError("CONFLICT_REVISION")
		}
		return r.deleteTx(ctx, tx, row)
	})
}

func (r *StreamRepo) deleteTx(ctx context.Context, tx *ent.Tx, row *ent.Stream) error {
	now := r.nodes().Now()
	if err := r.recordStreamConfig(ctx, tx, row.UserPackageID, row.ID, "STREAM_DELETED", now); err != nil {
		return err
	}
	if _, err := tx.StreamListen.Update().Where(streamlisten.StreamIDEQ(row.ID), streamlisten.DeletedAtIsNil()).SetDeletedAt(now).Save(ctx); err != nil {
		return err
	}
	return tx.Stream.UpdateOneID(row.ID).SetStatus(stream.StatusDISABLED).SetDeletedAt(now).
		SetRevision(row.Revision + 1).SetUpdatedAt(now).Exec(ctx)
}

func (r *StreamRepo) Get(ctx context.Context, ownerScope uint32, id uint64) (*pb.Stream, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	row, err := streamRow(ctx, c, id, ownerScope, false)
	if err != nil {
		return nil, err
	}
	return r.dto(ctx, c, row)
}

// List pages the caller's rules, newest first; port searches 监听端口.
func (r *StreamRepo) List(ctx context.Context, ownerScope uint32, req *pb.ListStreamsRequest) (*pb.ListStreamsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	if req == nil {
		req = &pb.ListStreamsRequest{}
	}
	page, size := int(req.GetPage()), int(req.GetPageSize())
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	c := r.nodes().client
	q := c.Stream.Query().Where(stream.DeletedAtIsNil())
	switch {
	case ownerScope != 0:
		q.Where(stream.UserIDEQ(uint64(ownerScope)))
	case req.GetUserId() != 0:
		q.Where(stream.UserIDEQ(req.GetUserId()))
	}
	if req.GetUserPackageId() != 0 {
		q.Where(stream.UserPackageIDEQ(req.GetUserPackageId()))
	}
	if req.GetGroupId() != 0 {
		q.Where(stream.GroupIDEQ(req.GetGroupId()))
	}
	if req.Port != nil {
		q.Where(stream.HasListensWith(streamlisten.PortEQ(int(req.GetPort())), streamlisten.DeletedAtIsNil()))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.Order(ent.Desc(stream.FieldID)).Offset((page - 1) * size).Limit(size).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &pb.ListStreamsResponse{Total: uint64(total), Items: []*pb.Stream{}}
	for _, row := range rows {
		d, err := r.dto(ctx, c, row)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, d)
	}
	return out, nil
}

// BatchCreate adds one rule per line through Create. Without
// continue_on_error a format error stops the batch before any write, and the
// first failed create stops the rest. / §9.15 批量添加
func (r *StreamRepo) BatchCreate(ctx context.Context, ownerScope uint32, req *pb.BatchCreateStreamsRequest) (*pb.BatchCreateStreamsResponse, error) {
	lines, err := biz.ParseStreamBatch(req.GetLines())
	if err != nil {
		return nil, err
	}
	out := &pb.BatchCreateStreamsResponse{Results: []*pb.BatchCreateStreamResult{}}
	fail := func(res *pb.BatchCreateStreamResult, err error) {
		res.Reason, res.Message = errorReason(err)
		out.Failed++
	}
	stop := false
	if !req.GetContinueOnError() {
		for _, l := range lines {
			stop = stop || l.Err != nil
		}
	}
	for _, l := range lines {
		res := &pb.BatchCreateStreamResult{Line: l.Line, Listen: l.Listen}
		out.Results = append(out.Results, res)
		switch {
		case l.Err != nil:
			fail(res, l.Err)
			continue
		case stop:
			fail(res, biz.StreamError("BATCH_SKIPPED"))
			continue
		}
		d := &pb.Stream{UserPackageId: &req.UserPackageId, Listen: &l.Listen, GroupId: req.GroupId}
		for _, ip := range l.IPs {
			d.Origins = append(d.Origins, &pb.StreamOrigin{Ip: ip, Port: uint32(l.Port)})
		}
		if ownerScope == 0 {
			d.UserId = req.UserId
		}
		created, err := r.Create(ctx, ownerScope, d)
		if err != nil {
			fail(res, err)
			stop = !req.GetContinueOnError()
			continue
		}
		res.StreamId = &created.Id
		res.Listen = created.GetListen()
		out.Created++
	}
	return out, nil
}

// --- Package change / deletion adapters. / U-037, U-085, R-PKG-13

func (r *StreamRepo) ReferenceTables() []string { return slices.Clone(streamKnownTables) }

func (r *StreamRepo) Usage(ctx context.Context, client *ent.Client, owner, packageID uint64) (biz.PackageChangeResourceUsage, error) {
	n, err := streamPortUsage(ctx, client, owner, packageID, 0)
	return biz.PackageChangeResourceUsage{StreamPorts: n}, err
}

func (r *StreamRepo) References(ctx context.Context, client *ent.Client, packageID uint64) ([]biz.PackageDeleteReference, error) {
	rows, err := client.Stream.Query().Where(stream.UserPackageIDEQ(packageID), stream.DeletedAtIsNil()).Order(stream.ByID()).All(ctx)
	if err != nil {
		return nil, err
	}
	out := []biz.PackageDeleteReference{}
	for _, row := range rows {
		listens, err := streamListens(ctx, client, row.ID)
		if err != nil {
			return nil, err
		}
		name := biz.FormatStreamListens(listens)
		if name == "" {
			name = strconv.FormatUint(row.ID, 10)
		}
		out = append(out, biz.PackageDeleteReference{Kind: biz.PackageDeleteStream, ID: row.ID, UserID: row.UserID,
			PackageID: row.UserPackageID, Revision: row.Revision, Name: name})
	}
	return out, nil
}

func (r *StreamRepo) DeleteTx(ctx context.Context, tx *ent.Tx, ref biz.PackageDeleteReference, _ uint32) error {
	if ref.Kind != biz.PackageDeleteStream {
		return biz.StreamError("INVALID_REQUEST")
	}
	row, err := streamRow(ctx, tx.Client(), ref.ID, 0, true)
	if err != nil {
		return err
	}
	if row.Revision != ref.Revision || row.UserPackageID != ref.PackageID || row.UserID != ref.UserID {
		return biz.StreamError("CONFLICT_REVISION")
	}
	return r.deleteTx(ctx, tx, row)
}
