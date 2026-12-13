<script setup lang="ts">
import { Page } from '@vben/common-ui';

import { $t } from '#/locales';

import Acme from './acme.vue';
import Mail from './mail.vue';
import Misc from './misc.vue';
import Notification from './notification.vue';
import Retention from './retention.vue';
import Site from './site.vue';
import Sms from './sms.vue';
import User from './user.vue';
</script>
<template>
  <Page auto-content-height>
    <a-tabs data-testid="system-settings" destroy-inactive-tab-pane>
      <a-tab-pane key="site" :tab="$t('system.sections.site')">
        <Site />
      </a-tab-pane>
      <a-tab-pane key="retention" :tab="$t('system.sections.retention')">
        <Retention />
      </a-tab-pane>
      <a-tab-pane key="user" :tab="$t('system.sections.user')">
        <User />
      </a-tab-pane>
      <a-tab-pane key="mail" :tab="$t('system.sections.mail')">
        <Mail />
      </a-tab-pane>
      <a-tab-pane key="sms" :tab="$t('system.sections.sms')">
        <Sms />
      </a-tab-pane>
      <a-tab-pane key="acme" :tab="$t('system.sections.acme')">
        <Acme />
      </a-tab-pane>
      <a-tab-pane key="notification" :tab="$t('system.sections.notification')">
        <Notification />
      </a-tab-pane>
      <a-tab-pane key="misc" :tab="$t('system.sections.misc')">
        <Misc />
      </a-tab-pane>
    </a-tabs>
  </Page>
</template>
