<script setup lang="ts">
// M6-slice S7: the site editor shared by both portals. Keep this file the
// same in apps/admin and apps/user; text parsing lives in @cdn/api site-form.
import type { SiteFormValues } from '@cdn/api';

import {
  Form,
  FormItem,
  Input,
  InputGroup,
  Select,
  Switch,
  TabPane,
  Tabs,
  Textarea,
} from 'ant-design-vue';

import { $t } from '#/locales';

defineProps<{
  admin?: boolean;
  certificates: { label: string; value: string }[];
  creating: boolean;
  packages?: { label: string; value: string }[];
}>();
const model = defineModel<SiteFormValues>({ required: true });

const protocols = [
  'SITE_ORIGIN_PROTOCOL_HTTP',
  'SITE_ORIGIN_PROTOCOL_HTTPS',
  'SITE_ORIGIN_PROTOCOL_FOLLOW_SCHEME',
  'SITE_ORIGIN_PROTOCOL_FOLLOW_SCHEME_PORT',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));
const hostModes = [
  'SITE_ORIGIN_HOST_MODE_REQUEST_HOST',
  'SITE_ORIGIN_HOST_MODE_REQUEST_HOST_PORT',
  'SITE_ORIGIN_HOST_MODE_FIXED',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));
const loadMethods = [
  'SITE_LOAD_METHOD_ROUND_ROBIN',
  'SITE_LOAD_METHOD_IP_HASH',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));
</script>

<template>
  <Form layout="vertical" data-testid="site-editor">
    <Tabs>
      <TabPane key="basic" :tab="$t('site.tabBasic')">
        <FormItem v-if="admin" :label="$t('site.userId')" required>
          <Input
            v-model:value="model.userId"
            :disabled="!creating"
            data-testid="site-user-id"
          />
        </FormItem>
        <FormItem :label="$t('site.package')" required>
          <Select
            v-if="packages"
            v-model:value="model.userPackageId"
            :disabled="!creating"
            :options="packages"
            data-testid="site-package"
          />
          <Input
            v-else
            v-model:value="model.userPackageId"
            :disabled="!creating"
            data-testid="site-package"
          />
        </FormItem>
        <FormItem
          :label="$t('site.domains')"
          :extra="$t('site.domainsHelp')"
          required
        >
          <Textarea
            v-model:value="model.domains"
            :auto-size="{ minRows: 2, maxRows: 8 }"
            data-testid="site-domains"
          />
        </FormItem>
        <FormItem :label="$t('site.remark')">
          <Input
            v-model:value="model.remark"
            :maxlength="200"
            data-testid="site-remark"
          />
        </FormItem>
      </TabPane>
      <TabPane key="origin" :tab="$t('site.tabOrigin')">
        <FormItem
          :label="$t('site.origins')"
          :extra="$t('site.originsHelp')"
          required
        >
          <Textarea
            v-model:value="model.origins"
            :auto-size="{ minRows: 3, maxRows: 10 }"
            data-testid="site-origins"
          />
        </FormItem>
        <FormItem :label="$t('site.loadMethod')">
          <Select v-model:value="model.loadMethod" :options="loadMethods" />
        </FormItem>
        <FormItem :label="$t('site.protocol')">
          <Select v-model:value="model.protocol" :options="protocols" />
        </FormItem>
        <FormItem :label="$t('site.hostMode')">
          <InputGroup compact>
            <Select
              v-model:value="model.hostMode"
              :options="hostModes"
              style="width: 50%"
            />
            <Input
              v-if="model.hostMode === 'SITE_ORIGIN_HOST_MODE_FIXED'"
              v-model:value="model.fixedHost"
              style="width: 50%"
              data-testid="site-fixed-host"
            />
          </InputGroup>
        </FormItem>
      </TabPane>
      <TabPane key="listen" :tab="$t('site.tabListen')">
        <FormItem :label="$t('site.httpEnabled')">
          <Switch v-model:checked="model.httpEnabled" />
        </FormItem>
        <FormItem v-if="model.httpEnabled" :label="$t('site.httpPorts')">
          <Input
            v-model:value="model.httpPorts"
            data-testid="site-http-ports"
          />
        </FormItem>
        <FormItem :label="$t('site.httpsEnabled')">
          <Switch
            v-model:checked="model.httpsEnabled"
            data-testid="site-https-enabled"
          />
        </FormItem>
        <template v-if="model.httpsEnabled">
          <FormItem :label="$t('site.httpsPorts')">
            <Input
              v-model:value="model.httpsPorts"
              data-testid="site-https-ports"
            />
          </FormItem>
          <FormItem :label="$t('site.certificate')" required>
            <Select
              v-model:value="model.certificateId"
              :options="certificates"
              allow-clear
              data-testid="site-certificate"
            />
          </FormItem>
          <FormItem :label="$t('site.forceHttps')">
            <Switch v-model:checked="model.forceHttps" />
          </FormItem>
          <FormItem v-if="model.forceHttps" :label="$t('site.redirectPort')">
            <Input
              v-model:value="model.redirectPort"
              :placeholder="$t('site.redirectPortHelp')"
            />
          </FormItem>
          <FormItem :label="$t('site.hsts')">
            <Switch v-model:checked="model.hsts" />
          </FormItem>
          <FormItem :label="$t('site.http2')">
            <Switch v-model:checked="model.http2" />
          </FormItem>
        </template>
      </TabPane>
      <TabPane key="cache" :tab="$t('site.tabCache')">
        <FormItem :label="$t('site.cacheRules')" :extra="$t('site.cacheHelp')">
          <Textarea
            v-model:value="model.cacheRules"
            :auto-size="{ minRows: 4, maxRows: 14 }"
            data-testid="site-cache-rules"
          />
        </FormItem>
      </TabPane>
    </Tabs>
  </Form>
</template>
