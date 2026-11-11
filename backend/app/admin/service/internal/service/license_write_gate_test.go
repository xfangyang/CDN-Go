package service

import (
	authenticationV1 "cdn-go/api/gen/go/authentication/service/v1"
	identityV1 "cdn-go/api/gen/go/identity/service/v1"
	"cdn-go/app/admin/service/internal/biz"
	"cdn-go/app/admin/service/internal/data"
	"cdn-go/app/admin/service/internal/data/enttest"
	"cdn-go/pkg/middleware/auth"
	"context"
	"github.com/stretchr/testify/require"
	"reflect"
	"testing"
)

// R-LIC-05 / U-022: direct service calls preserve the narrowly scoped self-password recovery exception.
func TestM206SelfPasswordRecoveryWithoutHTTP_R_LIC_05(t *testing.T) {
	for _, portal := range []string{"admin", "user"} {
		t.Run(portal, func(t *testing.T) {
			env := newUserProfileServiceForTest(t)
			ctx := enttest.NewSystemViewerCtx(t.Context())
			const uid = 4242
			seedProfileUserCredential(t, env.entClient, ctx, uid, "test-only-license-password", "TestOnly-Old@1234")
			c := env.entClient.Client()
			require.NoError(t, c.LicenseRuntime.Create().SetID(1).SetDeploymentID("12345678-1234-4234-8234-123456789abc").SetCredentialCiphertext("TEST ONLY unused").Exec(ctx))
			license := data.NewLicenseRuntimeRepo(c, nil, nil, nil, "sqlite3", "https://test-only.invalid")
			license.InstallWriteGuard()
			require.True(t, biz.IsLicenseReadOnly(license.CheckWrite(ctx)))
			username := "test-only-license-password"
			actor := auth.NewContext(ctx, &authenticationV1.UserTokenPayload{UserId: uid, Username: &username})
			request := &identityV1.ChangePasswordRequest{OldPassword: profileEncCredential(t, "TestOnly-Old@1234"), NewPassword: profileEncCredential(t, "TestOnly-New@5678")}
			var err error
			if portal == "admin" {
				_, err = env.svc.ChangePassword(actor, request)
			} else {
				svc := NewUserAccountService(env.stub, env.svc.userCredentialRepo, env.svc.authenticator, nil)
				_, err = svc.ChangePassword(actor, request)
			}
			require.NoError(t, err)
			hash, _ := profileRowCredentialHash(t, env.entClient, ctx)
			valid, err := data.NewPasswordCrypto().Verify("TestOnly-New@5678", hash)
			require.NoError(t, err)
			require.True(t, valid)
			require.True(t, biz.IsLicenseReadOnly(c.UserGroup.Create().SetName("TEST ONLY still denied").Exec(ctx)))
		})
	}
}

type m206Deny struct{}

func (m206Deny) CheckWrite(context.Context) error { return biz.LicenseDenied() }

// R-LIC-05: representative direct calls cannot bypass the HTTP gate or perform effects before rejection.
func TestM206DirectServiceWrites_R_LIC_05(t *testing.T) {
	files := &FileTransferService{License: m206Deny{}}
	_, uploadErr := files.UploadFile(t.Context(), nil)
	require.True(t, biz.IsLicenseReadOnly(uploadErr))
	for _, row := range []struct {
		service interface{ SetLicenseGuard(biz.LicenseChecker) }
		methods []string
	}{
		{&ScopedSettingService{}, []string{"Update"}},
		{&L2ConfigService{}, []string{"Create", "Update", "Delete", "SaveMembers"}},
		{&L2ConditionService{}, []string{"Create", "Update", "Delete"}},
		{&PackageGroupService{}, []string{"Create", "Update", "Delete"}},
		{&UserPackageService{}, []string{"Enable", "Disable", "Sync"}},
		{&PackagePlanService{}, []string{"Create", "Update", "Enable", "Disable", "GrantAssignment", "RevokeAssignment"}},
		{&MarketingRuleService{}, []string{"Create", "Update", "Enable", "Disable"}},
		{&CouponService{}, []string{"Create", "Update", "Enable", "Disable"}},
		{&RoleService{}, []string{"Create", "Update", "Delete"}},
		{&PermissionService{}, []string{"Create", "Update", "Delete", "SyncPermissions"}},
		{&ApiService{}, []string{"Create", "Update", "Delete", "SyncApis"}},
		{&UserService{}, []string{"Create", "Update", "Delete", "EditUserPassword"}},
		{&CustomerService{}, []string{"Create", "Update"}},
		{&UserGroupService{}, []string{"Create", "Update", "Delete", "SetDefault"}},
		{&CDNSettingService{}, []string{"UpdateMail", "UpdateRegistration", "UpdateSection", "TestMail"}},
		{&CdnAnnouncementService{}, []string{"Create", "Update"}},
		{&UserMessageService{}, []string{"MarkRead", "MarkAllRead"}},
		{&UserSubscriptionService{}, []string{"Update"}},
		{&CdnSystemTaskService{}, []string{"Cancel"}},
		{&UserRegistrationService{}, []string{"Register", "SendRegistrationCode", "SendBindingCode", "BindEmail"}},
		{&AccessKeyService{}, []string{"Create", "Update", "Delete", "ResetSecret"}},
		{&ConfigService{}, []string{"Create", "Update", "Delete"}},
		{&DictTypeService{}, []string{"Create", "Update", "Delete"}},
		{&DictEntryService{}, []string{"Create", "Update", "Delete"}},
		{&LanguageService{}, []string{"Create", "Update", "Delete"}},
		{&MenuService{}, []string{"Create", "Update", "Delete", "SyncMenus"}},
		{&OrgUnitService{}, []string{"Create", "Update", "Delete"}},
		{&PositionService{}, []string{"Create", "Update", "Delete"}},
		{&NotificationChannelService{}, []string{"CreateNotificationChannel", "UpdateNotificationChannel", "DeleteNotificationChannel", "SendTestEmail"}},
		{&NotificationRuleService{}, []string{"CreateNotificationRule", "UpdateNotificationRule", "DeleteNotificationRule", "TestDispatchNotification"}},
		{&NotificationService{}, []string{"SendDirect"}},
		{&InternalMessageService{}, []string{"SendMessage", "UpdateMessage", "DeleteMessage", "RevokeMessage"}},
		{&UserProfileService{}, []string{"UpdateUser", "UploadAvatar", "DeleteAvatar"}},
	} {
		ApplyLicenseGuard(m206Deny{}, row.service)
		for _, method := range row.methods {
			t.Run(reflect.TypeOf(row.service).Elem().Name()+"/"+method, func(t *testing.T) {
				call := reflect.ValueOf(row.service).MethodByName(method)
				require.True(t, call.IsValid())
				results := call.Call([]reflect.Value{reflect.ValueOf(t.Context()), reflect.Zero(call.Type().In(1))})
				err, ok := results[len(results)-1].Interface().(error)
				require.True(t, ok)
				require.True(t, biz.IsLicenseReadOnly(err), err)
			})
		}
	}
}
