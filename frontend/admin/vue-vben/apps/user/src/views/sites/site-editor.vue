<script setup lang="ts">
// M6-slice S7: the site editor shared by both portals. Keep this file the
// same in apps/admin and apps/user; text parsing lives in @cdn/api site-form.
import type { SiteFormValues, WafModuleMode } from '@cdn/api';

import { allWafModules, wafModuleIds, wafModuleModes } from '@cdn/api';
import {
  Button,
  Form,
  FormItem,
  Input,
  InputGroup,
  RadioGroup,
  Select,
  Switch,
  TabPane,
  Tabs,
  Textarea,
} from 'ant-design-vue';

import { $t } from '#/locales';

defineProps<{
  /** 访问控制: the ACLs the site's owner may pick. */
  acls?: { label: string; value: string }[];
  admin?: boolean;
  /** CC 防护: the rule groups the site's owner may pick. */
  ccGroups?: { label: string; value: string }[];
  certificates: { label: string; value: string }[];
  creating: boolean;
  groups?: { label: string; value: string }[];
  /** 管理端按账号名选择网站归属；未提供时手填编号。 */
  owners?: { label: string; value: string }[];
  packages?: { label: string; value: string }[];
  /** 默认设置: edit a template without identity, origin servers or certificate. */
  template?: boolean;
  /** WAF 防护: the rule libraries the site's owner may select. */
  wafLibraries?: { label: string; value: string }[];
}>();
const emit = defineEmits<{ searchOwner: [keyword: string] }>();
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
  'SITE_LOAD_METHOD_URL_HASH',
  'SITE_LOAD_METHOD_LEAST_CONN',
  'SITE_LOAD_METHOD_RANDOM',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));
const sslModes = [
  'SITE_SSL_MODE_RECOMMENDED',
  'SITE_SSL_MODE_COMPATIBLE',
  'SITE_SSL_MODE_CUSTOM',
].map((value) => ({ label: $t(`site.enum.${value}`), value }));
const crawlers = [
  ['', 'ccCrawlerNone'],
  ['ALLOW', 'ccCrawlerAllow'],
  ['BLOCK', 'ccCrawlerBlock'],
].map(([value, key]) => ({ label: $t(`site.${key}`), value }));
const blockModes = [
  ['', 'ccBlockModeGlobal'],
  ['PAGE', 'ccBlockModePage'],
  ['DROP', 'ccBlockModeDrop'],
].map(([value, key]) => ({ label: $t(`site.${key}`), value }));
const wafModes = wafModuleModes.map((value) => ({
  label: $t(`site.wafMode.${value}`),
  value,
}));
function setAllWafModules(mode: WafModuleMode) {
  model.value.wafModules = allWafModules(mode);
}
const hotlinkModes = ['', 'ALLOW', 'DENY'].map((value) => ({
  label: $t(`site.hotlink${value || 'Off'}`),
  value,
}));
</script>

<template>
  <Form layout="vertical" data-testid="site-editor">
    <Tabs>
      <TabPane v-if="!template" key="basic" :tab="$t('site.tabBasic')">
        <FormItem v-if="admin" :label="$t('site.userId')" required>
          <Select
            v-if="owners"
            :value="model.userId || undefined"
            :disabled="!creating"
            :options="owners"
            :filter-option="false"
            show-search
            data-testid="site-user-id"
            @search="emit('searchOwner', $event)"
            @update:value="model.userId = String($event ?? '')"
          />
          <Input
            v-else
            v-model:value="model.userId"
            :disabled="!creating"
            data-testid="site-user-id"
          />
        </FormItem>
        <FormItem
          :label="$t('site.package')"
          :extra="creating ? undefined : $t('site.switchPackageHelp')"
          required
        >
          <Select
            v-if="packages"
            :value="model.userPackageId || undefined"
            :options="packages"
            data-testid="site-package"
            @update:value="model.userPackageId = String($event ?? '')"
          />
          <Input
            v-else
            v-model:value="model.userPackageId"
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
        <FormItem v-if="groups" :label="$t('site.group')">
          <Select
            v-model:value="model.groupId"
            :options="groups"
            allow-clear
            data-testid="site-group"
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
          v-if="!template"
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
        <FormItem
          :label="$t('site.connectTimeout')"
          :extra="$t('site.timeoutHelp')"
        >
          <InputGroup compact>
            <Input
              v-model:value="model.connectTimeout"
              :placeholder="$t('site.connectTimeout')"
              style="width: 50%"
            />
            <Input
              v-model:value="model.readTimeout"
              :placeholder="$t('site.readTimeout')"
              style="width: 50%"
            />
          </InputGroup>
        </FormItem>
        <FormItem class="switch-row" :label="$t('site.keepalive')">
          <Switch v-model:checked="model.keepalive" />
        </FormItem>
        <FormItem
          :label="$t('site.originSslProtocols')"
          :extra="$t('site.originSslProtocolsHelp')"
        >
          <Input v-model:value="model.originSslProtocols" />
        </FormItem>
        <FormItem class="switch-row" :label="$t('site.healthEnabled')">
          <Switch
            v-model:checked="model.healthEnabled"
            data-testid="site-health"
          />
        </FormItem>
        <template v-if="model.healthEnabled">
          <FormItem
            :label="$t('site.healthHost')"
            :extra="$t('site.healthHostHelp')"
          >
            <Input v-model:value="model.healthHost" />
          </FormItem>
          <FormItem :label="$t('site.healthPath')">
            <Input
              v-model:value="model.healthPath"
              data-testid="site-health-path"
            />
          </FormItem>
          <FormItem
            :label="$t('site.healthStatuses')"
            :extra="$t('site.healthStatusesHelp')"
          >
            <Input v-model:value="model.healthStatuses" />
          </FormItem>
        </template>
      </TabPane>
      <TabPane key="listen" :tab="$t('site.tabListen')">
        <FormItem class="switch-row" :label="$t('site.httpEnabled')">
          <Switch v-model:checked="model.httpEnabled" />
        </FormItem>
        <FormItem v-if="model.httpEnabled" :label="$t('site.httpPorts')">
          <Input
            v-model:value="model.httpPorts"
            data-testid="site-http-ports"
          />
        </FormItem>
        <FormItem
          class="switch-row"
          v-if="!template"
          :label="$t('site.httpsEnabled')"
        >
          <Switch
            v-model:checked="model.httpsEnabled"
            data-testid="site-https-enabled"
          />
        </FormItem>
        <template v-if="model.httpsEnabled && !template">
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
          <FormItem class="switch-row" :label="$t('site.forceHttps')">
            <Switch v-model:checked="model.forceHttps" />
          </FormItem>
          <FormItem v-if="model.forceHttps" :label="$t('site.redirectPort')">
            <Input
              v-model:value="model.redirectPort"
              :placeholder="$t('site.redirectPortHelp')"
            />
          </FormItem>
          <FormItem class="switch-row" :label="$t('site.hsts')">
            <Switch v-model:checked="model.hsts" />
          </FormItem>
          <FormItem class="switch-row" :label="$t('site.http2')">
            <Switch v-model:checked="model.http2" />
          </FormItem>
          <FormItem
            class="switch-row"
            :label="$t('site.http3')"
            :extra="$t('site.http3Help')"
          >
            <Switch v-model:checked="model.http3" data-testid="site-http3" />
          </FormItem>
          <FormItem :label="$t('site.sslMode')">
            <Select v-model:value="model.sslMode" :options="sslModes" />
          </FormItem>
          <template v-if="model.sslMode === 'SITE_SSL_MODE_CUSTOM'">
            <FormItem
              :label="$t('site.sslProtocols')"
              :extra="$t('site.sslProtocolsHelp')"
            >
              <Input v-model:value="model.sslProtocols" />
            </FormItem>
            <FormItem
              :label="$t('site.sslCiphers')"
              :extra="$t('site.sslCiphersHelp')"
            >
              <Input v-model:value="model.sslCiphers" />
            </FormItem>
          </template>
          <FormItem class="switch-row" :label="$t('site.ocspStapling')">
            <Switch v-model:checked="model.ocspStapling" />
          </FormItem>
        </template>
        <template v-if="template">
          <FormItem class="switch-row" :label="$t('site.hsts')">
            <Switch v-model:checked="model.hsts" />
          </FormItem>
          <FormItem class="switch-row" :label="$t('site.http2')">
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
      <TabPane v-if="!template" key="cc" :tab="$t('site.tabCc')">
        <FormItem :label="$t('site.ccGroupId')" :extra="$t('site.ccGroupHelp')">
          <Select
            v-model:value="model.ccGroupId"
            :options="ccGroups ?? []"
            allow-clear
            data-testid="site-cc-group"
          />
        </FormItem>
        <template v-if="model.ccGroupId">
          <FormItem class="switch-row" :label="$t('site.ccSwitchEnabled')">
            <Switch
              v-model:checked="model.ccSwitchEnabled"
              data-testid="site-cc-switch"
            />
          </FormItem>
          <template v-if="model.ccSwitchEnabled">
            <FormItem
              :label="$t('site.ccSwitchQps')"
              :extra="$t('site.ccSwitchQpsHelp')"
            >
              <Input
                v-model:value="model.ccSwitchQps"
                data-testid="site-cc-switch-qps"
              />
            </FormItem>
            <FormItem :label="$t('site.ccSwitchGroupId')">
              <Select
                v-model:value="model.ccSwitchGroupId"
                :options="ccGroups ?? []"
                allow-clear
                data-testid="site-cc-switch-group"
              />
            </FormItem>
          </template>
          <FormItem
            :label="$t('site.ccExceptions')"
            :extra="$t('site.ccExceptionsHelp')"
          >
            <Textarea
              v-model:value="model.ccExceptions"
              :auto-size="{ minRows: 2, maxRows: 10 }"
              data-testid="site-cc-exceptions"
            />
          </FormItem>
          <FormItem
            :label="$t('site.ccCrawler')"
            :extra="$t('site.ccCrawlerHelp')"
          >
            <Select
              v-model:value="model.ccCrawler"
              :options="crawlers"
              data-testid="site-cc-crawler"
            />
          </FormItem>
          <FormItem :label="$t('site.ccWhitelist')">
            <Textarea
              v-model:value="model.ccWhitelist"
              :auto-size="{ minRows: 2, maxRows: 8 }"
              data-testid="site-cc-whitelist"
            />
          </FormItem>
          <FormItem
            :label="$t('site.ccBlacklist')"
            :extra="$t('site.ccListHelp')"
          >
            <Textarea
              v-model:value="model.ccBlacklist"
              :auto-size="{ minRows: 2, maxRows: 8 }"
              data-testid="site-cc-blacklist"
            />
          </FormItem>
          <FormItem
            :label="$t('site.ccBanSeconds')"
            :extra="$t('site.ccTimeHelp')"
          >
            <Input
              v-model:value="model.ccBanSeconds"
              data-testid="site-cc-ban-seconds"
            />
          </FormItem>
          <FormItem :label="$t('site.ccWhitelistSeconds')">
            <Input
              v-model:value="model.ccWhitelistSeconds"
              data-testid="site-cc-whitelist-seconds"
            />
          </FormItem>
          <FormItem :label="$t('site.ccBlockMode')">
            <Select
              v-model:value="model.ccBlockMode"
              :options="blockModes"
              data-testid="site-cc-block-mode"
            />
          </FormItem>
          <FormItem
            :label="$t('site.ccCookieDomain')"
            :extra="$t('site.ccCookieDomainHelp')"
          >
            <Input
              v-model:value="model.ccCookieDomain"
              data-testid="site-cc-cookie-domain"
            />
          </FormItem>
        </template>
      </TabPane>
      <TabPane v-if="!template" key="waf" :tab="$t('site.tabWaf')">
        <FormItem
          class="switch-row"
          :label="$t('site.wafEnabled')"
          :extra="$t('site.wafEnabledHelp')"
        >
          <Switch
            v-model:checked="model.wafEnabled"
            data-testid="site-waf-enabled"
          />
        </FormItem>
        <FormItem
          class="switch-row"
          :label="$t('site.wafAutoBan')"
          :extra="$t('site.wafAutoBanHelp')"
        >
          <Switch
            v-model:checked="model.wafAutoBanEnabled"
            data-testid="site-waf-auto-ban"
          />
        </FormItem>
        <template v-if="model.wafAutoBanEnabled">
          <FormItem :label="$t('site.wafAutoBanWindow')">
            <Input
              v-model:value="model.wafAutoBanWindow"
              data-testid="site-waf-auto-ban-window"
            />
          </FormItem>
          <FormItem :label="$t('site.wafAutoBanThreshold')">
            <Input
              v-model:value="model.wafAutoBanThreshold"
              data-testid="site-waf-auto-ban-threshold"
            />
          </FormItem>
          <FormItem :label="$t('site.wafAutoBanSeconds')">
            <Input
              v-model:value="model.wafAutoBanSeconds"
              data-testid="site-waf-auto-ban-seconds"
            />
          </FormItem>
        </template>
        <FormItem
          :label="$t('site.wafModules')"
          :extra="$t('site.wafModulesHelp')"
        >
          <div class="mb-2 flex flex-wrap items-center gap-2">
            <span class="text-muted-foreground">{{ $t('site.wafBatch') }}</span>
            <Button
              v-for="mode in wafModuleModes"
              :key="mode"
              size="small"
              :data-testid="`site-waf-batch-${mode}`"
              @click="setAllWafModules(mode)"
            >
              {{ $t(`site.wafMode.${mode}`) }}
            </Button>
          </div>
          <div class="module-grid">
            <div
              v-for="id in wafModuleIds"
              :key="id"
              class="border-border flex items-center justify-between gap-2 border-b py-2"
            >
              <span>{{ $t(`site.wafModule.${id}`) }}</span>
              <RadioGroup
                v-model:value="model.wafModules[id]"
                :options="wafModes"
                option-type="button"
                size="small"
                class="shrink-0"
                :data-testid="`site-waf-module-${id}`"
              />
            </div>
          </div>
        </FormItem>
        <FormItem
          :label="$t('site.wafLibraries')"
          :extra="$t('site.wafLibrariesHelp')"
        >
          <Select
            v-model:value="model.wafLibraryIds"
            :options="wafLibraries ?? []"
            :placeholder="$t('site.wafLibrariesPlaceholder')"
            mode="multiple"
            data-testid="site-waf-libraries"
          />
        </FormItem>
        <FormItem :label="$t('site.wafAllow')" :extra="$t('site.wafAllowHelp')">
          <Textarea
            v-model:value="model.wafAllow"
            placeholder="ip in_cidr 203.0.113.0/24"
            :auto-size="{ minRows: 3, maxRows: 12 }"
            data-testid="site-waf-allow"
          />
        </FormItem>
      </TabPane>
      <TabPane key="advanced" :tab="$t('site.tabAdvanced')">
        <FormItem
          v-if="acls && !template"
          :label="$t('site.aclId')"
          :extra="$t('site.aclHelp')"
        >
          <Select
            v-model:value="model.aclId"
            :options="acls"
            allow-clear
            data-testid="site-acl"
          />
        </FormItem>
        <FormItem
          class="switch-row"
          :label="$t('site.websocket')"
          :extra="$t('site.websocketHelp')"
        >
          <Switch
            v-model:checked="model.websocket"
            data-testid="site-websocket"
          />
        </FormItem>
        <FormItem :label="$t('site.hotlinkMode')">
          <Select
            v-model:value="model.hotlinkMode"
            :options="hotlinkModes"
            data-testid="site-hotlink-mode"
          />
        </FormItem>
        <template v-if="model.hotlinkMode">
          <FormItem
            :label="$t('site.hotlinkDomains')"
            :extra="$t('site.hotlinkDomainsHelp')"
          >
            <Textarea
              v-model:value="model.hotlinkDomains"
              :auto-size="{ minRows: 2, maxRows: 8 }"
              data-testid="site-hotlink-domains"
            />
          </FormItem>
          <FormItem class="switch-row" :label="$t('site.hotlinkAllowEmpty')">
            <Switch v-model:checked="model.hotlinkAllowEmpty" />
          </FormItem>
        </template>
        <FormItem
          :label="$t('site.redirects')"
          :extra="$t('site.redirectsHelp')"
        >
          <Textarea
            v-model:value="model.redirects"
            :auto-size="{ minRows: 2, maxRows: 10 }"
            data-testid="site-redirects"
          />
        </FormItem>
        <FormItem
          :label="$t('site.requestHeaders')"
          :extra="$t('site.requestHeadersHelp')"
        >
          <Textarea
            v-model:value="model.requestHeaders"
            :auto-size="{ minRows: 2, maxRows: 10 }"
            data-testid="site-request-headers"
          />
        </FormItem>
        <FormItem
          :label="$t('site.responseHeaders')"
          :extra="$t('site.responseHeadersHelp')"
        >
          <Textarea
            v-model:value="model.responseHeaders"
            :auto-size="{ minRows: 2, maxRows: 10 }"
            data-testid="site-response-headers"
          />
        </FormItem>
        <FormItem class="switch-row" :label="$t('site.gzipEnabled')">
          <Switch v-model:checked="model.gzipEnabled" data-testid="site-gzip" />
        </FormItem>
        <FormItem
          v-if="model.gzipEnabled"
          :label="$t('site.gzipTypes')"
          :extra="$t('site.gzipTypesHelp')"
        >
          <Textarea
            v-model:value="model.gzipTypes"
            :auto-size="{ minRows: 2, maxRows: 6 }"
            data-testid="site-gzip-types"
          />
        </FormItem>
        <FormItem
          :label="$t('site.uploadLimitMb')"
          :extra="$t('site.uploadLimitHelp')"
        >
          <Input
            v-model:value="model.uploadLimitMb"
            data-testid="site-upload-limit"
          />
        </FormItem>
        <FormItem class="switch-row" :label="$t('site.corsEnabled')">
          <Switch v-model:checked="model.corsEnabled" data-testid="site-cors" />
        </FormItem>
        <template v-if="model.corsEnabled">
          <FormItem
            :label="$t('site.corsOrigins')"
            :extra="$t('site.corsOriginsHelp')"
          >
            <Textarea
              v-model:value="model.corsOrigins"
              :auto-size="{ minRows: 2, maxRows: 6 }"
              data-testid="site-cors-origins"
            />
          </FormItem>
          <FormItem :label="$t('site.corsMethods')">
            <Input v-model:value="model.corsMethods" />
          </FormItem>
          <FormItem :label="$t('site.corsHeaders')">
            <Input v-model:value="model.corsHeaders" />
          </FormItem>
          <FormItem
            class="switch-row"
            :label="$t('site.corsCredentials')"
            :extra="$t('site.corsCredentialsHelp')"
          >
            <Switch v-model:checked="model.corsCredentials" />
          </FormItem>
          <FormItem :label="$t('site.corsMaxAge')">
            <Input v-model:value="model.corsMaxAge" />
          </FormItem>
        </template>
        <FormItem :label="$t('site.accessLog')">
          <Switch
            v-model:checked="model.logRequestHeaders"
            :checked-children="$t('site.logRequestHeaders')"
            :un-checked-children="$t('site.logRequestHeaders')"
            class="mr-2"
            data-testid="site-log-request-headers"
          />
          <Switch
            v-model:checked="model.logResponseHeaders"
            :checked-children="$t('site.logResponseHeaders')"
            :un-checked-children="$t('site.logResponseHeaders')"
            class="mr-2"
          />
          <Switch
            v-model:checked="model.logRequestBody"
            :checked-children="$t('site.logRequestBody')"
            :un-checked-children="$t('site.logRequestBody')"
          />
        </FormItem>
        <FormItem
          v-if="model.logRequestBody"
          :label="$t('site.logBodyLimitKib')"
        >
          <Input v-model:value="model.logBodyLimitKib" />
        </FormItem>
        <FormItem :label="$t('site.page404')" :extra="$t('site.pageHelp')">
          <Textarea
            v-model:value="model.page404"
            :auto-size="{ minRows: 2, maxRows: 10 }"
            data-testid="site-page-404"
          />
        </FormItem>
        <FormItem :label="$t('site.page50x')" :extra="$t('site.pageHelp')">
          <Textarea
            v-model:value="model.page50x"
            :auto-size="{ minRows: 2, maxRows: 10 }"
            data-testid="site-page-50x"
          />
        </FormItem>
      </TabPane>
    </Tabs>
  </Form>
</template>

<style scoped>
/* 开关类设置：名称和说明在左，开关在右，一眼能对上。 */
.switch-row :deep(.ant-form-item-row) {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  column-gap: 16px;
  align-items: center;
}

.switch-row :deep(.ant-form-item-label) {
  padding: 0;
}

.switch-row :deep(.ant-form-item-control) {
  display: contents;
}

.switch-row :deep(.ant-form-item-control-input) {
  grid-row: 1;
  grid-column: 2;
}

.switch-row :deep(.ant-form-item-explain),
.switch-row :deep(.ant-form-item-extra) {
  grid-column: 1 / -1;
}

.module-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  column-gap: 24px;
}
</style>
