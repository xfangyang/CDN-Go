package data

import (
	"context"
	"net"
	"strings"

	pb "cdn-go/api/gen/go/cdn/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	appViewer "cdn-go/pkg/entgo/viewer"

	kerrors "github.com/go-kratos/kratos/v2/errors"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// siteBatchUpdatePaths are the fields 批量修改 may change; identity, the
// certificate and HTTPS stay per site. / M6-05
var siteBatchUpdatePaths = map[string]bool{
	"origin": true, "cache_rules": true, "cacheRules": true, "http_enabled": true, "httpEnabled": true,
	"http_ports": true, "httpPorts": true, "advanced": true, "group_id": true, "groupId": true, "remark": true,
}

// MaxSiteBatchUpdate bounds one 批量修改 request.
const MaxSiteBatchUpdate = 100

// BatchUpdate applies one change to each listed site through Update, so
// every site passes the same checks; failures are reported per site and do
// not stop the others. / M6-05
func (r *SiteRepo) BatchUpdate(ctx context.Context, ownerScope uint32, req *pb.BatchUpdateSitesRequest) (*pb.BatchUpdateSitesResponse, error) {
	if req == nil || req.Data == nil || len(req.GetItems()) == 0 || len(req.GetItems()) > MaxSiteBatchUpdate ||
		req.GetUpdateMask() == nil || len(req.GetUpdateMask().GetPaths()) == 0 {
		return nil, biz.SiteError("INVALID_REQUEST")
	}
	for _, path := range req.GetUpdateMask().GetPaths() {
		if !siteBatchUpdatePaths[path] {
			return nil, biz.SiteError("UNSUPPORTED_FIELD")
		}
	}
	out := &pb.BatchUpdateSitesResponse{Results: make([]*pb.BatchUpdateSiteResult, 0, len(req.GetItems()))}
	seen := map[uint64]bool{}
	for _, item := range req.GetItems() {
		result := &pb.BatchUpdateSiteResult{Id: item.GetId()}
		var err error
		if seen[item.GetId()] {
			err = biz.SiteError("INVALID_REQUEST")
		} else {
			seen[item.GetId()] = true
			_, err = r.Update(ctx, ownerScope, &pb.UpdateSiteRequest{Id: item.GetId(), Revision: item.GetRevision(),
				Data: req.Data, UpdateMask: req.UpdateMask})
		}
		if err != nil {
			e := kerrors.FromError(err)
			if e.Code >= 500 {
				return nil, err
			}
			result.Reason, result.Message = e.Reason, e.Message
			out.Failed++
		} else {
			out.Updated++
		}
		out.Results = append(out.Results, result)
	}
	return out, nil
}

func (r *SiteRepo) lookupCNAME(ctx context.Context, host string) (string, error) {
	if r.LookupCNAME != nil {
		return r.LookupCNAME(ctx, host)
	}
	return net.DefaultResolver.LookupCNAME(ctx, host)
}

// siteDNSProbeLabel stands in for any name under a wildcard domain.
const siteDNSProbeLabel = "cdn-dns-check"

// CheckDns is 解析检测: it looks up each domain's canonical name and reports
// whether it reaches the package CNAME. Read-only; nothing is written to any
// DNS provider. / §9.9 解析检测, R-SITE-04
func (r *SiteRepo) CheckDns(ctx context.Context, ownerScope uint32, id uint64) (*pb.CheckSiteDnsResponse, error) {
	ctx = appViewer.NewSystemViewerContext(ctx)
	c := r.nodes().client
	row, err := siteRow(ctx, c, id, ownerScope, false)
	if err != nil {
		return nil, err
	}
	pkg, err := c.UserPackage.Get(ctx, row.UserPackageID)
	if err != nil {
		return nil, err
	}
	names, err := siteDomains(ctx, c, row.ID)
	if err != nil {
		return nil, err
	}
	out := &pb.CheckSiteDnsResponse{Expected: pkg.CnameFqdn, Results: make([]*pb.SiteDnsResult, 0, len(names))}
	for _, name := range names {
		host := name
		if strings.HasPrefix(name, "*.") {
			host = siteDNSProbeLabel + name[1:]
		}
		result := &pb.SiteDnsResult{Domain: name, Status: pb.SiteDnsStatus_SITE_DNS_STATUS_LOOKUP_FAILED}
		if canonical, err := r.lookupCNAME(ctx, host); err == nil {
			result.Cname = strings.TrimSuffix(strings.ToLower(canonical), ".")
			result.Status = pb.SiteDnsStatus_SITE_DNS_STATUS_NOT_READY
			if biz.CNAMEReady(canonical, pkg.CnameFqdn, pkg.LineFqdn) {
				result.Status = pb.SiteDnsStatus_SITE_DNS_STATUS_READY
			}
		}
		out.Results = append(out.Results, result)
	}
	out.CheckedAt = timestamppb.New(r.nodes().Now())
	return out, nil
}
