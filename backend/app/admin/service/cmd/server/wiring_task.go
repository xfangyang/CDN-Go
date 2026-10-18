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
	"context"
)

// initTaskApp 不构造 HTTP、SSE、鉴权或默认数据播种。 / Tasks never construct portals, authentication, or seed services.
func initTaskApp(ctx *bootstrap.Context) (*kratos.App, func(), error) {
	initGlobalEncryptorFromEnv()
	infra, cleanup, err := newInfrastructure(ctx)
	if err != nil {
		return nil, nil, err
	}
	entClient := infra.ent
	userRole := data.NewUserRoleRepo(ctx, entClient)
	userOrg := data.NewUserOrgUnitRepo(ctx, entClient)
	userPosition := data.NewUserPositionRepo(ctx, entClient)
	membership := data.NewMembershipRepo(ctx, entClient, data.NewMembershipRoleRepo(ctx, entClient), data.NewMembershipPositionRepo(ctx, entClient), data.NewMembershipOrgUnitRepo(ctx, entClient))
	users := data.NewUserRepo(ctx, entClient, userRole, userOrg, userPosition, membership)
	messages := service.NewInternalMessageService(ctx, data.NewInternalMessageRepo(ctx, entClient), data.NewInternalMessageCategoryRepo(ctx, entClient), data.NewInternalMessageRecipientRepo(ctx, entClient), users)
	messages.RegisterInternalMessagePublisher(service.NewRedisMessagePublisher(ctx, infra.redis))
	channels := channel.NewRegistry()
	channelRepo := data.NewNotificationChannelRepo(ctx, entClient)
	customerRepo := data.NewCustomerRepo(ctx, entClient, nil, infra.secrets)
	systemRepo := data.NewSystemRepo(customerRepo)
	messages.RegisterSystemOutbox(systemRepo)
	channelRepo.SetSystemSMTP(customerRepo)
	channels.Register(channel.NewEmailSender(channelRepo))
	channels.Register(channel.NewWebhookSender(channelRepo))
	channels.Register(service.NewInternalMessageSender(messages))
	notifications := service.NewNotificationService(ctx, data.NewNotificationDeliveryRepo(ctx, entClient), data.NewNotificationRuleRepo(ctx, entClient), channels)
	messages.RegisterNotifier(notifications)
	systemTasks := service.NewSystemTaskService(ctx, data.NewAuditLogArchiveRepo(ctx, entClient), data.NewIdempotencyCleaner(entClient.Client()))
	deliveryRegistry := notification.NewRegistry()
	deliveryRegistry.Register("EMAIL", notification.NewEmail(customerRepo))
	systemDelivery := masterTask.NewSystemTasks(systemRepo, deliveryRegistry, func(ctx context.Context, job *biz.SystemNotificationJob) error {
		if job.Kind == "LEGACY_NOTIFICATION" {
			return notifications.DeliverSystemOutbox(ctx, job)
		}
		return messages.DeliverSystemOutbox(ctx, job)
	})
	mailTasks := masterTask.NewMailTasks(customerRepo)
	mailTasks.SystemDispatch = systemDelivery.Dispatch
	worker, err := server.NewAsynqServer(ctx, systemTasks, messages, notifications, mailTasks)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return bootstrap.NewApp(ctx, worker), cleanup, nil
}
