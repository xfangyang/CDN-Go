package main

import (
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/pkg/dnsprovider"
)

// Trusted construction dependency; accounts cannot supply an endpoint or client.
var dnsProviderBuilder = dnsprovider.New

func configuredDNS(nodes *data.NodeRepo, system *data.SystemRepo, secrets biz.SecretStore) (*data.DNSRepo, *data.DNSNodeReferences) {
	repo := data.NewDNSRepo(nodes, system, secrets)
	repo.BuildProvider = dnsProviderBuilder
	lines := data.NewLineGroupRepo(repo)
	lines.References = data.NewPackageLineReferences(repo)
	repo.References = append(repo.References, lines)
	repo.LineGuard = lines.GuardTask
	repo.PackageDNS = data.NewUserPackageRepo(repo, lines)
	refs := &data.DNSNodeReferences{DNS: repo, Lines: lines}
	nodes.References = append(nodes.References, refs)
	return repo, refs
}
