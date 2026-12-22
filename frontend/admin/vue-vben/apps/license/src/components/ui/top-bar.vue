<script setup lang="ts">
import Brand from './brand.vue';

defineProps<{ brand: string; home: string }>();
</script>
<template>
  <header class="lc-topnav">
    <div class="lc-topnav-row">
      <Brand :name="brand" :to="home" />
      <nav class="lc-topnav-links"><slot></slot></nav>
      <div class="lc-topnav-tools"><slot name="tools"></slot></div>
    </div>
  </header>
</template>
<style scoped>
/* 窄屏：品牌和开关一行，菜单另起一行横向滑动。
   Narrow screens: the menu gets its own row and scrolls sideways. */
@media (max-width: 760px) {
  html .lc-topnav-row {
    gap: 4px 12px;
    justify-content: space-between;
  }

  html .lc-topnav-links {
    flex: none;
    flex-wrap: nowrap;
    order: 3;
    width: 100%;
    overflow-x: auto;
    white-space: nowrap;
    scrollbar-width: none;
  }
}

.lc-topnav {
  color: var(--lc-text);
  background: var(--lc-panel);
  border-bottom: 1px solid var(--lc-line);
}

.lc-topnav-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 32px;
  align-items: center;
  max-width: 1180px;
  min-height: 60px;
  padding: 8px 20px;
  margin: 0 auto;
}

.lc-topnav-links {
  display: flex;
  flex: 1;
  flex-wrap: wrap;
  gap: 4px;
}

.lc-topnav-links :deep(a) {
  padding: 5px 12px;
  color: var(--lc-muted);
  border-radius: 9px;
}

.lc-topnav-links :deep(a:hover) {
  color: var(--lc-text);
  background: var(--lc-wash);
}

.lc-topnav-links :deep(a.is-current) {
  font-weight: 600;
  color: #fff;
  background: linear-gradient(95deg, var(--lc-blue), var(--lc-violet));
  box-shadow: 0 8px 18px -10px var(--lc-blue);
}

.lc-topnav-tools {
  display: flex;
  gap: 4px;
}

.lc-topnav-tools :deep(.ant-btn) {
  color: var(--lc-muted);
  background: transparent;
  border: 0;
  box-shadow: none;
}

.lc-topnav-tools :deep(.ant-btn:hover) {
  color: var(--lc-text);
  background: var(--lc-wash);
}
</style>
