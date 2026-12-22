<script setup lang="ts">
// 账号区的蓝色底卡，头像用名字首字。 / Blue account banner with the name's initial as avatar.
defineProps<{ name?: string }>();
</script>
<template>
  <div class="cdn-hero">
    <div class="relative">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex min-w-0 items-center gap-3">
          <span class="cdn-hero__avatar" aria-hidden="true">
            {{ Array.from(name ?? '')[0]?.toUpperCase() }}
          </span>
          <div class="min-w-0 break-all">
            <slot></slot>
          </div>
        </div>
        <slot name="action"></slot>
      </div>
      <slot name="footer"></slot>
    </div>
  </div>
</template>
<style scoped>
.cdn-hero {
  position: relative;
  padding: 18px;
  overflow: hidden;
  color: #fff;
  background: linear-gradient(135deg, #1668dc, #4c8df0 60%, #63b3f4);
  border-radius: 12px;
}

.cdn-hero::after {
  position: absolute;
  top: -70px;
  right: -60px;
  width: 190px;
  height: 190px;
  content: '';
  border: 26px solid rgb(255 255 255 / 8%);
  border-radius: 50%;
}

.cdn-hero__avatar {
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: 46px;
  height: 46px;
  font-size: 19px;
  font-weight: 600;
  background: rgb(255 255 255 / 18%);
  border: 2px solid rgb(255 255 255 / 40%);
  border-radius: 50%;
}
</style>
