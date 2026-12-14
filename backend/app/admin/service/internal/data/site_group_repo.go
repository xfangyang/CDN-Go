package data

import (
	"context"
	"net"
	"strconv"
	"strings"
	"unicode/utf8"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
	"cdn-go/app/admin/service/internal/data/ent/site"
	"cdn-go/app/admin/service/internal/data/ent/sitegroup"
	appViewer "cdn-go/pkg/entgo/viewer"

	kerrors "github.com/go-kratos/kratos/v2/errors"
)

// 分组管理: groups are a user's own labels; they never reach the node bundle. / §9.9, M6-05

func siteGroupID(id uint64) *uint64 {
	if id == 0 {
		return nil
	}
	return &id
}

// checkSiteGroup requires a group to belong to the site owner; 0 means none.
func checkSiteGroup(ctx context.Context, c *ent.Client, id, owner uint64) error {
	if id == 0 {
		return nil
	}
	ok, err := c.SiteGroup.Query().Where(sitegroup.IDEQ(id), sitegroup.UserIDEQ(owner)).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return biz.SiteError("GROUP_NOT_FOUND")
	}
	return nil
}

func siteGroupName(name string) (string, error) {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > 64 || strings.ContainsAny(n, "\r\n\t") {
		return "", biz.SiteError("INVALID_GROUP")
	}
	return n, nil
}

func (r *SiteRepo) groupDTO(ctx context.Context, c *ent.Client, g *ent.SiteGroup) (*pb.SiteGroup, error) {
	n, err := c.Site.Query().Where(site.GroupIDEQ(g.ID), site.DeletedAtIsNil()).Count(ctx)
	if err != nil {
		return nil, err
	}
	owner := g.UserID
	return &pb.SiteGroup{Id: g.ID, UserId: &owner, Name: g.Name, SiteCount: uint64(n)}, nil
}

func groupRow(ctx context.Context, c *ent.Client, id uint64, ownerScope uint32) (*ent.SiteGroup, error) {
	q := c.SiteGroup.Query().Where(sitegroup.IDEQ(id))
	if ownerScope != 0 {
		q.Where(sitegroup.UserIDEQ(uint64(ownerScope)))
	}
	g, err := q.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, biz.SiteError("GROUP_NOT_FOUND")
	}
	return g, err
}

// ListGroups lists the caller's groups (admin: one user's, or every user's for 0).
func (r *SiteRepo) ListGroups(ctx context.Context, ownerScope uint32, userID uint64) (*pb.ListSiteGroupsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	q := c.SiteGroup.Query().Order(ent.Asc(sitegroup.FieldName), ent.Asc(sitegroup.FieldID))
	switch {
	case ownerScope != 0:
		q.Where(sitegroup.UserIDEQ(uint64(ownerScope)))
	case userID != 0:
		q.Where(sitegroup.UserIDEQ(userID))
	}
	rows, err := q.Limit(1000).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &pb.ListSiteGroupsResponse{Items: []*pb.SiteGroup{}}
	for _, g := range rows {
		item, err := r.groupDTO(ctx, c, g)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (r *SiteRepo) CreateGroup(ctx context.Context, ownerScope uint32, d *pb.SiteGroup) (*pb.SiteGroup, error) {
	if d == nil {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	owner := uint64(ownerScope)
	if owner == 0 {
		owner = d.GetUserId()
	}
	if owner == 0 || owner > uint64(^uint32(0)) {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	name, err := siteGroupName(d.GetName())
	if err != nil {
		return nil, err
	}
	var out *pb.SiteGroup
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		taken, err := tx.SiteGroup.Query().Where(sitegroup.UserIDEQ(owner), sitegroup.NameEQ(name)).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return biz.SiteError("GROUP_TAKEN")
		}
		now := r.nodes().Now()
		g, err := tx.SiteGroup.Create().SetUserID(owner).SetName(name).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			return err
		}
		out, err = r.groupDTO(ctx, tx.Client(), g)
		return err
	})
	return out, err
}

func (r *SiteRepo) UpdateGroup(ctx context.Context, ownerScope uint32, req *pb.UpdateSiteGroupRequest) (*pb.SiteGroup, error) {
	name, err := siteGroupName(req.GetName())
	if err != nil {
		return nil, err
	}
	var out *pb.SiteGroup
	err = r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, err := groupRow(ctx, tx.Client(), req.GetId(), ownerScope)
		if err != nil {
			return err
		}
		taken, err := tx.SiteGroup.Query().Where(sitegroup.UserIDEQ(g.UserID), sitegroup.NameEQ(name), sitegroup.IDNEQ(g.ID)).Exist(ctx)
		if err != nil {
			return err
		}
		if taken {
			return biz.SiteError("GROUP_TAKEN")
		}
		if g, err = g.Update().SetName(name).SetUpdatedAt(r.nodes().Now()).Save(ctx); err != nil {
			return err
		}
		out, err = r.groupDTO(ctx, tx.Client(), g)
		return err
	})
	return out, err
}

// DeleteGroup removes the label; its sites stay, ungrouped.
func (r *SiteRepo) DeleteGroup(ctx context.Context, ownerScope uint32, id uint64) error {
	return r.nodes().transaction(ctx, func(ctx context.Context, tx *ent.Tx) error {
		g, err := groupRow(ctx, tx.Client(), id, ownerScope)
		if err != nil {
			return err
		}
		if _, err = tx.Site.Update().Where(site.GroupIDEQ(g.ID)).ClearGroupID().Save(ctx); err != nil {
			return err
		}
		return tx.SiteGroup.DeleteOne(g).Exec(ctx)
	})
}

// BatchCreate adds one site per line through Create, so each line gets every
// single-site check and its own transaction. Without continue_on_error a
// format error stops the batch before any write, and the first failed create
// stops the rest (reported as SITE_BATCH_SKIPPED). / §9.9 批量添加, M6-02
func (r *SiteRepo) BatchCreate(ctx context.Context, ownerScope uint32, req *pb.BatchCreateSitesRequest) (*pb.BatchCreateSitesResponse, error) {
	lines, err := biz.ParseSiteBatch(req.GetLines())
	if err != nil {
		return nil, err
	}
	out := &pb.BatchCreateSitesResponse{Results: []*pb.BatchCreateSiteResult{}}
	fail := func(res *pb.BatchCreateSiteResult, err error) {
		e := kerrors.FromError(err)
		res.Reason, res.Message = e.Reason, e.Message
		out.Failed++
	}
	stop := false
	if !req.GetContinueOnError() {
		for _, l := range lines {
			stop = stop || l.Err != nil
		}
	}
	for _, l := range lines {
		res := &pb.BatchCreateSiteResult{Line: l.Line, Domains: l.Domains}
		out.Results = append(out.Results, res)
		switch {
		case l.Err != nil:
			fail(res, l.Err)
			continue
		case stop:
			fail(res, biz.SiteError("BATCH_SKIPPED"))
			continue
		}
		origin, err := batchOrigin(l.Origins)
		if err != nil {
			fail(res, err)
			stop = !req.GetContinueOnError()
			continue
		}
		d := &pb.Site{UserPackageId: &req.UserPackageId, Domains: l.Domains, GroupId: req.GroupId, Origin: origin}
		if ownerScope == 0 {
			d.UserId = req.UserId
		}
		created, err := r.Create(ctx, ownerScope, d)
		if err != nil {
			fail(res, err)
			stop = !req.GetContinueOnError()
			continue
		}
		res.SiteId = &created.Id
		out.Created++
	}
	return out, nil
}

// batchOrigin splits "address[:port]"; every address must use the same port
// (default 80), which becomes the origin HTTP port.
func batchOrigin(addresses []string) (*pb.SiteOrigin, error) {
	out := &pb.SiteOrigin{}
	port := uint32(0)
	for _, a := range addresses {
		host, p := a, uint32(80)
		if h, raw, err := net.SplitHostPort(a); err == nil {
			n, err := strconv.ParseUint(raw, 10, 16)
			if err != nil || n == 0 {
				return nil, biz.SiteError("INVALID_BATCH")
			}
			host, p = h, uint32(n)
		}
		if port != 0 && p != port {
			return nil, biz.SiteError("INVALID_BATCH")
		}
		port = p
		out.Servers = append(out.Servers, &pb.SiteOriginServer{Address: host})
	}
	out.HttpPort = &port
	return out, nil
}
