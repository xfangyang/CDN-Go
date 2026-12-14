package data

import (
	"context"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data/ent"
)

// PackageResources joins the website and 四层转发 adapters so package change
// and deletion see every real resource. / U-037, U-085, R-PKG-13, R-STREAM-02
type PackageResources struct {
	Sites   *SiteRepo
	Streams *StreamRepo
}

var (
	_ PackageDeleteResources = PackageResources{}
	_ PackageChangeResources = PackageResources{}
)

func (p PackageResources) ReferenceTables() []string {
	return append(p.Sites.ReferenceTables(), p.Streams.ReferenceTables()...)
}

func (p PackageResources) Usage(ctx context.Context, client *ent.Client, owner, packageID uint64) (biz.PackageChangeResourceUsage, error) {
	usage, err := p.Sites.Usage(ctx, client, owner, packageID)
	if err != nil {
		return usage, err
	}
	streams, err := p.Streams.Usage(ctx, client, owner, packageID)
	usage.StreamPorts = streams.StreamPorts
	return usage, err
}

func (p PackageResources) References(ctx context.Context, client *ent.Client, packageID uint64) ([]biz.PackageDeleteReference, error) {
	sites, err := p.Sites.References(ctx, client, packageID)
	if err != nil {
		return nil, err
	}
	streams, err := p.Streams.References(ctx, client, packageID)
	return append(sites, streams...), err
}

func (p PackageResources) DeleteTx(ctx context.Context, tx *ent.Tx, ref biz.PackageDeleteReference, actor uint32) error {
	if ref.Kind == biz.PackageDeleteStream {
		return p.Streams.DeleteTx(ctx, tx, ref, actor)
	}
	return p.Sites.DeleteTx(ctx, tx, ref, actor)
}
