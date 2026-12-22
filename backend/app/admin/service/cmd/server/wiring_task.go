package main

import (
	"github.com/go-kratos/kratos/v2"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/channel"
	"cdn-go/app/admin/service/internal/notification"
	"cdn-go/app/admin/service/internal/server"
	"cdn-go/app/admin/service/internal/service"
	masterTask "cdn-go/app/admin/service/internal/task"
	"cdn-go/pkg/esfirewall"
	"cdn-go/pkg/esx"
	"context"
)

// initTaskApp 不构造 HTTP、SSE、鉴权或默认数据播种。 / Tasks never construct portals, authentication, or seed services.
func initTaskApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	infra, cleanup, err := newInfrastructure(ctx)
	if err != nil {
		return nil, nil, err
	}
	entClient := infra.ent
	licenseRepo, licenseUsecase, closeLicense, err := newMasterLicense(ctx, infra)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	closeInfra := cleanup
	cleanup = func() { closeLicense(); closeInfra() }
	userRole := data.NewUserRoleRepo(ctx, entClient)
	userOrg := data.NewUserOrgUnitRepo(ctx, entClient)
	userPosition := data.NewUserPositionRepo(ctx, entClient)
	membership := data.NewMembershipRepo(ctx, entClient, data.NewMembershipRoleRepo(ctx, entClient), data.NewMembershipPositionRepo(ctx, entClient), data.NewMembershipOrgUnitRepo(ctx, entClient))
	users := data.NewUserRepo(ctx, entClient, userRole, userOrg, userPosition, membership)
	messages := service.NewInternalMessageService(ctx, data.NewInternalMessageRepo(ctx, entClient), data.NewInternalMessageCategoryRepo(ctx, entClient), data.NewInternalMessageRecipientRepo(ctx, entClient), users)
	messages.RegisterInternalMessagePublisher(service.NewRedisMessagePublisher(ctx, infra.redis))
	channels := channel.NewRegistry()
	channelRepo := data.NewNotificationChannelRepo(ctx, entClient, infra.secrets)
	customerRepo := data.NewCustomerRepo(ctx, entClient, nil, infra.secrets)
	customerRepo.License = licenseRepo
	systemRepo := data.NewSystemRepo(customerRepo)
	messages.RegisterSystemOutbox(systemRepo)
	channelRepo.SetSystemSMTP(customerRepo)
	channels.Register(channel.NewEmailSender(channelRepo))
	channels.Register(channel.NewWebhookSender(channelRepo))
	channels.Register(service.NewInternalMessageSender(messages))
	notifications := service.NewNotificationService(ctx, data.NewNotificationDeliveryRepo(ctx, entClient), data.NewNotificationRuleRepo(ctx, entClient), channels)
	notifications.License = licenseRepo
	messages.RegisterNotifier(notifications)
	systemTasks := service.NewSystemTaskService(ctx, data.NewAuditLogArchiveRepo(ctx, entClient), data.NewIdempotencyCleaner(entClient.Client()))
	deliveryRegistry := notification.NewRegistry()
	deliveryRegistry.Register("EMAIL", notification.NewEmail(customerRepo))
	nodes := data.NewNodeRepo(entClient.Client(), ctx.GetConfig().GetData().GetDatabase().GetDriver(), licenseRepo)
	dnsRepo, dnsReferences := configuredDNS(nodes, systemRepo, infra.secrets)
	systemRepo.Arrears = data.NewArrearsProjection(nodes, dnsRepo.PackageDNS)
	monitorRepo, err := configuredMonitor(ctx, nodes, systemRepo, dnsReferences)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	monitorRepo.DeliverNotice = func(runCtx context.Context, intent data.MonitorNoticePayload) error {
		return deliveryRegistry.Send(runCtx, biz.NotificationSnapshot{Channel: intent.Channel, Target: intent.Target, Title: intent.Title, Content: intent.Content})
	}

	configs, err := configuredNodeConfigRepo(nodes, systemRepo, dnsRepo.PackageDNS, data.NewCertificateRepo(dnsRepo.PackageDNS), infra.secrets)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	configBuild := &biz.ConfigBuild{Repository: configs, Wakeup: &data.AgentWakeup{Client: infra.redis}}
	runner, err := service.NewTaskRunner(systemRepo, deliveryRegistry, messages, notifications, configBuild)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = runner.Registry.Register(biz.PackageDNSJob, dnsRepo.PackageDNS.ExecuteDNS); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = runner.Registry.Register(biz.PackageSwitchJob, dnsRepo.PackageDNS.ExecutePackageSwitch); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = runner.Registry.Register(biz.DNSRecordTaskType, dnsRepo.Execute); err != nil {
		cleanup()
		return nil, nil, err
	}
	acme := data.NewCertificateACME(data.NewCertificateRepo(dnsRepo.PackageDNS), systemRepo,
		&data.NodeTaskRepo{Agents: data.NewNodeAgentRepo(nodes, infra.secrets, nil), System: systemRepo, Wakeup: &data.AgentWakeup{Client: infra.redis}})
	if err = runner.Registry.Register(biz.CertificateIssueTask, acme.ExecuteIssue); err != nil {
		cleanup()
		return nil, nil, err
	}
	esClient, err := esx.FromEnvironment()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	closePrevious := cleanup
	cleanup = func() { esClient.Close(); closePrevious() }
	metrics := &data.NodeMetricRepo{System: systemRepo, Writer: esClient}
	searchStore := data.NewESMaintenance(systemRepo, esClient)
	monitorRepo.Writer = esClient
	if err = runner.Registry.Register(biz.MonitorConvergeTask, monitorRepo.ExecuteConvergence); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = runner.Registry.Register(biz.MonitorProjectionTask, monitorRepo.ExecuteProjection); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = runner.Registry.Register(biz.MonitorNoticeTask, monitorRepo.ExecuteNotice); err != nil {
		cleanup()
		return nil, nil, err
	}

	if err = runner.Registry.Register(biz.TelemetryTask, metrics.Execute); err != nil {
		cleanup()
		return nil, nil, err
	}
	nodeKeys := data.NewNodeESKeyRepo(nodes, infra.secrets, esClient)
	lifecycle := data.NewNodeLifecycleRepo(nodes, configs, systemRepo, nodeKeys)
	lifecycle.References = dnsReferences
	firewall := data.NewNodeESFirewallRepo(nodes, systemRepo, esfirewall.FromEnvironment())
	lifecycle.Firewall = firewall
	if err = runner.Registry.Register(biz.NodeLifecycleTask, lifecycle.Execute); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err = runner.Registry.Register(biz.ESFirewallTask, firewall.Execute); err != nil {
		cleanup()
		return nil, nil, err
	}
	nodeCatalog, _, err := configuredNodeArtifacts()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	upgrades := data.NewNodeUpgradeRepo(nodes, systemRepo, nodeCatalog)
	if err = runner.Registry.Register(biz.NodeUpgradeTask, upgrades.Execute); err != nil {
		cleanup()
		return nil, nil, err
	}
	mailTasks := masterTask.NewMailTasks(customerRepo)
	mailTasks.License = &masterTask.LicenseTasks{Usecase: licenseUsecase, Report: func(err error) { ctx.NewLoggerHelper("task/license").Errorf(ctx.Context(), "license check: %v", err) }}
	dispatch := func(runCtx context.Context, kind string, payload *struct{}) error {
		if e := monitorRepo.Sweep(runCtx); e != nil {
			return e
		}
		if e := upgrades.Reconcile(runCtx); e != nil && !biz.IsLicenseReadOnly(e) {
			return e
		}
		if _, e := systemRepo.RecoverCancelledNodeTasks(runCtx, systemRepo.Now()); e != nil {
			return e
		}
		if e := firewall.Merge(runCtx); e != nil && !biz.IsLicenseReadOnly(e) {
			return e
		}
		if e := configs.Merge(runCtx); e != nil && !biz.IsLicenseReadOnly(e) {
			return e
		}
		// R-CERT-05/06: renewals, CANDIDATE rollout and expiry notices.
		if e := acme.Sweep(runCtx); e != nil && !biz.IsLicenseReadOnly(e) {
			return e
		}
		// M8-01: log fields and retention. An unreachable search store must not hold up other tasks.
		if e := searchStore.Run(runCtx); e != nil {
			ctx.NewLoggerHelper("task/search").Errorf(ctx.Context(), "search store maintenance: %v", e)
		}
		return runner.Dispatch(runCtx, kind, payload)
	}
	mailTasks.PackageExpiry = masterTask.NewPackageExpiryTask(dnsRepo.PackageDNS)
	mailTasks.PackageUsage = masterTask.NewPackageUsageTask(dnsRepo.PackageDNS)
	mailTasks.WafSync = masterTask.NewWafSyncTask(data.NewWafRepo(nodes))
	mailTasks.Arrears = masterTask.NewArrearsTask(systemRepo.Arrears)
	logDownloads := data.NewLogRepo(customerRepo, data.LogDownloadDir(ctx))
	if esClient != nil {
		logDownloads.Store = esClient
	}
	mailTasks.LogDownload = masterTask.NewLogDownloadTask(logDownloads)
	mailTasks.SystemDispatch = dispatch
	mailTasks.UnifiedDispatch = dispatch
	worker, err := server.NewAsynqServer(ctx, systemTasks, messages, notifications, mailTasks)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	service.ApplyLicenseGuard(licenseRepo, messages, notifications)
	licenseRepo.InstallWriteGuard()
	return bootstrap.NewApp(ctx, worker), cleanup, nil
}
