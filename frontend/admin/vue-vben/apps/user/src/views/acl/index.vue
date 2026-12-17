<script setup lang="ts">
// M7-06 ACL (user portal): the customer's own ACLs.
import { Page } from '@vben/common-ui';

import { myAclApi } from '#/api';
import { $t } from '#/locales';

import AclPage from './acl-page.vue';
</script>

<template>
  <Page auto-content-height :title="$t('acl.title')">
    <AclPage :api="myAclApi" />
  </Page>
</template>
