<script setup lang="ts">
import type { VbenFormSchema } from '#/adapter/form';
import type {
  CdnArea,
  CdnMonitorGroup,
  CdnMonitorPoint,
  CdnMonitorPolicy,
  CdnNode,
} from '#/api';

import { computed, ref, watch } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchCdnAreas,
  fetchCdnNode,
  fetchCdnNodes,
  fetchMonitorGroup,
  fetchMonitorGroups,
  fetchMonitorPoint,
  fetchMonitorPolicy,
  makeUpdateMask,
  monitorActions,
  monitorBooleanFormValue,
  monitorChangedFields,
  monitorProtocols,
  monitorResourceValues,
  monitorScopeName,
  monitorScopes,
  PaginationQuery,
  useCreateMonitorGroup,
  useCreateMonitorPoint,
  useCreateMonitorPolicy,
  useMasterLicense,
  useUpdateMonitorGroup,
  useUpdateMonitorPoint,
  useUpdateMonitorPolicy,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

type Kind = 'groups' | 'points' | 'policies';
type Row = Partial<CdnMonitorGroup & CdnMonitorPoint & CdnMonitorPolicy>;
const kind = ref<Kind>('points');
const original = ref<Row>();
const selected = ref<Row>();
const error = ref('');
const ready = ref(false);
let loadVersion = 0;
const access = useAccess();
const license = useMasterLicense();
const editable = computed(
  () =>
    access.hasAccessByCodes(['cdn:monitor:manage']) &&
    license.data.value?.runtime?.writable === true,
);
const createPoint = useCreateMonitorPoint();
const updatePoint = useUpdateMonitorPoint();
const createGroup = useCreateMonitorGroup();
const updateGroup = useUpdateMonitorGroup();
const createPolicy = useCreateMonitorPolicy();
const updatePolicy = useUpdateMonitorPolicy();
const saving = computed(
  () =>
    createPoint.isPending.value ||
    updatePoint.isPending.value ||
    createGroup.isPending.value ||
    updateGroup.isPending.value ||
    createPolicy.isPending.value ||
    updatePolicy.isPending.value,
);
let previousNode: string | undefined;
const [Form, form] = useVbenForm({
  commonConfig: { disabled: true },
  showDefaultActions: false,
  handleValuesChange(values) {
    if (
      kind.value === 'policies' &&
      previousNode !== undefined &&
      previousNode !== values.nodeId &&
      form.isMounted
    )
      void form.setFieldValue('nodeIpId', undefined);
    previousNode = values.nodeId;
  },
  schema: [],
});
watch(
  [editable, ready, saving],
  ([canEdit, loaded, pending]) =>
    form.setState({
      commonConfig: { disabled: !canEdit || !loaded || pending },
    }),
  { immediate: true },
);
function field(
  name: string,
  component: VbenFormSchema['component'] = 'Input',
  required = false,
  props: Record<string, unknown> = {},
): VbenFormSchema {
  return {
    fieldName: name,
    component,
    label: $t(`monitor.fields.${name}`),
    ...(required
      ? {
          rules:
            component === 'Select' || component === 'ApiSelect'
              ? 'selectRequired'
              : 'required',
        }
      : {}),
    componentProps: {
      class: 'w-full',
      'data-testid': `monitor-field-${name}`,
      ...props,
    },
  };
}
function integer(name: string, max = 4_294_967_295) {
  return field(name, 'InputNumber', true, { min: 1, max, precision: 0 });
}
function groups(): VbenFormSchema {
  return field('groupIds', 'ApiSelect', false, {
    mode: 'multiple',
    api: () => fetchMonitorGroups(new PaginationQuery({ orderBy: ['id'] })),
    afterFetch: (r: { items?: CdnMonitorGroup[] }) =>
      (r.items || []).map((x) => ({
        label: `${x.name} (${x.id})`,
        value: x.id,
      })),
  });
}
function schema(): VbenFormSchema[] {
  const name = field('name', 'Input', true, { maxlength: 128 });
  const enabled = field('enabled', 'Select', true, {
    options: [
      { value: 'ENABLED', label: $t('monitor.enabled') },
      { value: 'DISABLED', label: $t('monitor.disabled') },
    ],
  });
  if (kind.value === 'groups')
    return [
      name,
      integer('minimumValidPoints'),
      field('failureRatio', 'InputNumber', true, {
        min: 0,
        max: 1,
        step: 0.05,
      }),
    ];
  if (kind.value === 'points')
    return [
      name,
      field('regionLabel', 'Input', false, { maxlength: 128 }),
      enabled,
      groups(),
      integer('heartbeatIntervalSeconds', 60),
      integer('pollIntervalSeconds', 3600),
      integer('requestTimeoutMs', 300_000),
      integer('concurrency', 128),
    ];
  const area = field('areaId', 'ApiSelect', true, {
    api: () => fetchCdnAreas(new PaginationQuery({ orderBy: ['id'] })),
    afterFetch: (r: { items?: CdnArea[] }) =>
      (r.items || []).map((x) => ({
        label: `${x.name} (${x.id})`,
        value: x.id,
      })),
  });
  area.dependencies = {
    triggerFields: ['scope'],
    if: (values) => values.scope === 'AREA',
  };
  const node = field('nodeId', 'ApiSelect', true, {
    api: () => fetchCdnNodes(new PaginationQuery({ orderBy: ['id'] })),
    afterFetch: (r: { items?: CdnNode[] }) =>
      (r.items || []).map((x) => ({
        label: `${x.name} (${x.id})`,
        value: x.id,
      })),
  });
  node.dependencies = {
    triggerFields: ['scope'],
    if: (values) => ['IP', 'NODE'].includes(values.scope),
  };
  const ip = field('nodeIpId', 'ApiSelect', true);
  ip.dependencies = {
    triggerFields: ['scope', 'nodeId'],
    if: (values) => values.scope === 'IP',
    componentProps: (values) => ({
      params: { nodeId: values.nodeId },
      api: () =>
        values.nodeId
          ? fetchCdnNode(String(values.nodeId))
          : Promise.resolve({}),
      afterFetch: (r: Partial<CdnNode>) =>
        r.id
          ? [
              { label: `${$t('monitor.mainIp')} (${r.mainIp})`, value: '0' },
              ...(r.additionalIps || []).map((x) => ({
                label: `${x.ip} (${x.id})`,
                value: x.id,
              })),
            ]
          : [],
    }),
  };
  const port = field('port', 'InputNumber', true, {
    min: 1,
    max: 65_535,
    precision: 0,
  });
  port.dependencies = {
    triggerFields: ['protocol'],
    if: (values) => values.protocol !== 'PING',
  };
  const http = (item: VbenFormSchema) => {
    item.dependencies = {
      triggerFields: ['protocol'],
      if: (values) => ['HTTP', 'HTTPS'].includes(values.protocol),
    };
    return item;
  };
  return [
    name,
    field('scope', 'Select', true, {
      options: monitorScopes.map((value) => ({
        value,
        label: monitorScopeName(value),
      })),
    }),
    area,
    node,
    ip,
    enabled,
    field('protocol', 'Select', true, {
      options: monitorProtocols.map((value) => ({ value, label: value })),
    }),
    port,
    http(field('path', 'Input', true, { maxlength: 2048 })),
    http(field('host', 'Input', false, { maxlength: 253 })),
    http(
      field('expectedStatus', 'InputNumber', true, {
        min: 100,
        max: 599,
        precision: 0,
      }),
    ),
    integer('timeoutMs'),
    integer('intervalSeconds'),
    integer('consecutiveThreshold'),
    field('action', 'Select', true, {
      options: monitorActions.map((value) => ({
        value,
        label: $t(`monitor.actions.${value}`),
      })),
    }),
    groups(),
  ];
}
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    loadVersion++;
    ready.value = false;
    if (open) {
      const value = drawer.getData<{ kind: Kind; row?: Row }>();
      kind.value = value.kind;
      selected.value = value.row;
      void load();
    } else {
      original.value = undefined;
      previousNode = undefined;
    }
  },
});
async function load() {
  const current = ++loadVersion;
  ready.value = false;
  drawer.setState({ loading: true, showConfirmButton: false });
  error.value = '';
  try {
    await form.resetForm();
    const id = selected.value?.id;
    let row: Row | undefined;
    if (id) {
      if (kind.value === 'points') row = await fetchMonitorPoint(id);
      else if (kind.value === 'groups') row = await fetchMonitorGroup(id);
      else row = await fetchMonitorPolicy(id);
    }
    if (current !== loadVersion) return;
    original.value = row;
    previousNode = original.value?.nodeId;
    form.setState({ schema: schema() });
    await form.setValues(
      original.value
        ? {
            ...original.value,
            enabled: monitorBooleanFormValue(original.value.enabled),
          }
        : {},
    );
    ready.value = true;
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === loadVersion) error.value = $t('monitor.failed');
  } finally {
    if (current === loadVersion) drawer.setState({ loading: false });
  }
}
async function save() {
  if (!editable.value || !ready.value) return;
  const validation = await form.validate();
  if (!validation.valid) return;
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const values = monitorResourceValues(kind.value, await form.getValues());
    const patch = monitorChangedFields(
      original.value as Record<string, unknown> | undefined,
      values,
    );
    if (original.value?.id && original.value.revision) {
      if (Object.keys(patch).length > 0) {
        const base = {
          id: original.value.id,
          revision: original.value.revision,
          updateMask: makeUpdateMask(Object.keys(patch), false),
        };
        if (kind.value === 'points')
          await updatePoint.mutateAsync({
            ...base,
            data: patch as CdnMonitorPoint,
          });
        else if (kind.value === 'groups')
          await updateGroup.mutateAsync({
            ...base,
            data: patch as CdnMonitorGroup,
          });
        else
          await updatePolicy.mutateAsync({
            ...base,
            data: patch as CdnMonitorPolicy,
          });
      }
    } else if (kind.value === 'points') await createPoint.mutateAsync(values);
    else if (kind.value === 'groups') await createGroup.mutateAsync(values);
    else await createPolicy.mutateAsync(values);
    notification.success({ message: $t('monitor.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('monitor.failed');
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    :title="$t(selected ? 'monitor.edit' : 'monitor.create')"
    :confirm-text="$t('monitor.save')"
    class="w-[720px]"
  >
    <a-alert
      type="warning"
      :message="$t('monitor.configWarning')"
      class="mb-4"
    />
    <a-alert
      v-if="error"
      type="error"
      :message="error"
      data-testid="monitor-edit-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('monitor.retry') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="kind === 'policies'"
      type="info"
      :message="$t('monitor.probeHint')"
      class="mb-4"
    />
    <Form />
    <template #footer>
      <a-button @click="drawer.close()">{{ $t('ui.button.cancel') }}</a-button>
      <a-popconfirm
        v-if="editable && ready"
        :title="$t('monitor.disableConfirm')"
        :ok-text="$t('ui.button.ok')"
        :cancel-text="$t('ui.button.cancel')"
        @confirm="save"
      >
        <a-button type="primary" data-testid="monitor-save" :disabled="saving">
          {{ $t('monitor.save') }}
        </a-button>
      </a-popconfirm>
    </template>
  </Drawer>
</template>
