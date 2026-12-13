package server

import (
	admin "cdn-go/api/gen/go/cdn/admin/service/v1"
	user "cdn-go/api/gen/go/cdn/user/service/v1"
	"cdn-go/pkg/routepolicy"
)

// certificateRoutePolicies declares every certificate route. / R-AUTH-06
func certificateRoutePolicies() []routepolicy.Route {
	a, u := routepolicy.PortalAdmin, routepolicy.PortalUser
	read, write := routepolicy.LicenseRead, routepolicy.LicenseBusiness
	return []routepolicy.Route{
		{Method: "GET", Path: "/api/admin/v1/certificates", Operation: admin.OperationCertificateServiceList, Permission: "cdn:certificate:view", Portal: a, License: read},
		{Method: "GET", Path: "/api/admin/v1/certificates/{id}", Operation: admin.OperationCertificateServiceGet, Permission: "cdn:certificate:view", Portal: a, License: read},
		{Method: "POST", Path: "/api/admin/v1/certificates", Operation: admin.OperationCertificateServiceCreate, Permission: "cdn:certificate:manage", Portal: a, License: write},
		{Method: "PUT", Path: "/api/admin/v1/certificates/{id}", Operation: admin.OperationCertificateServiceUpdate, Permission: "cdn:certificate:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/certificates/{id}/delete", Operation: admin.OperationCertificateServiceDelete, Permission: "cdn:certificate:manage", Portal: a, License: write},
		{Method: "POST", Path: "/api/admin/v1/certificates/{id}/issue", Operation: admin.OperationCertificateServiceIssue, Permission: "cdn:certificate:manage", Portal: a, License: write},
		{Method: "GET", Path: "/api/user/v1/certificates", Operation: user.OperationMyCertificateServiceList, Permission: "cdn:my-certificate:view", Portal: u, License: read},
		{Method: "GET", Path: "/api/user/v1/certificates/{id}", Operation: user.OperationMyCertificateServiceGet, Permission: "cdn:my-certificate:view", Portal: u, License: read},
		{Method: "POST", Path: "/api/user/v1/certificates", Operation: user.OperationMyCertificateServiceCreate, Permission: "cdn:my-certificate:manage", Portal: u, License: write},
		{Method: "PUT", Path: "/api/user/v1/certificates/{id}", Operation: user.OperationMyCertificateServiceUpdate, Permission: "cdn:my-certificate:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/certificates/{id}/delete", Operation: user.OperationMyCertificateServiceDelete, Permission: "cdn:my-certificate:manage", Portal: u, License: write},
		{Method: "POST", Path: "/api/user/v1/certificates/{id}/issue", Operation: user.OperationMyCertificateServiceIssue, Permission: "cdn:my-certificate:manage", Portal: u, License: write},
	}
}
