<script setup lang="ts">
// M7-06 ACL (admin portal): system ACLs every user may pick for a site.
import { Page } from '@vben/common-ui';

import { cdnAclApi } from '#/api';

import AclPage from './acl-page.vue';
</script>

<template>
  <Page auto-content-height>
    <AclPage admin :api="cdnAclApi" />
  </Page>
</template>
