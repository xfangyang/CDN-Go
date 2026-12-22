package constants

// PermissionClass is explicit: a new route must be reviewed before any built-in grant. / 新能力必须显式分类。
type PermissionClass string

const (
	PermissionSelf           PermissionClass = "self"
	PermissionBusinessRead   PermissionClass = "business-read"
	PermissionBusinessWrite  PermissionClass = "business-write"
	PermissionSystem         PermissionClass = "system"
	PermissionCustomer       PermissionClass = "customer"
	PermissionFinanceRead    PermissionClass = "finance-read"
	PermissionFinanceWrite   PermissionClass = "finance-write"
	PermissionFinanceApprove PermissionClass = "finance-approve"
)

// MasterPermissionClasses retains GoWind codes, including their historical spelling. / 不批量重命名旧权限。
// No prefix or HTTP-method inference may grant future capabilities. / 不以通配或 HTTP 方法推导授权。
func MasterPermissionClasses() map[string]PermissionClass {
	groups := map[PermissionClass][]string{
		PermissionSelf: {
			"cdn:overview:view",
			SystemAccessBackendPermissionCode, "cdn:license:view", "logout:create", "me:view", "me:edit", "me:create", "me:delete",
			"mfa:view", "mfa:create", "mfa:delete", "route:view", "perm-code:view", "initial-context:view", "dict:view",
		},
		PermissionBusinessRead: {
			"cdn:statistics:view", "cdn:access-log:view",
			"cdn:dns:view", "cdn:monitor:view",
			"cdn:line:view", "cdn:l2:view", "cdn:package:view", "cdn:user-package:view", "cdn:site:view", "cdn:stream:view", "cdn:cc:view", "cdn:acl:view", "cdn:waf:view", "cdn:certificate:view", "cdn:cache-task:view", "cdn:ban:view",
			"cdn:area:view", "cdn:node:view", "cdn:config:view",
			"cdn:task:view",
			"cdn:announcement:view", "cdn:message:view", "cdn:notification:view",
			"cdn:customer:view", "cdn:user-group:view", "dashboard:view", "file:view",
			"login-audit-log:view", "api-audit-log:view", "operation-audit-log:view", "datum-access-audit-log:view",
			"internal-message:view", "notification-delivery:view", "redi-cache-monitor:view", "server-monitor:view",
		},
		PermissionBusinessWrite: {
			"cdn:access-log:download",
			"cdn:dns:manage", "cdn:monitor:manage",
			"cdn:line:manage", "cdn:l2:manage", "cdn:package:manage", "cdn:user-package:manage", "cdn:site:manage", "cdn:stream:manage", "cdn:cc:manage", "cdn:acl:manage", "cdn:waf:manage", "cdn:certificate:manage", "cdn:cache-task:manage", "cdn:ban:manage",
			"cdn:area:manage", "cdn:node:manage", "cdn:node:install", "cdn:config:manage",
			"cdn:task:cancel",
			"cdn:announcement:manage",
			"cdn:customer:manage", "cdn:user-group:manage", "file:create", "file:edit", "file:delete",
			"internal-message:create", "internal-message:edit", "internal-message:delete",
		},
		PermissionSystem: {
			SystemPlatformAdminPermissionCode, SystemTenantManagerPermissionCode, SystemManageTenantsPermissionCode, SystemAuditLogsPermissionCode,
			"cdn:license:manage", "cdn:settings:manage", "role:view", "role:create", "role:edit", "role:delete",
			"permission:view", "permission:create", "permission:edit", "permission:delete",
			"permission-group:view", "permission-group:create", "permission-group:edit", "permission-group:delete",
			"api:view", "api:create", "api:edit", "api:delete", "menu:view", "menu:create", "menu:edit", "menu:delete",
			"user:view", "user:create", "user:edit", "user:delete",
			"access-key:view", "access-key:create", "access-key:edit", "access-key:delete",
			"config:view", "config:create", "config:edit", "config:delete",
			"login-policy:view", "login-policy:create", "login-policy:edit", "login-policy:delete",
			"org-unit:view", "org-unit:create", "org-unit:edit", "org-unit:delete",
			"position:view", "position:create", "position:edit", "position:delete",
			"dict:create", "dict:edit", "dict:delete", "policy-evaluation-log:view", "permission-audit-log:view",
			"notification-channel:view", "notification-channel:create", "notification-channel:edit", "notification-channel:delete",
			"notification-rule:view", "notification-rule:create", "notification-rule:edit", "notification-rule:delete",
			// These old points also bind global sessions; do not grant them as self-service. / 不能借本人会话入口授予全局控制。
			"online-session:view", "online-session:create",
		},
		PermissionFinanceRead:    {"cdn:finance:view"},
		PermissionFinanceWrite:   {"cdn:finance:manage", "cdn:finance:adjust"},
		PermissionFinanceApprove: {"cdn:finance:approve"},
		PermissionCustomer: {
			"cdn:portal:view", "cdn:my-statistics:view", "cdn:my-access-log:view", "cdn:my-access-log:download", "cdn:my-log:view", "cdn:account:view", "cdn:account:security",
			"cdn:my-announcement:view", "cdn:my-message:view", "cdn:my-message:read",
			"cdn:my-subscription:view", "cdn:my-subscription:manage", "cdn:my-package-catalog:view",
			"cdn:my-user-package:view", "cdn:my-user-package:manage", "cdn:my-user-package:purchase", "cdn:my-finance:view", "cdn:my-finance:manage",
			"cdn:my-site:view", "cdn:my-site:manage", "cdn:my-stream:view", "cdn:my-stream:manage", "cdn:my-cc:view", "cdn:my-cc:manage", "cdn:my-acl:view", "cdn:my-acl:manage", "cdn:my-waf:view", "cdn:my-waf:manage", "cdn:my-certificate:view", "cdn:my-certificate:manage", "cdn:my-cache-task:view", "cdn:my-cache-task:manage", "cdn:my-ban:view", "cdn:my-ban:manage",
		},
	}
	result := make(map[string]PermissionClass)
	for class, codes := range groups {
		for _, code := range codes {
			result[code] = class
		}
	}
	return result
}
