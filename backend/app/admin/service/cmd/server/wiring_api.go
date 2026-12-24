package main

import (
	cdnConf "cdn-go/api/gen/go/cdn/conf/v1"
	"cdn-go/pkg/diagnostics"
	"cdn-go/pkg/esfirewall"
	"cdn-go/pkg/esx"
	"cdn-go/pkg/mailtext"
	"cdn-go/pkg/routepolicy"
	"context"
	"fmt"
	"github.com/go-kratos/kratos/v2"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"cdn-go/app/admin/service/cmd/server/assets"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/channel"
	"cdn-go/app/admin/service/internal/server"
	"cdn-go/app/admin/service/internal/service"
	"cdn-go/pkg/authorizer"
)

// initAPIApp 只装配门户和生产者，使用 Ent 仓储。 / Assemble portals and task producers only.
// initAPIApp is the hand-written wiring point for admin modules.
//
// 装配严格单向分层,自上而下的阅读顺序即依赖方向:
// The wiring is strictly layered; reading top-down follows the dependency direction:
//
//	基础设施 → 仓储层(data) → 认证与鉴权 → 服务层(service) → 传输层(server)
//
// 约定 / Conventions:
//   - 新增仓储/服务:在对应分层小节追加一行构造,并传给下游消费者;漏接由编译器在调用处报错。
//     To add a repo/service: append one constructor line in its layer section, then pass it to
//     downstream consumers; a missing connection is a compile error at the call site.
//   - 持有 cleanup 的资源创建成功后立即注册进 cleanups;任何一步失败,rollback 逆序执行已注册
//     的清理(shutdown 与中途失败共用同一条 LIFO 路径)。
//     Resources owning a cleanup register it immediately; rollback runs them LIFO both on
//     mid-way failure and on shutdown.
//   - 本文件只做构造与传参,不写业务逻辑。
//     Construction and parameter passing only; no business logic in this file.
func initAPIApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	// cleanup 注册表:rollback 时逆序执行。
	// Cleanup registry; rollback runs entries in reverse order.
	var cleanups []func()
	rollback := func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}

	registry, err := server.NewRouteRegistry(server.SSEPath(ctx))
	if err != nil {
		rollback()
		return nil, nil, err
	}

	var diagnosticConfig *cdnConf.Diagnostics
	if value, ok := ctx.GetCustomConfig("diagnostics"); ok {
		typed, ok := value.(*cdnConf.DiagnosticsConfig)
		if !ok {
			rollback()
			return nil, nil, fmt.Errorf("invalid diagnostics configuration")
		}
		diagnosticConfig = typed.GetDiagnostics()
	}
	diagnosticServer, err := diagnostics.New(diagnosticConfig.GetPprofEnabled(), diagnosticConfig.GetPprofAddress())
	if err != nil {
		rollback()
		return nil, nil, err
	}

	// ═══════════════════════ 一、基础设施 ═══════════════════════

	infra, cleanupInfra, err := newInfrastructure(ctx)
	if err != nil {
		return nil, nil, err
	}
	cleanups = append(cleanups, cleanupInfra)
	entClient, redisClient := infra.ent, infra.redis
	licenseRepo, licenseUsecase, closeLicense, err := newMasterLicense(ctx, infra)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	cleanups = append(cleanups, closeLicense)

	fileStore, cleanupFileStore, err := data.NewFileStore(ctx)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	cleanups = append(cleanups, cleanupFileStore)
	taskQueue, cleanupTaskQueue, err := data.NewTaskQueue(ctx)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	cleanups = append(cleanups, cleanupTaskQueue)

	// 认证基建:令牌缓存 → 认证器 → 访问令牌校验器。
	clientType := data.NewClientType()
	passwordCrypto := data.NewPasswordCrypto()
	captcha := data.NewCaptcha(redisClient)
	userTokenCache := data.NewUserTokenCache(ctx, redisClient)
	authenticator := data.NewAuthenticator(ctx, userTokenCache)
	loginRateLimiter := data.NewLoginRateLimiter(ctx, redisClient)
	mfaChallengeCache := data.NewMfaChallengeCache(ctx, redisClient, infra.secrets)
	vcodeCache := data.NewVCodeCache(ctx, redisClient)

	// ═══════════════════════ 二、仓储层(internal/data) ═══════════════════════

	// 身份与账号
	userRoleRepo := data.NewUserRoleRepo(ctx, entClient)
	userOrgUnitRepo := data.NewUserOrgUnitRepo(ctx, entClient)
	userPositionRepo := data.NewUserPositionRepo(ctx, entClient)
	membershipRoleRepo := data.NewMembershipRoleRepo(ctx, entClient)
	membershipPositionRepo := data.NewMembershipPositionRepo(ctx, entClient)
	membershipOrgUnitRepo := data.NewMembershipOrgUnitRepo(ctx, entClient)
	membershipRepo := data.NewMembershipRepo(ctx, entClient, membershipRoleRepo, membershipPositionRepo, membershipOrgUnitRepo)
	userRepo := data.NewUserRepo(ctx, entClient, userRoleRepo, userOrgUnitRepo, userPositionRepo, membershipRepo)
	configRepo := data.NewConfigRepo(ctx, entClient, redisClient)
	userCredentialRepo := data.NewUserCredentialRepo(ctx, entClient, passwordCrypto, configRepo)
	customerRepo := data.NewCustomerRepo(ctx, entClient, userCredentialRepo, infra.secrets)
	customerRepo.License = licenseRepo
	userMfaFactorRepo := data.NewUserMfaFactorRepo(ctx, entClient, infra.secrets)
	loginPolicyRepo := data.NewLoginPolicyRepo(ctx, entClient)

	// 组织架构与租户
	orgUnitRepo := data.NewOrgUnitRepo(ctx, entClient, userOrgUnitRepo)
	positionRepo := data.NewPositionRepo(ctx, entClient)
	tenantRepo := data.NewTenantRepo(ctx, entClient)
	planModuleRepo := data.NewPlanModuleRepo(ctx, entClient)

	// RBAC:权限 → 角色(聚合权限),Api/Menu 为权限挂载点
	permissionApiRepo := data.NewPermissionApiRepo(ctx, entClient)
	permissionMenuRepo := data.NewPermissionMenuRepo(ctx, entClient)
	rolePermissionRepo := data.NewRolePermissionRepo(ctx, entClient)
	roleOrgUnitRepo := data.NewRoleOrgUnitRepo(ctx, entClient)
	roleFieldPermissionRepo := data.NewRoleFieldPermissionRepo(ctx, entClient)
	roleMetadataRepo := data.NewRoleMetadataRepo(ctx, entClient)
	permissionRepo := data.NewPermissionRepo(ctx, entClient, permissionApiRepo, permissionMenuRepo)
	roleRepo := data.NewRoleRepo(ctx, entClient, rolePermissionRepo, roleOrgUnitRepo, permissionRepo, roleMetadataRepo, roleFieldPermissionRepo)
	accountSecurityRepo := data.NewAccountSecurityRepo(entClient, userRepo, roleRepo, userCredentialRepo)
	authenticator.SetRefreshIdentity(accountSecurityRepo)
	accountSecurity := &biz.AccountSecurityUsecase{Repository: accountSecurityRepo, Tickets: mfaChallengeCache}
	accessTokenChecker := data.NewTokenChecker(ctx, authenticator, clientType, accountSecurityRepo)
	permissionGroupRepo := data.NewPermissionGroupRepo(ctx, entClient)
	apiRepo := data.NewApiRepo(ctx, entClient)
	menuRepo := data.NewMenuRepo(ctx, entClient)

	// 审计日志
	apiAuditLogRepo := data.NewApiAuditLogRepo(ctx, entClient)
	loginAuditLogRepo := data.NewLoginAuditLogRepo(ctx, entClient)
	operationAuditLogRepo := data.NewOperationAuditLogRepo(ctx, entClient)
	permissionAuditLogRepo := data.NewPermissionAuditLogRepo(ctx, entClient)
	dataAccessAuditLogRepo := data.NewDataAccessAuditLogRepo(ctx, entClient)
	policyEvaluationLogRepo := data.NewPolicyEvaluationLogRepo(ctx, entClient)

	// 字典与多语言
	dictTypeRepo := data.NewDictTypeRepo(ctx, entClient)
	dictEntryI18nRepo := data.NewDictEntryI18nRepo(ctx, entClient)
	dictEntryRepo := data.NewDictEntryRepo(ctx, entClient, dictEntryI18nRepo)
	languageRepo := data.NewLanguageRepo(ctx, entClient)

	// 任务 / 文件 / 运维观测
	fileRepo := data.NewFileRepo(ctx, entClient)
	redisCacheMonitorRepo := data.NewRedisCacheMonitorRepo(ctx, redisClient)
	serverMonitorRepo := data.NewServerMonitorRepo(ctx, entClient)
	notificationChannelRepo := data.NewNotificationChannelRepo(ctx, entClient, infra.secrets)
	notificationChannelRepo.SetSystemSMTP(customerRepo)
	notificationDeliveryRepo := data.NewNotificationDeliveryRepo(ctx, entClient)
	dashboardRepo := data.NewDashboardRepo(ctx, entClient)

	// 站内信
	internalMessageRepo := data.NewInternalMessageRepo(ctx, entClient)
	internalMessageCategoryRepo := data.NewInternalMessageCategoryRepo(ctx, entClient)
	internalMessageRecipientRepo := data.NewInternalMessageRecipientRepo(ctx, entClient)

	// ── register:repo ── 新模块仓储在此行后注册(make register 工具锚点,勿删)
	notificationRuleRepo := data.NewNotificationRuleRepo(ctx, entClient)
	accessKeyRepo := data.NewAccessKeyRepo(ctx, entClient)

	// ═══════════════════════ 三、认证与鉴权 ═══════════════════════

	tenantAccessChecker := data.NewTenantAccessCheckerImpl(ctx, entClient)
	authorizerProvider := data.NewAuthorizerProvider(ctx, roleRepo, apiRepo, registry)
	authz, err := authorizer.NewAuthorizer(ctx, authorizerProvider)
	if err != nil {
		rollback()
		return nil, nil, err
	}

	cleanups = append(cleanups, authz.Close)

	// ═══════════════════════ 四、服务层(internal/service) ═══════════════════════

	// 通知投递：渠道注册表（EMAIL / WEBHOOK / INTERNAL）→ NotificationService → 各业务 service 只拿 Notifier。
	// 注册顺序即装配位置：新增一种渠道 = 在这里多 Register 一个 Sender，业务调用方不动。
	// 路由（事件 → 渠道 + 同步/异步）读 sys_notification_rules，不在这里登记，见 resolveRoute。
	channelRegistry := channel.NewRegistry()
	channelRegistry.Register(channel.NewEmailSender(notificationChannelRepo))
	channelRegistry.Register(channel.NewWebhookSender(notificationChannelRepo))
	notificationService := service.NewNotificationService(ctx, notificationDeliveryRepo, notificationRuleRepo, channelRegistry)
	notificationService.License = licenseRepo

	// 认证与登录策略
	authenticationService := service.NewAuthenticationService(ctx, userRepo, userCredentialRepo, roleRepo, tenantRepo, membershipRepo, orgUnitRepo, roleOrgUnitRepo, roleFieldPermissionRepo, permissionRepo, authenticator, clientType, captcha, loginRateLimiter, loginPolicyRepo, userMfaFactorRepo, mfaChallengeCache, vcodeCache, notificationService)
	mfaService := service.NewMfaService(ctx, userMfaFactorRepo, mfaChallengeCache, authenticator, loginRateLimiter, userRepo)
	authenticationService.SetAccountSecurity(accountSecurity)
	authenticationService.SetEmailRepository(customerRepo)
	authenticationService.SetUserCaptcha(data.NewUserCaptcha(redisClient))
	mfaService.SetAuthenticationService(authenticationService)
	initialPasswordService := service.NewInitialPasswordService(accountSecurity, authenticator)
	userAuthService := service.NewUserAuthService(authenticationService, mfaService, initialPasswordService)
	userAccountService := service.NewUserAccountService(userRepo, userCredentialRepo, authenticator, mfaService)
	customerService := service.NewCustomerService(customerRepo)
	groupService := service.NewUserGroupService(customerRepo)
	nodeCatalog, installTTL, err := configuredNodeArtifacts()
	if err != nil {
		rollback()
		return nil, nil, err
	}
	nodeRepo := data.NewNodeRepo(entClient.Client(), ctx.GetConfig().GetData().GetDatabase().GetDriver(), licenseRepo)
	areaService := service.NewAreaService(data.NewAreaRepo(nodeRepo))
	nodeService := service.NewNodeService(nodeRepo)
	installRepo := data.NewInstallTokenRepo(nodeRepo)
	installService := service.NewInstallTokenService(installRepo, &biz.InstallTokenUsecase{Repository: installRepo, Catalog: nodeCatalog, License: licenseRepo, TTL: installTTL, Now: nodeRepo.Now, Bootstrap: configuredNodeInstallation(ctx, nodeCatalog)})

	systemRepo := data.NewSystemRepo(customerRepo)
	dnsRepo, dnsReferences := configuredDNS(nodeRepo, systemRepo, infra.secrets)
	dnsAccounts := service.NewDNSAccountService(dnsRepo)
	rootDomains := service.NewRootDomainService(dnsRepo)
	dnsRecords := service.NewDNSRecordService(dnsRepo)
	dnsReconcile := service.NewDNSReconcileService(dnsRepo)
	lineGroups := service.NewLineGroupService(dnsReferences.Lines)
	packageRepo := data.NewPackageRepo(dnsReferences.Lines)
	packageGroups := &service.PackageGroupService{Repo: packageRepo}
	packagePlans := &service.PackagePlanService{Repo: packageRepo}
	packageCatalog := &service.PackageCatalogService{Repo: packageRepo}
	packageEntitlements := data.NewPackageEntitlementsRepo(nodeRepo)
	upgradePacks := &service.UpgradePackService{Repo: packageEntitlements, LicenseWriteGate: service.LicenseWriteGate{License: licenseRepo}}
	trafficPacks := &service.TrafficPackService{Repo: packageEntitlements, LicenseWriteGate: service.LicenseWriteGate{License: licenseRepo}}
	marketingRepo := data.NewMarketingRepo(nodeRepo)
	marketingRules := &service.MarketingRuleService{Repo: marketingRepo, LicenseWriteGate: service.LicenseWriteGate{License: licenseRepo}}
	coupons := &service.CouponService{Repo: marketingRepo, LicenseWriteGate: service.LicenseWriteGate{License: licenseRepo}}
	siteRepo := data.NewSiteRepo(dnsRepo.PackageDNS, packageEntitlements)
	siteRepo.Keys = infra.secrets
	sites := &service.SiteService{Repo: siteRepo}
	mySites := &service.MySiteService{Repo: siteRepo}
	streamRepo := data.NewStreamRepo(dnsRepo.PackageDNS, packageEntitlements)
	streams, myStreams := service.NewStreamService(streamRepo), service.NewMyStreamService(streamRepo)
	ccRepo := data.NewCcRepo(siteRepo, infra.secrets)
	if err := ccRepo.EnsureBuiltin(ctx.Context()); err != nil {
		rollback()
		return nil, nil, err
	}
	cc, myCc := service.NewCcService(ccRepo), service.NewMyCcService(ccRepo)
	aclRepo := data.NewAclRepo(siteRepo)
	acls, myAcls := service.NewAclService(aclRepo), service.NewMyAclService(aclRepo)
	wafRepo := data.NewWafRepo(nodeRepo)
	if err := wafRepo.EnsureBuiltin(ctx.Context()); err != nil {
		rollback()
		return nil, nil, err
	}
	wafs, myWafs := service.NewWafService(wafRepo), service.NewMyWafService(wafRepo)
	packageResources := data.PackageResources{Sites: siteRepo, Streams: streamRepo}
	certificateRepo := data.NewCertificateRepo(dnsRepo.PackageDNS)
	certificates := &service.CertificateService{Repo: certificateRepo}
	myCertificates := &service.MyCertificateService{Repo: certificateRepo}
	myDNSAPIs := &service.MyDNSAPIService{Repo: data.NewUserDNSAPIRepo(dnsRepo)}
	userPackages := &service.UserPackageService{Repo: dnsRepo.PackageDNS, Deletion: data.NewPackageDeleteRepo(dnsRepo.PackageDNS, packageResources)}
	myUserPackages := &service.MyUserPackageService{Repo: dnsRepo.PackageDNS, Entitlements: packageEntitlements}
	financeRepo, err := data.NewFinanceRepo(entClient.Client(), licenseRepo)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	finance := &service.FinanceService{Repo: financeRepo}
	myFinance := &service.MyFinanceService{Repo: financeRepo}
	systemRepo.Arrears = data.NewArrearsProjection(nodeRepo, dnsRepo.PackageDNS)
	receivables := &service.ReceivableService{Actions: data.NewReceivableActions(nodeRepo, financeRepo, systemRepo.Arrears)}
	packagePurchaseRepo := data.NewPackagePurchaseRepo(nodeRepo, dnsRepo.PackageDNS, financeRepo, marketingRepo, packageEntitlements, infra.secrets)
	packagePurchases := &service.PackagePurchaseService{Repo: packagePurchaseRepo}
	myPackagePurchases := &service.MyPackagePurchaseService{Repo: packagePurchaseRepo}
	packageChangeRepo := data.NewPackageChangeRepo(packagePurchaseRepo, packageResources, dnsRepo.PackageDNS)
	packageChanges := &service.PackageChangeService{Repo: packageChangeRepo, Switch: dnsRepo.PackageDNS}
	myPackageChanges := &service.PackageChangeService{Repo: packageChangeRepo, CustomerPortal: true}
	l2Repo := data.NewL2Repo(nodeRepo)
	if err := l2Repo.EnsureBuiltin(ctx.Context()); err != nil {
		rollback()
		return nil, nil, err
	}
	l2Configs := service.NewL2ConfigService(l2Repo)
	l2Conditions := service.NewL2ConditionService(l2Repo)
	monitorRepo, err := configuredMonitor(ctx, nodeRepo, systemRepo, dnsReferences)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	monitorControl := configuredMonitorControl(ctx, monitorRepo, infra)
	monitorPoints := service.NewMonitorPointService(monitorRepo)
	monitorGroups := service.NewMonitorGroupService(monitorRepo)
	monitorPolicies := service.NewMonitorPolicyService(monitorRepo)
	monitorTargets := service.NewMonitorTargetService(monitorRepo)
	monitorSwitchLogs := service.NewMonitorSwitchLogService(monitorRepo)
	monitorSettings := service.NewMonitorSettingsService(monitorRepo)
	monitorBandwidth := service.NewMonitorBandwidthService(monitorRepo)

	nodeConfigs, err := configuredNodeConfigRepo(nodeRepo, systemRepo, dnsRepo.PackageDNS, certificateRepo, infra.secrets)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	esClient, err := esx.FromEnvironment()
	if err != nil {
		rollback()
		return nil, nil, err
	}
	cleanups = append(cleanups, func() { esClient.Close() })
	nodeMonitorRepo := &data.NodeMonitorRepo{Nodes: nodeRepo}
	var packageUsageHistory data.PackageUsageHistoryReader
	if esClient != nil {
		nodeMonitorRepo.Reader = esClient
		packageUsageHistory = esClient
	}
	nodeMonitorService := &service.NodeMonitorService{Repo: nodeMonitorRepo}
	packageUsageRepo := data.NewPackageUsageQueryRepo(nodeConfigs, packageUsageHistory)
	packageUsage := &service.PackageUsageService{Repo: packageUsageRepo, System: systemRepo}
	myPackageUsage := &service.MyPackageUsageService{Repo: packageUsageRepo}
	nodeKeys := data.NewNodeESKeyRepo(nodeRepo, infra.secrets, esClient)
	nodeService.Lifecycle = data.NewNodeLifecycleRepo(nodeRepo, nodeConfigs, systemRepo, nodeKeys)
	nodeService.Lifecycle.References = dnsReferences
	nodeService.Firewall = data.NewNodeESFirewallRepo(nodeRepo, systemRepo, esfirewall.FromEnvironment())
	nodeService.Lifecycle.Firewall = nodeService.Firewall
	scopedSettingService := &service.ScopedSettingService{Repository: nodeRepo}
	configPublishService := &service.ConfigPublishService{Repository: nodeConfigs}
	agentService, err := configuredAgentService(ctx, infra, nodeRepo, systemRepo, nodeCatalog, nodeConfigs)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	agentService.ESKeys = nodeKeys
	agentRepo := agentService.Runtime.(*data.NodeAgentRepo)
	cacheTaskRepo := data.NewCacheTaskRepo(siteRepo, &data.NodeTaskRepo{Agents: agentRepo, System: systemRepo, Wakeup: &data.AgentWakeup{Client: infra.redis}})
	cacheTasks := &service.CacheTaskService{Repo: cacheTaskRepo}
	myCacheTasks := &service.MyCacheTaskService{Repo: cacheTaskRepo}
	banRepo := data.NewBanRepo(nodeRepo, &data.NodeTaskRepo{Agents: agentRepo, System: systemRepo, Wakeup: &data.AgentWakeup{Client: infra.redis}})
	bans := &service.BanService{Repo: banRepo}
	myBans := &service.MyBanService{Repo: banRepo}
	agentRepo.Monitors = monitorRepo
	agentRepo.StorePackageActivity = packageUsageRepo.StoreHeartbeatTx
	nodeUpgrades := data.NewNodeUpgradeRepo(nodeRepo, systemRepo, nodeCatalog)
	nodeUpgrades.InitialArtifacts = agentService.Artifacts
	agentService.Upgrades = nodeUpgrades
	agentService.Artifacts = nodeUpgrades
	nodeUpgradeService := &service.NodeUpgradeService{Repository: nodeUpgrades}
	nodeUpgradeService.SetLicenseGuard(licenseRepo)
	settingService := service.NewCDNSettingService(systemRepo)
	brandingService := service.NewBrandingService(systemRepo)
	mailtext.SetBrandResolver(systemRepo.BrandName)
	portalRepo := &data.PortalRepo{System: systemRepo, License: licenseRepo, Version: version}
	statisticsRepo := &data.StatisticsRepo{}
	if esClient != nil {
		portalRepo.Logs, statisticsRepo.Logs = esClient, esClient
	}
	logRepo := data.NewLogRepo(customerRepo, data.LogDownloadDir(ctx))
	if esClient != nil {
		logRepo.Store = esClient
	}
	adminOverview := service.NewCdnAdminPortalService(userRepo, roleRepo, portalRepo)
	adminOverview.Overview = biz.OverviewUsecase{Repository: portalRepo}
	adminOverview.Statistics = biz.StatisticsUsecase{Repository: statisticsRepo}
	adminOverview.SiteLogs = biz.LogUsecase{Repository: logRepo}
	userOverview := service.NewUserPortalService(userRepo, roleRepo, portalRepo)
	userOverview.Overview = biz.OverviewUsecase{Repository: portalRepo}
	userOverview.Statistics = biz.StatisticsUsecase{Repository: statisticsRepo}
	userOverview.SiteLogs = biz.LogUsecase{Repository: logRepo}
	systemServices := server.SystemServices{
		Tasks: service.NewCdnSystemTaskService(systemRepo), Logs: service.NewUserLogService(systemRepo),
		Announcements: service.NewCdnAnnouncementService(systemRepo), Messages: service.NewCdnMessageService(systemRepo), Notifications: service.NewCdnNotificationService(systemRepo),
		UserAnnouncements: service.NewUserAnnouncementService(systemRepo), UserMessages: service.NewUserMessageService(systemRepo), Subscriptions: service.NewUserSubscriptionService(systemRepo),
	}
	notificationService.RegisterSystemOutbox(systemRepo)
	registrationService := service.NewUserRegistrationService(customerRepo)
	loginPolicyService := service.NewLoginPolicyService(ctx, loginPolicyRepo)

	// 身份与组织
	userService := service.NewUserService(ctx, userRepo, roleRepo, userCredentialRepo, positionRepo, orgUnitRepo, tenantRepo, membershipRepo, authenticator)
	userProfileService := service.NewUserProfileService(ctx, userRepo, roleRepo, userCredentialRepo, authenticator, notificationService, vcodeCache, fileStore)
	userProfileService.SetEmailRepository(customerRepo)
	userProfileService.License = licenseRepo
	positionService := service.NewPositionService(ctx, positionRepo, orgUnitRepo)
	orgUnitService := service.NewOrgUnitService(ctx, orgUnitRepo, userRepo)

	// RBAC
	roleService := service.NewRoleService(ctx, authz, roleRepo, tenantRepo)
	menuService := service.NewMenuService(ctx, menuRepo)
	apiService := service.NewApiService(ctx, apiRepo, authz)
	permissionService := service.NewPermissionService(ctx, permissionRepo, permissionGroupRepo, menuRepo, apiRepo, roleRepo, authz)
	permissionGroupService := service.NewPermissionGroupService(ctx, permissionGroupRepo, permissionRepo)

	// 字典与多语言
	dictTypeService := service.NewDictTypeService(ctx, dictTypeRepo)
	dictEntryService := service.NewDictEntryService(ctx, dictEntryRepo)
	languageService := service.NewLanguageService(ctx, languageRepo)

	// 文件与任务
	fileService := service.NewFileService(ctx, fileRepo, fileStore)
	fileTransferService := service.NewFileTransferService(ctx, fileStore, fileRepo)
	fileTransferService.License = licenseRepo

	// 审计日志
	loginAuditLogService := service.NewLoginAuditLogService(ctx, loginAuditLogRepo)
	apiAuditLogService := service.NewApiAuditLogService(ctx, apiAuditLogRepo, apiRepo)
	operationAuditLogService := service.NewOperationAuditLogService(ctx, operationAuditLogRepo)
	dataAccessAuditLogService := service.NewDataAccessAuditLogService(ctx, dataAccessAuditLogRepo)
	permissionAuditLogService := service.NewPermissionAuditLogService(ctx, permissionAuditLogRepo)
	policyEvaluationLogService := service.NewPolicyEvaluationLogService(ctx, policyEvaluationLogRepo)

	// 运维观测与门户
	redisCacheMonitorService := service.NewRedisCacheMonitorService(ctx, redisCacheMonitorRepo)
	serverMonitorService := service.NewServerMonitorService(ctx, serverMonitorRepo)
	notificationChannelService := service.NewNotificationChannelService(ctx, notificationChannelRepo, notificationService)
	onlineSessionService := service.NewOnlineSessionService(ctx, authenticator)
	adminPortalService := service.NewAdminPortalService(ctx, menuRepo, roleRepo, userRepo, permissionRepo, planModuleRepo, tenantRepo)

	// 站内信
	internalMessageService := service.NewInternalMessageService(ctx, internalMessageRepo, internalMessageCategoryRepo, internalMessageRecipientRepo, userRepo)
	internalMessageService.RegisterSystemOutbox(systemRepo)
	internalMessageCategoryService := service.NewInternalMessageCategoryService(ctx, internalMessageCategoryRepo)
	internalMessageRecipientService := service.NewInternalMessageRecipientService(ctx, internalMessageRepo, internalMessageRecipientRepo)

	// 站内信 ⇄ 通知域接线（两条边互为依赖，只能装配期后贴）：
	//   NotificationService --Registry--> InternalMessageSender --> InternalMessageService（投递内核）
	//   InternalMessageService --Notifier--> NotificationService（缝的入口）
	// 注册放在 internalMessageService 之后是硬要求：Sender 持有服务对象本身，才能在
	// RegisterInternalMessagePublisher（SSE 启动时）之后读到活的 publisher 而不是构造期快照。
	channelRegistry.Register(service.NewInternalMessageSender(internalMessageService))
	internalMessageService.RegisterNotifier(notificationService)

	// 生产者独立装配，不依赖 worker 的构造或启动。
	if taskQueue != nil {
		internalMessageService.RegisterTaskEnqueuer(taskQueue)
		notificationService.RegisterProducerOnly(taskQueue)
	}

	dashboardService := service.NewDashboardService(ctx, dashboardRepo)

	// ── register:service ── 新模块服务在此行后注册(make register 工具锚点,勿删)
	notificationRuleService := service.NewNotificationRuleService(ctx, notificationRuleRepo, notificationChannelRepo, notificationService)
	accessKeyService := service.NewAccessKeyService(ctx, accessKeyRepo, authenticator, loginRateLimiter)
	configService := service.NewConfigService(ctx, configRepo)

	// ═══════════════════════ 五、传输层(internal/server) ═══════════════════════

	restInventory := routepolicy.NewHTTPRoutes()
	restMiddlewares := server.NewRestMiddleware(ctx, registry, accessTokenChecker, tenantAccessChecker, authz,
		apiAuditLogRepo, loginAuditLogRepo, operationAuditLogRepo, permissionAuditLogRepo, dataAccessAuditLogRepo, policyEvaluationLogRepo, licenseRepo)

	restServer, err := server.NewRestServer(ctx, restMiddlewares, restInventory,
		authenticationService, mfaService, loginPolicyService,
		adminPortalService,
		fileService, fileTransferService,
		dictTypeService, dictEntryService, languageService,
		userService, userProfileService, roleService, positionService, orgUnitService,
		menuService, apiService, permissionService, permissionGroupService,
		permissionAuditLogService, policyEvaluationLogService,
		loginAuditLogService, apiAuditLogService, operationAuditLogService, dataAccessAuditLogService,
		redisCacheMonitorService, serverMonitorService, notificationChannelService,
		notificationService, onlineSessionService, dashboardService,
		internalMessageService, internalMessageCategoryService, internalMessageRecipientService,
		// register:rest-arg ── 新模块服务实参在此行后追加(make register 工具锚点,勿删)
		notificationRuleService,
		accessKeyService,
		configService,
		server.AccountServices{AdminPortal: adminOverview, UserPortal: userOverview, License: service.NewMasterLicenseService(licenseUsecase), UserLicense: service.NewUserLicenseModeService(licenseRepo), Initial: initialPasswordService, Authentication: userAuthService, Account: userAccountService, Customers: customerService, Groups: groupService, DNSAccounts: dnsAccounts, RootDomains: rootDomains, DNSRecords: dnsRecords, DNSReconcile: dnsReconcile, LineGroups: lineGroups, PackageGroups: packageGroups, PackagePlans: packagePlans, PackageCatalog: packageCatalog, UpgradePacks: upgradePacks, TrafficPacks: trafficPacks, MarketingRules: marketingRules, Coupons: coupons, UserPackages: userPackages, MyUserPackages: myUserPackages, Sites: sites, MySites: mySites, Streams: streams, MyStreams: myStreams, Cc: cc, MyCc: myCc, Acl: acls, MyAcl: myAcls, Waf: wafs, MyWaf: myWafs, Certificates: certificates, MyCertificates: myCertificates, MyDNSAPIs: myDNSAPIs, CacheTasks: cacheTasks, MyCacheTasks: myCacheTasks, Bans: bans, MyBans: myBans, PackageUsage: packageUsage, MyPackageUsage: myPackageUsage, PackagePurchases: packagePurchases, MyPackagePurchases: myPackagePurchases, PackageChanges: packageChanges, MyPackageChanges: myPackageChanges, Finance: finance, Receivables: receivables, MyFinance: myFinance, L2Configs: l2Configs, L2Conditions: l2Conditions, MonitorPoint: monitorPoints, MonitorGroup: monitorGroups, MonitorPolicy: monitorPolicies, MonitorTarget: monitorTargets, MonitorSwitchLog: monitorSwitchLogs, MonitorSettings: monitorSettings, MonitorBandwidth: monitorBandwidth, Areas: areaService, Nodes: nodeService, NodeMonitor: nodeMonitorService, ConfigPublication: configPublishService, ScopedSettings: scopedSettingService, NodeUpgrades: nodeUpgradeService, InstallTokens: installService, Settings: settingService, Branding: brandingService, Registration: registrationService, System: systemServices},
	)
	if err != nil {
		rollback()
		return nil, nil, err
	}

	sseServer, err := server.NewSseServer(ctx, internalMessageService, accessTokenChecker, authz.Engine(), registry)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	if sseServer != nil {
		cleanups = append(cleanups, func() {
			if err := sseServer.Stop(ctx.Context()); err != nil {
				ctx.GetLogger().Error(ctx.Context(), "close SSE streams", "error", err)
			}
		})
	}
	if err := server.MountSSE(restServer, sseServer); err != nil {
		rollback()
		return nil, nil, err
	}
	if err := server.MountWebUI(restServer, assets.Web); err != nil {
		rollback()
		return nil, nil, err
	}
	var bridge *service.MessageEventSubscriber
	if sseServer != nil {
		bridge = service.NewMessageEventSubscriber(ctx, redisClient, sseServer.Server)
	}
	endpoints, err := restInventory.Endpoints()
	if err != nil {
		rollback()
		return nil, nil, err
	}
	if err := registry.ValidateRoutes(endpoints); err != nil {
		rollback()
		return nil, nil, err
	}
	masterHTTP, err := server.NewMasterHTTPServersWithMonitor(ctx, restServer.Handler, endpoints, agentService, monitorControl)
	if err != nil {
		rollback()
		return nil, nil, err
	}
	systemRepo.SetPortalDomains(masterHTTP.PortalDomains())
	apiService.RegisterRoutePolicy(registry)
	permissionService.RegisterRoutePolicy(registry)
	if err := service.BootstrapPermissions(ctx.Context(), roleService, apiService, permissionService, menuService, userService); err != nil {
		rollback()
		return nil, nil, err
	}
	if err := accountSecurityRepo.InitializeSeedAdminRole(ctx.Context()); err != nil {
		rollback()
		return nil, nil, err
	}
	if err := customerRepo.Initialize(ctx.Context()); err != nil {
		rollback()
		return nil, nil, err
	}
	service.ApplyLicenseGuard(licenseRepo,
		dnsAccounts, rootDomains, dnsRecords, dnsReconcile, lineGroups, l2Configs, l2Conditions, packageGroups, packagePlans, userPackages, sites, mySites, streams, myStreams, cc, myCc, acls, myAcls, wafs, myWafs, certificates, myCertificates, myDNSAPIs, cacheTasks, bans, myBans, myCacheTasks,
		monitorPoints, monitorGroups, monitorPolicies, monitorTargets, monitorSwitchLogs, monitorSettings, monitorBandwidth,
		notificationService,
		customerService,
		groupService,
		areaService,
		nodeService,
		configPublishService,
		scopedSettingService,
		installService,
		settingService,
		registrationService,
		loginPolicyService,
		userService,
		userProfileService,
		positionService,
		orgUnitService,
		roleService,
		menuService,
		apiService,
		permissionService,
		permissionGroupService,
		dictTypeService,
		dictEntryService,
		languageService,
		fileService,
		notificationChannelService,
		internalMessageService,
		internalMessageCategoryService,
		internalMessageRecipientService,
		notificationRuleService,
		accessKeyService,
		configService,
		systemServices.Tasks,
		systemServices.Announcements,
		systemServices.UserMessages,
		systemServices.Subscriptions,
	)
	licenseRepo.InstallWriteGuard()
	servers := []transport.Server{masterHTTP}
	if sseServer != nil {
		servers = append(servers, &sseLifecycle{streams: sseServer})
	}
	if bridge != nil {
		servers = append(servers, bridge)
	}
	if diagnosticServer != nil {
		servers = append(servers, diagnosticServer)
	}
	return bootstrap.NewApp(ctx, servers...), rollback, nil
}

// sseLifecycle 先关闭活动流，避免 REST Shutdown 等待流而阻塞清理；不注册虚构监听端点。 / Close streams during shutdown without advertising a separate listener endpoint.
type sseLifecycle struct{ streams *server.SSEServer }

func (*sseLifecycle) Start(context.Context) error      { return nil }
func (s *sseLifecycle) Stop(ctx context.Context) error { return s.streams.Stop(ctx) }
