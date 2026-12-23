<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  buildMenuTree,
  buildPermissionGroupTree,
  fetchListMenus,
  fetchListPermissionGroups,
  PaginationQuery,
  statusList,
  useCreatePermission,
  useUpdatePermission,
} from '#/api';
import { deepClone, extractLeafIds } from '#/utils';
import { loadMenuTitles, withMenuTitles } from '#/utils/menu-title';

const { mutateAsync: createPermission } = useCreatePermission();
const { mutateAsync: updatePermission } = useUpdatePermission();

const data = ref();

// 保存菜单树的叶子 ID，避免提交目录 ID。
const menuTreeData = ref<any[]>([]);

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.permission.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.permission.moduleName') }),
);

// const isCreate = computed(() => data.value?.create);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,

  // 所有表单项共用，可单独在表单内覆盖

  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.permission.name'),
      rules: 'required',
      componentProps() {
        return {
          placeholder: $t('ui.placeholder.input'),
          allowClear: true,
        };
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.permission.code'),
      rules: 'required',
      componentProps() {
        return {
          placeholder: $t('ui.placeholder.input'),
          allowClear: true,
        };
      },
    },
    {
      component: 'ApiTreeSelect',
      fieldName: 'groupId',
      label: $t('page.permission.groupId'),
      componentProps: {
        placeholder: $t('ui.placeholder.select'),
        showSearch: true,
        treeDefaultExpandAll: true,
        numberToString: false,
        allowClear: true,
        childrenField: 'children',
        labelField: 'name',
        valueField: 'id',
        treeNodeFilterProp: 'label',
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        afterFetch: (data: any) => {
          return buildPermissionGroupTree(withMenuTitles(data));
        },
        api: async () => {
          const fieldValue = baseFormApi.form.values;
          await loadMenuTitles();
          const result = await fetchListPermissionGroups(
            new PaginationQuery({
              formValues: {
                parentId: fieldValue.groupId,
                status: 'ON',
              },
            }),
          );
          return result.items;
        },
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'status',
      defaultValue: 'ON',
      label: $t('ui.table.status'),
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap', // 如果选项过多，可以添加class来自动折叠
        options: statusList,
      },
    },
    {
      component: 'ApiTree',
      fieldName: 'menuIds',
      componentProps: {
        title: $t('page.permission.menuIds'),
        showSearch: true,
        treeDefaultExpandAll: false,
        loadingSlot: 'suffixIcon',
        childrenField: 'children',
        labelField: 'meta.title',
        valueField: 'id',
        resultField: 'items',
        api: async () => {
          return await fetchListMenus(
            new PaginationQuery({
              formValues: { status: 'ON' },
            }),
          );
        },
        afterFetch: (data: any) => {
          const tree = buildMenuTree(data.items);
          // 保存当前 treeData，供提交时用 extractLeafIds 做叶子交集过滤
          menuTreeData.value = tree;
          return tree;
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
    // 校验输入的数据
    const validate = await baseFormApi.validate();
    if (!validate.valid) {
      return;
    }

    setLoading(true);

    // 获取表单数据
    const values = await baseFormApi.getValues();

    // @ts-ignore JSON.stringify
    const finalValues = deepClone(values);

    // 接口绑定由路由登记表维护，表单不提交该字段。
    delete finalValues.apiIds;

    if (
      finalValues.menuIds !== null &&
      Array.isArray(finalValues.menuIds) &&
      finalValues.menuIds.length > 0
    ) {
      // 同上，剥离菜单目录父节点 ID
      finalValues.menuIds = extractLeafIds(values.menuIds, menuTreeData.value);
    }

    try {
      await (data.value?.create
        ? createPermission(finalValues)
        : updatePermission({ id: data.value.row.id, values: finalValues }));

      notification.success({
        message: data.value?.create
          ? $t('ui.notification.create_success')
          : $t('ui.notification.update_success'),
      });
    } catch {
      notification.error({
        message: data.value?.create
          ? $t('ui.notification.create_failed')
          : $t('ui.notification.update_failed'),
      });
    } finally {
      drawerApi.close();
      setLoading(false);
    }
  },

  onOpenChange(isOpen) {
    if (isOpen) {
      // 获取传入的数据
      data.value = drawerApi.getData<Record<string, any>>();

      // 为表单赋值
      baseFormApi.setValues(data.value?.row);

      setLoading(false);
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
      type="info"
      :message="$t('rolePolicy.bindings')"
      data-testid="permission-route-bindings-readonly"
    />
    <BaseForm />
  </Drawer>
</template>
