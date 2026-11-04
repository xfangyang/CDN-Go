<script setup lang="ts">
import type { CdnL2Condition, L2ConditionNode } from '#/api';

import { computed, ref } from 'vue';

import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  changedCdnFields,
  fetchCdnAreas,
  fetchL2Condition,
  PaginationQuery,
  parseL2Expression,
  serializeL2Expression,
  useCreateL2Condition,
  useUpdateL2Condition,
} from '#/api';
import { $t } from '#/locales';
import { safeCdnRequestError } from '#/utils/request-error';

import ConditionBuilder from './condition-builder.vue';

const original = ref<CdnL2Condition>();
const selected = ref<CdnL2Condition>();
const match = ref<L2ConditionNode>({ is_overseas: true });
const areas = ref<{ label: string; value: string }[]>([]);
const error = ref('');
const loaded = ref(false);
let epoch = 0;
const access = useAccess();
const readonly = computed(
  () =>
    !!original.value?.builtin || !access.hasAccessByCodes(['cdn:l2:manage']),
);
const create = useCreateL2Condition();
const update = useUpdateL2Condition();
const [Form, form] = useVbenForm({ showDefaultActions: false, schema: [] });
const [Drawer, drawer] = useVbenDrawer({
  onConfirm: save,
  onOpenChange(open) {
    epoch++;
    if (open) {
      selected.value = drawer.getData<{ row?: CdnL2Condition }>().row;
      void load();
    } else {
      original.value = undefined;
      loaded.value = false;
    }
  },
});
async function load() {
  const current = ++epoch;
  error.value = '';
  loaded.value = false;
  drawer.setState({ loading: true, showConfirmButton: false });
  try {
    const [row, response] = await Promise.all([
      selected.value?.id ? fetchL2Condition(selected.value.id) : undefined,
      fetchCdnAreas(new PaginationQuery({ orderBy: ['sort', 'id'] })),
    ]);
    if (current !== epoch) return;
    original.value = row;
    match.value = row
      ? parseL2Expression(row.expressionJson || '').match
      : { is_overseas: true };
    areas.value = (response.items || []).map((area) => ({
      value: area.id!,
      label: `${area.name} (${area.id})`,
    }));
    await form.resetForm();
    form.setState({
      schema: [
        {
          fieldName: 'name',
          component: 'Input',
          label: $t('cdn.name'),
          rules: 'required',
          componentProps: {
            disabled: readonly.value,
            maxlength: 128,
            'data-testid': 'l2-condition-name',
          },
        },
      ],
    });
    await form.setValues({ name: row?.name || '' });
    if (current !== epoch) return;
    loaded.value = true;
    drawer.setState({ showConfirmButton: !readonly.value });
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    if (current === epoch) error.value = $t('l2.failed');
  } finally {
    if (current === epoch) drawer.setState({ loading: false });
  }
}
async function save() {
  if (!loaded.value || readonly.value) return;
  const checked = await form.validate();
  if (!checked.valid) return;
  let expressionJson: string;
  try {
    expressionJson = serializeL2Expression(match.value);
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.invalidExpression');
    return;
  }
  drawer.setState({ loading: true });
  error.value = '';
  try {
    const values = await form.getValues();
    const data = { name: values.name.trim(), expressionJson };
    const row = original.value;
    if (row?.id && row.revision) {
      // Compare expressions semantically without flattening their tree.
      const normalized = {
        ...row,
        expressionJson: serializeL2Expression(
          parseL2Expression(row.expressionJson || '').match,
        ),
      };
      const changed = changedCdnFields(normalized, data);
      if (Object.keys(changed).length > 0)
        await update.mutateAsync({
          id: row.id,
          revision: row.revision,
          values: changed,
        });
    } else if (selected.value) {
      return;
    } else {
      await create.mutateAsync(data);
    }
    notification.success({ message: $t('l2.saved') });
    drawer.close();
  } catch (error_) {
    console.error(safeCdnRequestError(error_));
    error.value = $t('l2.writeFailed');
    drawer.setState({ showConfirmButton: false });
  } finally {
    drawer.setState({ loading: false });
  }
}
</script>
<template>
  <Drawer
    class="w-[94vw] lg:w-[850px]"
    :title="
      $t(
        readonly
          ? 'l2.viewCondition'
          : selected
            ? 'l2.editCondition'
            : 'l2.createCondition',
      )
    "
    :confirm-text="$t('cdn.save')"
  >
    <a-alert
      v-if="error"
      class="mb-3"
      type="error"
      :message="error"
      data-testid="l2-condition-error"
    >
      <template #action>
        <a-button @click="load">{{ $t('l2.reload') }}</a-button>
      </template>
    </a-alert>
    <a-alert
      v-if="original?.builtin"
      class="mb-3"
      type="info"
      :message="$t('l2.builtinHint')"
      data-testid="l2-builtin-readonly"
    />
    <a-alert class="mb-3" type="info" :message="$t('l2.expressionHint')" />
    <Form />
    <ConditionBuilder
      v-if="loaded"
      v-model="match"
      :areas="areas"
      :disabled="readonly"
    />
  </Drawer>
</template>
