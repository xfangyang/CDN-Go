<script lang="ts" setup>
import { AuthPageLayout } from '@vben/layouts';

import { $t } from '#/locales';
</script>

<template>
  <AuthPageLayout
    :page-description="$t('authentication.pageDesc')"
    :page-title="$t('authentication.pageTitle')"
    slogan-image="/logo.svg"
  >
    <!-- 自定义工具栏 -->
    <!-- <template #toolbar></template> -->
  </AuthPageLayout>
</template>
