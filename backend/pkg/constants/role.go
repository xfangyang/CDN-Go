package constants

const (
	// RoleCodeSpilt 角色代码分隔符
	RoleCodeSpilt = ":"

	// TemplateRoleCodePrefix 模板角色代码前缀
	TemplateRoleCodePrefix = "template" + RoleCodeSpilt
	// PlatformRoleCodePrefix 平台角色代码前缀
	PlatformRoleCodePrefix = "platform" + RoleCodeSpilt
	// TenantRoleCodePrefix 租户角色代码前缀
	TenantRoleCodePrefix = "tenant" + RoleCodeSpilt

	// PlatformAdminRoleCode 平台管理员角色代码
	PlatformAdminRoleCode = PlatformRoleCodePrefix + "admin"
	SuperAdminRoleCode    = "super_admin"
	OperatorRoleCode      = "cdn_operator"
	FinanceRoleCode       = "cdn_finance"
	ViewerRoleCode        = "cdn_viewer"
	CustomerRoleCode      = "cdn_customer"
	// TenantAdminRoleCode 租户管理员角色代码
	TenantAdminRoleCode = TenantRoleCodePrefix + "manager"
	// TenantAdminTemplateRoleCode 租户管理员模板角色代码
	TenantAdminTemplateRoleCode = TemplateRoleCodePrefix + TenantAdminRoleCode

	// DefaultPlatformAdminRoleName 平台管理员角色默认名称
	DefaultPlatformAdminRoleName = "平台管理员"
	// DefaultTenantManagerRoleName 租户管理员角色默认名称
	DefaultTenantManagerRoleName = "租户管理员"
)

func HasRoleCodePrefix(roleCode string, prefix string) bool {
	return len(roleCode) >= len(prefix) && roleCode[0:len(prefix)] == prefix
}

func IsPlatformRoleCode(roleCode string) bool {
	return HasRoleCodePrefix(roleCode, PlatformRoleCodePrefix)
}

func IsTenantRoleCode(roleCode string) bool {
	return HasRoleCodePrefix(roleCode, TenantRoleCodePrefix)
}

func IsTemplateRoleCode(roleCode string) bool {
	return HasRoleCodePrefix(roleCode, TemplateRoleCodePrefix)
}

func ExtractRoleCodeFromTemplate(roleCode string) string {
	if IsTemplateRoleCode(roleCode) {
		return roleCode[len(TemplateRoleCodePrefix):]
	}
	return roleCode
}

// MachineRoleCode 只供访问密钥令牌使用，不能通过角色管理创建。 / Reserved exclusively for access-key tokens.
const MachineRoleCode = "sys:machine"

func IsReservedRoleCode(code string) bool { return code == MachineRoleCode }

// IsBuiltinRoleCode identifies the five fixed CDN role policies. / 五个固定权限矩阵角色。
func IsBuiltinRoleCode(code string) bool {
	switch code {
	case SuperAdminRoleCode, OperatorRoleCode, FinanceRoleCode, ViewerRoleCode, CustomerRoleCode:
		return true
	default:
		return false
	}
}
