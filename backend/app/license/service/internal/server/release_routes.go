package server

import (
	admin "cdn-go/api/gen/go/license/admin/service/v1"
	client "cdn-go/api/gen/go/license/client/service/v1"
	store "cdn-go/api/gen/go/license/store/service/v1"
	"cdn-go/pkg/routepolicy"
)

func releaseRoutes() []routepolicy.Route {
	return []routepolicy.Route{
		{Method: "GET", Path: "/license/admin/v1/releases", Operation: admin.OperationReleaseServiceList, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_release:read"},
		{Method: "GET", Path: "/license/admin/v1/releases/{id}", Operation: admin.OperationReleaseServiceGet, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseRead, Permission: "cdn:license_release:read"},
		{Method: "POST", Path: uploadPath, Operation: admin.OperationReleaseUploadServiceUpload, Portal: routepolicy.PortalAdmin, License: routepolicy.LicenseBusiness, Permission: "cdn:license_release:upload"},
		{Method: "GET", Path: "/license/store/v1/releases", Operation: store.OperationDownloadServiceList, Portal: routepolicy.PortalUser, License: routepolicy.LicenseRead, Permission: "cdn:license_store:access"},
		{Method: "POST", Path: "/license/client/v1/download-token", Operation: client.OperationDownloadServiceToken, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseBusiness, Public: true},
		{Method: "GET", Path: "/license/client/v1/releases", Operation: client.OperationDownloadServiceReleases, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseRead, Public: true},
		{Method: "GET", Path: "/license/client/v1/releases/{id}/manifest", Operation: client.OperationDownloadServiceManifest, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseRead, Public: true},
		{Method: "GET", Path: releaseFilePath, Operation: client.OperationFileDownloadServiceFile, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseRead, Public: true},
		{Method: "HEAD", Path: releaseFilePath, Operation: client.OperationFileDownloadServiceHead, Portal: routepolicy.PortalOpen, License: routepolicy.LicenseRead, Public: true},
	}
}
