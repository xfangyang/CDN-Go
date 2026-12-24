package server

import (
	"context"

	"github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/middleware/recovery"
	"github.com/go-kratos/kratos/v2/middleware/selector"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/go-kratos/kratos/v2/transport/http"

	authzEngine "github.com/tx7do/kratos-authz/engine"
	authz "github.com/tx7do/kratos-authz/middleware"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
	bLogger "github.com/tx7do/kratos-bootstrap/logger"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/service"

	adminV1 "cdn-go/api/gen/go/admin/service/v1"
	auditV1 "cdn-go/api/gen/go/audit/service/v1"
	cdnAdminV1 "cdn-go/api/gen/go/cdn/admin/service/v1"
	cdnUserV1 "cdn-go/api/gen/go/cdn/user/service/v1"

	"cdn-go/pkg/authorizer"
	appjwt "cdn-go/pkg/jwt"
	"cdn-go/pkg/middleware/auth"
	idempotencyMiddleware "cdn-go/pkg/middleware/idempotency"
	applogging "cdn-go/pkg/middleware/logging"
	"cdn-go/pkg/middleware/validate"
	"cdn-go/pkg/routepolicy"
)

// NewRestMiddleware 创建中间件
func NewRestMiddleware(
	ctx *bootstrap.Context,
	registry *routepolicy.Registry,
	accessTokenChecker auth.AccessTokenChecker,
	tenantAccessChecker auth.TenantAccessChecker,
	authorizer *authorizer.Authorizer,
	apiAuditLogRepo *data.ApiAuditLogRepo,
	loginLogRepo *data.LoginAuditLogRepo,
	operationAuditLogRepo *data.OperationAuditLogRepo,
	permissionAuditLogRepo *data.PermissionAuditLogRepo,
	dataAccessAuditLogRepo *data.DataAccessAuditLogRepo,
	policyEvaluationLogRepo *data.PolicyEvaluationLogRepo,
	licenseCheckers ...biz.LicenseChecker,
) []middleware.Middleware {
	var ms []middleware.Middleware
	// recovery 必须置于链首：任何中间件/handler 的 panic（如审计日志解析畸形 JWT）
	// 兜底为 500，避免崩溃请求 goroutine、被用作未认证 DoS。
	ms = append(ms, recovery.Recovery())
	ms = append(ms, applogging.Transport(bLogger.AsKratosLogger(ctx.GetLogger())))

	ms = append(ms, applogging.Server(
		applogging.WithResolveLoginIdentity(loginLogRepo.ResolveAttemptOwner),
		applogging.WithWriteApiLogFunc(func(ctx context.Context, data *auditV1.ApiAuditLog) error {
			// TODO 如果系统的负载比较小，可以同步写入数据库，否则，建议使用异步方式，即投递进队列。
			return apiAuditLogRepo.Create(ctx, &auditV1.CreateApiAuditLogRequest{Data: data})
		}),
		applogging.WithWriteLoginLogFunc(func(ctx context.Context, data *auditV1.LoginAuditLog) error {
			// TODO 如果系统的负载比较小，可以同步写入数据库，否则，建议使用异步方式，即投递进队列。
			return loginLogRepo.Create(ctx, &auditV1.CreateLoginAuditLogRequest{Data: data})
		}),
		applogging.WithWriteOperationAuditLogFunc(func(ctx context.Context, data *auditV1.OperationAuditLog) error {
			return operationAuditLogRepo.Create(ctx, &auditV1.CreateOperationAuditLogRequest{Data: data})
		}),
		applogging.WithWritePermissionAuditLogFunc(func(ctx context.Context, data *auditV1.PermissionAuditLog) error {
			return permissionAuditLogRepo.Create(ctx, &auditV1.CreatePermissionAuditLogRequest{Data: data})
		}),
		applogging.WithWriteDataAccessAuditLogFunc(func(ctx context.Context, data *auditV1.DataAccessAuditLog) error {
			return dataAccessAuditLogRepo.Create(ctx, &auditV1.CreateDataAccessAuditLogRequest{Data: data})
		}),
	))

	ms = append(ms, idempotencyMiddleware.Server())

	// R-AUTH-06：公开例外来自显式登记 / Authentication exemptions come only from the explicit route
	// declaration. A missing declaration fails closed even before bootstrap checks.
	ms = append(ms, routeDeclarationMiddleware(registry))

	ms = append(ms, routeAuthorizationMiddleware(registry, accessTokenChecker, tenantAccessChecker, newEvalLoggingEngine(authorizer.Engine(), policyEvaluationLogRepo)))

	if len(licenseCheckers) == 1 {
		ms = append(ms, LicenseMiddleware(registry, licenseCheckers[0]))
	}
	// Validate every RPC, including public recovery routes, after authentication/authorization and the license gate.
	ms = append(ms, validate.Validator())
	return ms
}

// routeAuthorizationMiddleware 供生产和完整路由拒绝测试共用。 / Share the actual authorization gate with route rejection tests.
func routeAuthorizationMiddleware(registry *routepolicy.Registry, accessTokenChecker auth.AccessTokenChecker, tenantAccessChecker auth.TenantAccessChecker, engine authzEngine.Authorizer) middleware.Middleware {
	return selector.Server(
		auth.Server(
			auth.WithAccessTokenChecker(accessTokenChecker),
			auth.WithTenantAccessChecker(tenantAccessChecker),
			auth.WithInjectMetadata(false),
			auth.WithInjectEnt(true),
		),
		authz.Server(engine),
	).
		Match(func(ctx context.Context, _ string) bool {
			route, ok := declaredRoute(ctx, registry)
			return !ok || !route.Public
		}).
		Build()

}

// NewRestServer new an REST server.
func NewRestServer(
	ctx *bootstrap.Context,

	middlewares []middleware.Middleware,
	inventory *routepolicy.HTTPRoutes,

	authenticationService *service.AuthenticationService,
	mfaService *service.MfaService,
	loginPolicyService *service.LoginPolicyService,

	portalService *service.AdminPortalService,

	fileService *service.FileService,
	fileTransferService *service.FileTransferService,

	dictTypeService *service.DictTypeService,
	dictEntryService *service.DictEntryService,
	languageService *service.LanguageService,

	userService *service.UserService,
	userProfileService *service.UserProfileService,
	roleService *service.RoleService,
	positionService *service.PositionService,
	orgUnitService *service.OrgUnitService,

	menuService *service.MenuService,
	apiService *service.ApiService,
	permissionService *service.PermissionService,
	permissionGroupService *service.PermissionGroupService,
	permissionAuditLogService *service.PermissionAuditLogService,
	policyEvaluationLogService *service.PolicyEvaluationLogService,

	loginAuditLogService *service.LoginAuditLogService,
	apiAuditLogService *service.ApiAuditLogService,
	operationAuditLogService *service.OperationAuditLogService,
	dataAccessAuditLogService *service.DataAccessAuditLogService,
	redisCacheMonitorService *service.RedisCacheMonitorService,
	serverMonitorService *service.ServerMonitorService,
	notificationChannelService *service.NotificationChannelService,
	notificationService *service.NotificationService,
	onlineSessionService *service.OnlineSessionService,
	dashboardService *service.DashboardService,

	internalMessageService *service.InternalMessageService,
	internalMessageCategoryService *service.InternalMessageCategoryService,
	internalMessageRecipientService *service.InternalMessageRecipientService,

	// register:param ── 新模块服务形参在此行后注册(make register 工具锚点,勿删)
	notificationRuleService *service.NotificationRuleService,
	accessKeyService *service.AccessKeyService,
	configService *service.ConfigService,
	accounts ...AccountServices,
) (*http.Server, error) {
	cfg := ctx.GetConfig()

	if cfg == nil || cfg.Server == nil || cfg.Server.Rest == nil {
		return nil, nil
	}

	srv, err := createPortalHTTPServer(cfg, inventory, middlewares...)
	if err != nil {
		return nil, err
	}

	registerAdminRoutes(srv, RestServices{
		// register:value ── 新模块服务值在此行后注册(make register 工具锚点,勿删)
		authenticationService:           authenticationService,
		mfaService:                      mfaService,
		loginPolicyService:              loginPolicyService,
		portalService:                   portalService,
		fileService:                     fileService,
		fileTransferService:             fileTransferService,
		dictTypeService:                 dictTypeService,
		dictEntryService:                dictEntryService,
		languageService:                 languageService,
		userService:                     userService,
		userProfileService:              userProfileService,
		roleService:                     roleService,
		positionService:                 positionService,
		orgUnitService:                  orgUnitService,
		menuService:                     menuService,
		apiService:                      apiService,
		permissionService:               permissionService,
		permissionGroupService:          permissionGroupService,
		permissionAuditLogService:       permissionAuditLogService,
		policyEvaluationLogService:      policyEvaluationLogService,
		loginAuditLogService:            loginAuditLogService,
		apiAuditLogService:              apiAuditLogService,
		operationAuditLogService:        operationAuditLogService,
		dataAccessAuditLogService:       dataAccessAuditLogService,
		redisCacheMonitorService:        redisCacheMonitorService,
		serverMonitorService:            serverMonitorService,
		notificationChannelService:      notificationChannelService,
		notificationService:             notificationService,
		onlineSessionService:            onlineSessionService,
		dashboardService:                dashboardService,
		internalMessageService:          internalMessageService,
		internalMessageCategoryService:  internalMessageCategoryService,
		internalMessageRecipientService: internalMessageRecipientService,
		notificationRuleService:         notificationRuleService,
		accessKeyService:                accessKeyService,
		configService:                   configService,
		accounts:                        accountServices(accounts),
	})
	return srv, nil
}

// userServiceServerAdapter 将 UserServiceHTTPServer 桥接为 UserServiceServer，
// 使其可以被 RedactedUserServiceServer 包装以实现 HTTP 路径的脱敏。
type userServiceServerAdapter struct {
	adminV1.UnsafeUserServiceServer
	adminV1.UserServiceHTTPServer
}

// RestServices 是生产与测试共用的注册清单 / Shared production and completeness-test handler inventory.
type RestServices struct {
	accounts AccountServices
	// register:field ── 新模块服务字段在此行后注册(make register 工具锚点,勿删)
	authenticationService           *service.AuthenticationService
	mfaService                      *service.MfaService
	loginPolicyService              *service.LoginPolicyService
	portalService                   *service.AdminPortalService
	fileService                     *service.FileService
	fileTransferService             *service.FileTransferService
	dictTypeService                 *service.DictTypeService
	dictEntryService                *service.DictEntryService
	languageService                 *service.LanguageService
	userService                     *service.UserService
	userProfileService              *service.UserProfileService
	roleService                     *service.RoleService
	positionService                 *service.PositionService
	orgUnitService                  *service.OrgUnitService
	menuService                     *service.MenuService
	apiService                      *service.ApiService
	permissionService               *service.PermissionService
	permissionGroupService          *service.PermissionGroupService
	permissionAuditLogService       *service.PermissionAuditLogService
	policyEvaluationLogService      *service.PolicyEvaluationLogService
	loginAuditLogService            *service.LoginAuditLogService
	apiAuditLogService              *service.ApiAuditLogService
	operationAuditLogService        *service.OperationAuditLogService
	dataAccessAuditLogService       *service.DataAccessAuditLogService
	redisCacheMonitorService        *service.RedisCacheMonitorService
	serverMonitorService            *service.ServerMonitorService
	notificationChannelService      *service.NotificationChannelService
	notificationService             *service.NotificationService
	onlineSessionService            *service.OnlineSessionService
	dashboardService                *service.DashboardService
	internalMessageService          *service.InternalMessageService
	internalMessageCategoryService  *service.InternalMessageCategoryService
	internalMessageRecipientService *service.InternalMessageRecipientService
	notificationRuleService         *service.NotificationRuleService
	accessKeyService                *service.AccessKeyService
	configService                   *service.ConfigService
}

func registerAdminRoutes(srv *http.Server, services RestServices) {
	adminV1.RegisterAuthenticationServiceHTTPServer(srv, services.authenticationService)

	adminV1.RegisterMfaServiceHTTPServer(srv, services.mfaService)

	adminV1.RegisterUserProfileServiceHTTPServer(srv, services.userProfileService)

	adminV1.RegisterAdminPortalServiceHTTPServer(srv, services.portalService)
	adminV1.RegisterLoginPolicyServiceHTTPServer(srv, services.loginPolicyService)

	adminV1.RegisterDictTypeServiceHTTPServer(srv, services.dictTypeService)
	adminV1.RegisterDictEntryServiceHTTPServer(srv, services.dictEntryService)
	adminV1.RegisterLanguageServiceHTTPServer(srv, services.languageService)

	adminV1.RegisterApiServiceHTTPServer(srv, services.apiService)
	adminV1.RegisterMenuServiceHTTPServer(srv, services.menuService)
	adminV1.RegisterPermissionServiceHTTPServer(srv, services.permissionService)
	adminV1.RegisterPermissionGroupServiceHTTPServer(srv, services.permissionGroupService)
	adminV1.RegisterPolicyEvaluationLogServiceHTTPServer(srv, services.policyEvaluationLogService)
	adminV1.RegisterPermissionAuditLogServiceHTTPServer(srv, services.permissionAuditLogService)

	// 字段权限装饰器在最内层（紧贴业务实现），静态脱敏 redact 在外层兜底；
	// 两者都按"清值"裁剪，protojson 默认不输出未填充字段，效果等价于移除字段。
	adminV1.RegisterUserServiceHTTPServer(srv, adminV1.RedactedUserServiceServer(
		service.NewFieldPermissionUserServiceServer(&userServiceServerAdapter{UserServiceHTTPServer: services.userService}),
		nil))
	adminV1.RegisterOrgUnitServiceHTTPServer(srv, services.orgUnitService)
	adminV1.RegisterRoleServiceHTTPServer(srv, services.roleService)
	adminV1.RegisterPositionServiceHTTPServer(srv, services.positionService)

	adminV1.RegisterLoginAuditLogServiceHTTPServer(srv, services.loginAuditLogService)
	adminV1.RegisterApiAuditLogServiceHTTPServer(srv, services.apiAuditLogService)
	adminV1.RegisterOperationAuditLogServiceHTTPServer(srv, services.operationAuditLogService)
	adminV1.RegisterDataAccessAuditLogServiceHTTPServer(srv, services.dataAccessAuditLogService)
	adminV1.RegisterRedisCacheMonitorServiceHTTPServer(srv, services.redisCacheMonitorService)
	adminV1.RegisterServerMonitorServiceHTTPServer(srv, services.serverMonitorService)
	adminV1.RegisterNotificationChannelServiceHTTPServer(srv, services.notificationChannelService)
	adminV1.RegisterNotificationServiceHTTPServer(srv, services.notificationService)
	adminV1.RegisterOnlineSessionServiceHTTPServer(srv, services.onlineSessionService)
	adminV1.RegisterDashboardServiceHTTPServer(srv, services.dashboardService)

	adminV1.RegisterFileServiceHTTPServer(srv, services.fileService)

	// 注册文件传输服务，用于处理文件上传下载等功能
	// TODO 它不能够使用代码生成器生成的Handler，需要手动注册。代码生成器生成的Handler无法处理文件上传下载的请求。
	// 但，代码生成器生成代码可以提供给OpenAPI使用。
	registerFileTransferServiceHandler(srv, services.fileTransferService)

	adminV1.RegisterInternalMessageServiceHTTPServer(srv, services.internalMessageService)
	adminV1.RegisterInternalMessageCategoryServiceHTTPServer(srv, services.internalMessageCategoryService)
	adminV1.RegisterInternalMessageRecipientServiceHTTPServer(srv, services.internalMessageRecipientService)

	// register:route ── 新模块路由在此行后注册(make register 工具锚点,勿删)
	adminV1.RegisterNotificationRuleServiceHTTPServer(srv, services.notificationRuleService)
	adminV1.RegisterAccessKeyServiceHTTPServer(srv, services.accessKeyService)
	adminV1.RegisterConfigServiceHTTPServer(srv, services.configService)
	cdnAdminV1.RegisterMasterLicenseServiceHTTPServer(srv, services.accounts.License)
	cdnAdminV1.RegisterCdnAdminPortalServiceHTTPServer(srv, services.accounts.AdminPortal)
	cdnUserV1.RegisterUserPortalServiceHTTPServer(srv, services.accounts.UserPortal)
	cdnUserV1.RegisterLicenseModeServiceHTTPServer(srv, services.accounts.UserLicense)
	cdnAdminV1.RegisterAccountSecurityServiceHTTPServer(srv, services.accounts.Initial)
	cdnUserV1.RegisterUserAuthServiceHTTPServer(srv, services.accounts.Authentication)
	cdnUserV1.RegisterUserAccountServiceHTTPServer(srv, services.accounts.Account)
	cdnUserV1.RegisterRegistrationServiceHTTPServer(srv, services.accounts.Registration)
	cdnAdminV1.RegisterCustomerServiceHTTPServer(srv, services.accounts.Customers)
	cdnAdminV1.RegisterUserGroupServiceHTTPServer(srv, services.accounts.Groups)
	cdnAdminV1.RegisterAreaServiceHTTPServer(srv, services.accounts.Areas)
	cdnAdminV1.RegisterDNSAccountServiceHTTPServer(srv, services.accounts.DNSAccounts)
	cdnAdminV1.RegisterRootDomainServiceHTTPServer(srv, services.accounts.RootDomains)
	cdnAdminV1.RegisterDNSRecordServiceHTTPServer(srv, services.accounts.DNSRecords)
	cdnAdminV1.RegisterDNSReconcileServiceHTTPServer(srv, services.accounts.DNSReconcile)
	cdnAdminV1.RegisterMonitorPointServiceHTTPServer(srv, services.accounts.MonitorPoint)
	cdnAdminV1.RegisterMonitorGroupServiceHTTPServer(srv, services.accounts.MonitorGroup)
	cdnAdminV1.RegisterMonitorPolicyServiceHTTPServer(srv, services.accounts.MonitorPolicy)
	cdnAdminV1.RegisterMonitorTargetServiceHTTPServer(srv, services.accounts.MonitorTarget)
	cdnAdminV1.RegisterMonitorSwitchLogServiceHTTPServer(srv, services.accounts.MonitorSwitchLog)
	cdnAdminV1.RegisterMonitorSettingsServiceHTTPServer(srv, services.accounts.MonitorSettings)
	cdnAdminV1.RegisterMonitorBandwidthServiceHTTPServer(srv, services.accounts.MonitorBandwidth)

	cdnAdminV1.RegisterLineGroupServiceHTTPServer(srv, services.accounts.LineGroups)
	cdnAdminV1.RegisterPackageGroupServiceHTTPServer(srv, services.accounts.PackageGroups)
	cdnAdminV1.RegisterPackagePlanServiceHTTPServer(srv, services.accounts.PackagePlans)
	cdnAdminV1.RegisterUpgradePackServiceHTTPServer(srv, services.accounts.UpgradePacks)
	cdnAdminV1.RegisterTrafficPackServiceHTTPServer(srv, services.accounts.TrafficPacks)
	cdnAdminV1.RegisterMarketingRuleServiceHTTPServer(srv, services.accounts.MarketingRules)
	cdnAdminV1.RegisterCouponServiceHTTPServer(srv, services.accounts.Coupons)
	cdnUserV1.RegisterPackageCatalogServiceHTTPServer(srv, services.accounts.PackageCatalog)
	cdnAdminV1.RegisterUserPackageServiceHTTPServer(srv, services.accounts.UserPackages)
	cdnAdminV1.RegisterSiteServiceHTTPServer(srv, services.accounts.Sites)
	cdnUserV1.RegisterMyUserPackageServiceHTTPServer(srv, services.accounts.MyUserPackages)
	cdnUserV1.RegisterMySiteServiceHTTPServer(srv, services.accounts.MySites)
	cdnAdminV1.RegisterStreamServiceHTTPServer(srv, services.accounts.Streams)
	cdnUserV1.RegisterMyStreamServiceHTTPServer(srv, services.accounts.MyStreams)
	cdnAdminV1.RegisterCcServiceHTTPServer(srv, services.accounts.Cc)
	cdnUserV1.RegisterMyCcServiceHTTPServer(srv, services.accounts.MyCc)
	cdnAdminV1.RegisterAclServiceHTTPServer(srv, services.accounts.Acl)
	cdnUserV1.RegisterMyAclServiceHTTPServer(srv, services.accounts.MyAcl)
	cdnAdminV1.RegisterWafServiceHTTPServer(srv, services.accounts.Waf)
	cdnUserV1.RegisterMyWafServiceHTTPServer(srv, services.accounts.MyWaf)
	cdnAdminV1.RegisterCertificateServiceHTTPServer(srv, services.accounts.Certificates)
	cdnUserV1.RegisterMyCertificateServiceHTTPServer(srv, services.accounts.MyCertificates)
	cdnUserV1.RegisterMyDNSAPIServiceHTTPServer(srv, services.accounts.MyDNSAPIs)
	cdnAdminV1.RegisterCacheTaskServiceHTTPServer(srv, services.accounts.CacheTasks)
	cdnUserV1.RegisterMyCacheTaskServiceHTTPServer(srv, services.accounts.MyCacheTasks)
	cdnAdminV1.RegisterBanServiceHTTPServer(srv, services.accounts.Bans)
	cdnUserV1.RegisterMyBanServiceHTTPServer(srv, services.accounts.MyBans)
	cdnAdminV1.RegisterPackageUsageServiceHTTPServer(srv, services.accounts.PackageUsage)
	cdnUserV1.RegisterMyPackageUsageServiceHTTPServer(srv, services.accounts.MyPackageUsage)
	cdnAdminV1.RegisterPackagePurchaseServiceHTTPServer(srv, services.accounts.PackagePurchases)
	cdnUserV1.RegisterMyPackagePurchaseServiceHTTPServer(srv, services.accounts.MyPackagePurchases)
	cdnAdminV1.RegisterPackageChangeServiceHTTPServer(srv, services.accounts.PackageChanges)
	cdnUserV1.RegisterMyPackageChangeServiceHTTPServer(srv, services.accounts.MyPackageChanges)
	cdnAdminV1.RegisterFinanceServiceHTTPServer(srv, services.accounts.Finance)
	cdnAdminV1.RegisterReceivableServiceHTTPServer(srv, services.accounts.Receivables)
	cdnUserV1.RegisterMyFinanceServiceHTTPServer(srv, services.accounts.MyFinance)
	cdnAdminV1.RegisterL2ConfigServiceHTTPServer(srv, services.accounts.L2Configs)
	cdnAdminV1.RegisterL2ConditionServiceHTTPServer(srv, services.accounts.L2Conditions)
	cdnAdminV1.RegisterNodeServiceHTTPServer(srv, services.accounts.Nodes)
	cdnAdminV1.RegisterNodeMonitorServiceHTTPServer(srv, services.accounts.NodeMonitor)
	cdnAdminV1.RegisterConfigPublishServiceHTTPServer(srv, services.accounts.ConfigPublication)
	cdnAdminV1.RegisterScopedSettingServiceHTTPServer(srv, services.accounts.ScopedSettings)
	cdnAdminV1.RegisterNodeUpgradeServiceHTTPServer(srv, services.accounts.NodeUpgrades)
	cdnAdminV1.RegisterInstallTokenServiceHTTPServer(srv, services.accounts.InstallTokens)
	cdnAdminV1.RegisterSettingServiceHTTPServer(srv, services.accounts.Settings)
	cdnAdminV1.RegisterBrandingServiceHTTPServer(srv, services.accounts.Branding)
	cdnUserV1.RegisterBrandingServiceHTTPServer(srv, services.accounts.Branding)
	cdnAdminV1.RegisterAnnouncementServiceHTTPServer(srv, services.accounts.System.Announcements)
	cdnAdminV1.RegisterCustomerMessageServiceHTTPServer(srv, services.accounts.System.Messages)
	cdnAdminV1.RegisterNotificationTaskServiceHTTPServer(srv, services.accounts.System.Notifications)
	cdnAdminV1.RegisterCdnSystemTaskServiceHTTPServer(srv, services.accounts.System.Tasks)
	cdnUserV1.RegisterAccountLogServiceHTTPServer(srv, services.accounts.System.Logs)
	cdnUserV1.RegisterAnnouncementServiceHTTPServer(srv, services.accounts.System.UserAnnouncements)
	cdnUserV1.RegisterCustomerMessageServiceHTTPServer(srv, services.accounts.System.UserMessages)
	cdnUserV1.RegisterNotificationSubscriptionServiceHTTPServer(srv, services.accounts.System.Subscriptions)

}

// AccountServices keeps the user BFF separate while sharing the master process. / 双门户只共享内核。
type AccountServices struct {
	MonitorPoint     *service.MonitorPointService
	MonitorGroup     *service.MonitorGroupService
	MonitorPolicy    *service.MonitorPolicyService
	MonitorTarget    *service.MonitorTargetService
	MonitorSwitchLog *service.MonitorSwitchLogService
	MonitorSettings  *service.MonitorSettingsService
	MonitorBandwidth *service.MonitorBandwidthService

	DNSAccounts        *service.DNSAccountService
	RootDomains        *service.RootDomainService
	DNSRecords         *service.DNSRecordService
	DNSReconcile       *service.DNSReconcileService
	LineGroups         *service.LineGroupService
	PackageGroups      *service.PackageGroupService
	PackagePlans       *service.PackagePlanService
	UpgradePacks       *service.UpgradePackService
	TrafficPacks       *service.TrafficPackService
	MarketingRules     *service.MarketingRuleService
	Coupons            *service.CouponService
	PackageCatalog     *service.PackageCatalogService
	UserPackages       *service.UserPackageService
	MyUserPackages     *service.MyUserPackageService
	Sites              *service.SiteService
	MySites            *service.MySiteService
	Streams            *service.StreamService
	MyStreams          *service.MyStreamService
	Cc                 *service.CcService
	MyCc               *service.MyCcService
	Acl                *service.AclService
	MyAcl              *service.MyAclService
	Waf                *service.WafService
	MyWaf              *service.MyWafService
	Certificates       *service.CertificateService
	MyCertificates     *service.MyCertificateService
	MyDNSAPIs          *service.MyDNSAPIService
	CacheTasks         *service.CacheTaskService
	MyCacheTasks       *service.MyCacheTaskService
	Bans               *service.BanService
	MyBans             *service.MyBanService
	PackageUsage       *service.PackageUsageService
	MyPackageUsage     *service.MyPackageUsageService
	PackagePurchases   *service.PackagePurchaseService
	MyPackagePurchases *service.MyPackagePurchaseService
	PackageChanges     *service.PackageChangeService
	MyPackageChanges   *service.PackageChangeService
	Finance            *service.FinanceService
	Receivables        *service.ReceivableService
	MyFinance          *service.MyFinanceService
	L2Configs          *service.L2ConfigService
	L2Conditions       *service.L2ConditionService
	AdminPortal        *service.CdnAdminPortalService
	UserPortal         *service.UserPortalService
	License            *service.MasterLicenseService
	UserLicense        *service.UserLicenseModeService
	System             SystemServices
	Initial            *service.InitialPasswordService
	Authentication     *service.UserAuthService
	Account            *service.UserAccountService
	Registration       *service.UserRegistrationService
	Customers          *service.CustomerService
	Groups             *service.UserGroupService
	Areas              *service.AreaService
	NodeMonitor        *service.NodeMonitorService
	Nodes              *service.NodeService
	ScopedSettings     *service.ScopedSettingService
	ConfigPublication  *service.ConfigPublishService
	NodeUpgrades       *service.NodeUpgradeService
	InstallTokens      *service.InstallTokenService
	Branding           *service.BrandingService
	Settings           *service.CDNSettingService
}
type SystemServices struct {
	Tasks             *service.CdnSystemTaskService
	Logs              *service.UserLogService
	Announcements     *service.CdnAnnouncementService
	Messages          *service.CdnMessageService
	Notifications     *service.CdnNotificationService
	UserAnnouncements *service.UserAnnouncementService
	UserMessages      *service.UserMessageService
	Subscriptions     *service.UserSubscriptionService
}

func accountServices(values []AccountServices) AccountServices {
	if len(values) == 1 {
		return values[0]
	}
	return AccountServices{}
}

func declaredRoute(ctx context.Context, registry *routepolicy.Registry) (routepolicy.Route, bool) {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return routepolicy.Route{}, false
	}
	htr, ok := tr.(*http.Transport)
	if !ok || htr.Request() == nil {
		return routepolicy.Route{}, false
	}
	return registry.Lookup(htr.Request().Method, htr.PathTemplate())
}

func routeDeclarationMiddleware(registry *routepolicy.Registry) middleware.Middleware {
	return func(next middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			route, ok := declaredRoute(ctx, registry)
			if !ok {
				return nil, errors.Forbidden("UNDECLARED_ROUTE", "route is not declared")
			}
			audience := appjwt.AudienceAdmin
			if route.Portal == routepolicy.PortalUser {
				audience = appjwt.AudienceUser
			}
			if route.Portal == routepolicy.PortalOpen {
				audience = appjwt.AudienceOpen
			}
			ctx = appjwt.WithAudience(ctx, audience)
			return next(ctx, req)
		}
	}
}
