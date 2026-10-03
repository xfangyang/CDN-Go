package service

import (
	"cdn-go/pkg/listquery"
	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	"strings"
)

// 各保留列表显式声明可访问字段；新增列不会自动进入白名单。 / Each retained list explicitly declares fields; new columns are not automatically allowed.
var adminListPolicies = map[string]listquery.Policy{
	"AccessKey":                listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by status tenant_id name access_key expires_at last_used_at", "", "id:32 created_by:32 updated_by:32 deleted_by:32 tenant_id:32"),
	"Api":                      listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by status description module module_description business_module operation path method scope", "", "id:32 created_by:32 updated_by:32 deleted_by:32"),
	"ApiAuditLog":              listPolicy("id created_at tenant_id user_id username ip_address geo_location device_info referer app_version http_method path request_uri api_module api_operation api_description request_id trace_id span_id latency_ms success status_code reason request_header request_body response log_hash signature", "", "id:32 tenant_id:32 user_id:32 latency_ms:32 status_code:32"),
	"Config":                   listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by name key value value_type is_built_in", "", "id:32 created_by:32 updated_by:32 deleted_by:32"),
	"DataAccessAuditLog":       listPolicy("id created_at tenant_id user_id username ip_address geo_location device_info request_id trace_id data_source table_name data_id access_type sql_digest sql_text affected_rows latency_ms success sensitive_level data_masked masking_rules business_purpose data_category db_user log_hash signature", "", "id:32 tenant_id:32 user_id:32 affected_rows:32 latency_ms:32"),
	"DictEntry":                listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by sort_order is_enabled tenant_id entry_value numeric_value type_id", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 tenant_id:32 type_id:32"),
	"DictType":                 listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by is_enabled sort_order tenant_id type_code type_name", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 tenant_id:32"),
	"File":                     listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by remark tenant_id provider bucket_name file_directory file_guid save_file_name file_name extension size size_format link_url content_hash", "", "id:32 created_by:32 updated_by:32 deleted_by:32 tenant_id:32 size:64"),
	"InternalMessageCategory":  listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by is_enabled sort_order remark tenant_id name code icon_url", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 tenant_id:32"),
	"InternalMessage":          listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by tenant_id title content sender_id category_id status type", "", "id:32 created_by:32 updated_by:32 deleted_by:32 tenant_id:32 sender_id:32 category_id:32"),
	"InternalMessageRecipient": listPolicy("id created_at updated_at deleted_at tenant_id message_id recipient_user_id status received_at read_at", "title content", "id:32 tenant_id:32 message_id:32 recipient_user_id:32"),
	"Language":                 listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by sort_order is_enabled language_code language_name native_name is_default", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32"),
	"LoginAuditLog":            listPolicy("id created_at tenant_id user_id username ip_address geo_location session_id device_info request_id trace_id action_type status login_method failure_reason mfa_status risk_score risk_level risk_factors log_hash signature", "", "id:32 tenant_id:32 user_id:32 risk_score:32"),
	"LoginPolicy":              listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by tenant_id target_id value reason type method", "", "id:32 created_by:32 updated_by:32 deleted_by:32 tenant_id:32 target_id:32"),
	"Menu":                     listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by parent_id remark status type path redirect alias name component meta module", "", "id:32 created_by:32 updated_by:32 deleted_by:32 parent_id:32", "meta.title"),
	"NotificationChannel":      listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by remark status name type smtp_host smtp_port smtp_username smtp_from smtp_tls webhook_url webhook_sign_style webhook_payload_template", "", "id:32 created_by:32 updated_by:32 deleted_by:32 smtp_port:32"),
	"NotificationDelivery":     listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by event_type channel channel_id recipient_user_id related_id target status last_error request_id attempts sent_at", "", "id:32 created_by:32 updated_by:32 deleted_by:32 channel_id:32 recipient_user_id:32 related_id:32 attempts:32"),
	"NotificationRule":         listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by is_enabled remark event_type channel is_async", "", "id:32 created_by:32 updated_by:32 deleted_by:32"),
	"OperationAuditLog":        listPolicy("id created_at tenant_id user_id username resource_type resource_id action before_data after_data sensitive_level request_id trace_id success failure_reason ip_address geo_location device_info log_hash signature", "", "id:32 tenant_id:32 user_id:32"),
	"OrgUnit":                  listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by status sort_order tenant_id remark description parent_id path name code leader_id type business_scopes external_id is_legal_entity registration_number tax_id legal_entity_org_id address phone email timezone country latitude longitude start_at end_at contact_user_id permission_tags", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 tenant_id:32 parent_id:32 leader_id:32 legal_entity_org_id:32 contact_user_id:32"),
	"PermissionAuditLog":       listPolicy("id created_at tenant_id operator_id operator_name target_type target_id target_name action old_value new_value ip_address request_id reason log_hash signature", "", "id:32 tenant_id:32 operator_id:32"),
	"PermissionGroup":          listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by description status sort_order parent_id path name module", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 parent_id:32"),
	"Permission":               listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by status description name code group_id", "", "id:32 created_by:32 updated_by:32 deleted_by:32 group_id:32"),
	"PolicyEvaluationLog":      listPolicy("id created_at tenant_id user_id membership_id permission_id policy_id request_path request_method result effect_details scope_sql ip_address trace_id evaluation_context log_hash signature", "", "id:32 tenant_id:32 user_id:32 membership_id:32 permission_id:32 policy_id:32"),
	"Position":                 listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by sort_order remark tenant_id status name code org_unit_id reports_to_position_id description job_family job_grade level headcount is_key_position type start_at end_at", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 tenant_id:32 org_unit_id:32 reports_to_position_id:32 headcount:32"),
	"Role":                     listPolicy("id created_at updated_at deleted_at created_by updated_by deleted_by remark description sort_order tenant_id status name code is_protected type data_scope", "", "id:32 created_by:32 updated_by:32 deleted_by:32 sort_order:32 tenant_id:32"),
	"User":                     listPolicy("id created_by updated_by deleted_by created_at updated_at deleted_at remark tenant_id username nickname realname email mobile telephone avatar address region description gender last_login_at last_login_ip locked_until status", "role_id role_ids org_unit_id org_unit_ids position_id position_ids", "id:32 created_by:32 updated_by:32 deleted_by:32 tenant_id:32 role_id:32 role_ids:32 org_unit_id:32 org_unit_ids:32 position_id:32 position_ids:32"),
}

// 虚拟字段只参与筛选，不传入通用排序或 SELECT。 / Virtual fields participate only in filtering, never generic sorting or SELECT.
func listPolicy(columns, virtual, unsigned string, jsonFields ...string) listquery.Policy {
	fields := strings.Fields(columns)
	policy := listquery.Policy{FilterFields: append(append([]string(nil), fields...), strings.Fields(virtual)...), SortFields: fields, ProjectFields: fields, UnsignedFields: make(map[string]int), JSONFields: jsonFields}
	for _, field := range strings.Fields(unsigned) {
		name, bits, _ := strings.Cut(field, ":")
		if bits == "32" {
			policy.UnsignedFields[name] = 32
		} else {
			policy.UnsignedFields[name] = 64
		}
	}
	return policy
}

func prepareAdminList(req *paginationV1.PagingRequest, resource string) (*paginationV1.PagingRequest, error) {
	return listquery.Prepare(req, adminListPolicies[resource], listquery.Scope{Portal: "admin"})
}
