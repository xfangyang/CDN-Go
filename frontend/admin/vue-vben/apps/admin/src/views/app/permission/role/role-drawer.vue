<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { type permissionservicev1_PermissionGroup as PermissionGroup } from '#/api';
import {
  buildPermissionTree,
  fetchListPermissionGroups,
  fetchListPermissions,
  fetchRole,
  PaginationQuery,
  statusList,
  useCreateRole,
  useUpdateRole,
} from '#/api';
import { deepClone, filterNumbers } from '#/utils';
import { loadMenuTitles, withMenuTitles } from '#/utils/menu-title';
import { safeCdnRequestError } from '#/utils/request-error';

import { changedRoleValues, isFixedRole, roleFormValues } from './role-form';

const { mutateAsync: createRole } = useCreateRole();
const { mutateAsync: updateRole } = useUpdateRole();

const data = ref();
const groups = ref<PermissionGroup[]>([]);
const ready = ref(false);
const error = ref('');
const policyReadOnly = computed(
  () => !data.value?.create && isFixedRole(data.value?.row?.code),
);

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.role.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.role.moduleName') }),
);
// const isCreate = computed(() => data.value?.create);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  // 所有表单项共用，可单独在表单内覆盖
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.role.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      rules: 'required',
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.role.code'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      rules: 'required',
    },
    {
      component: 'InputNumber',
      fieldName: 'sortOrder',
      defaultValue: 1,
      label: $t('ui.table.sortOrder'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      rules: 'required',
    },
    {
      component: 'RadioGroup',
      fieldName: 'status',
      label: $t('ui.table.status'),
      defaultValue: 'ON',
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap', // 如果选项过多，可以添加class来自动折叠
        options: statusList,
      },
    },
    {
      component: 'Textarea',
      fieldName: 'description',
      label: $t('ui.table.description'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'ApiTree',
      fieldName: 'permissions',
      componentProps: {
        title: $t('page.role.permissions'),
        showSearch: true,
        treeDefaultExpandAll: false,
        loadingSlot: 'suffixIcon',
        childrenField: 'children',
        labelField: 'title',
        valueField: 'key',
        resultField: 'items',
        api: async () => {
          const groupData = await fetchListPermissionGroups(
            new PaginationQuery({
              formValues: { status: 'ON' },
            }),
          );
          await loadMenuTitles();
          groups.value = withMenuTitles(groupData.items ?? []);

          return await fetchListPermissions(
            new PaginationQuery({
              formValues: { status: 'ON' },
            }),
          );
        },
        afterFetch: (data: any) => {
          return buildPermissionTree(
            groups.value,
            withMenuTitles(data.items ?? []),
          );
        },
      },
    },
  ],
});

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },

  async onConfirm() {
    if (!ready.value) return;
    // 校验输入的数据
    const validate = await baseFormApi.validate();
    if (!validate.valid) {
      return;
    }

    setLoading(true);

    // 获取表单数据
    const values = await baseFormApi.getValues();
    // @ts-ignore JSON.stringify
    let finalValues = roleFormValues(deepClone(values), policyReadOnly.value);

    if (
      finalValues.permissions !== null &&
      Array.isArray(finalValues.permissions) &&
      finalValues.permissions.length > 0
    ) {
      finalValues.permissions = filterNumbers(values.permissions);
    }

    if (!data.value?.create) {
      finalValues = changedRoleValues(
        finalValues,
        roleFormValues(data.value.row, policyReadOnly.value),
      );
    }

    try {
      await (data.value?.create
        ? createRole(finalValues)
        : updateRole({ id: data.value.row.id, values: finalValues }));

      notification.success({
        message: data.value?.create
          ? $t('ui.notification.create_success')
          : $t('ui.notification.update_success'),
      });
      drawerApi.close();
    } catch (error_) {
      console.error(safeCdnRequestError(error_));
      error.value =
        error_ instanceof Error ? error_.message : $t('rolePolicy.failed');
      notification.error({
        message: data.value?.create
          ? $t('ui.notification.create_failed')
          : $t('ui.notification.update_failed'),
      });
    } finally {
      setLoading(false);
    }
  },

  async onOpenChange(isOpen) {
    if (isOpen) {
      // 获取传入的数据
      data.value = drawerApi.getData<Record<string, any>>();
      ready.value = false;
      error.value = '';
      setLoading(true);
      try {
        await baseFormApi.resetForm();
        if (!data.value.create)
          data.value.row = await fetchRole(data.value.row.id);
        await baseFormApi.updateSchema([
          {
            fieldName: 'code',
            componentProps: { disabled: policyReadOnly.value },
          },
          {
            fieldName: 'status',
            componentProps: { disabled: policyReadOnly.value },
          },
          {
            fieldName: 'permissions',
            componentProps: {
              disabled: policyReadOnly.value,
              toolbar: !policyReadOnly.value,
            },
          },
        ]);
        await baseFormApi.setValues(roleFormValues(data.value?.row ?? {}));
        ready.value = true;
      } catch (error_) {
        console.error(safeCdnRequestError(error_));
        error.value = $t('rolePolicy.failed');
      } finally {
        setLoading(false);
      }
    }
  },
});

function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer :title="getTitle">
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="role-form-error"
    />
    <a-alert
      v-if="policyReadOnly"
      type="info"
      :message="$t('rolePolicy.readOnly')"
      data-testid="role-policy-readonly"
    />
    <a-alert
      v-if="!ready && !error"
      type="info"
      :message="$t('rolePolicy.loading')"
      data-testid="role-form-loading"
    />
    <BaseForm v-show="ready" />
  </Drawer>
</template>
