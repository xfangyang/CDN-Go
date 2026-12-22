<script setup lang="ts">
// 输入框右侧的图形验证码。默认插槽放“换一张”按钮，位置在标签行右侧。
// The captcha beside its input; the slot holds the refresh control.
defineProps<{ alt: string; image: string; testid?: string }>();
defineEmits<{ refresh: [] }>();
</script>
<template>
  <div class="cdn-auth-captcha">
    <div class="cdn-auth-captcha-action"><slot></slot></div>
    <!-- 图片不放进按钮：固定高度的按钮会把它裁掉（S9 D1）。 -->
    <div class="cdn-auth-captcha-box" @click="$emit('refresh')">
      <img v-if="image" :src="image" :alt="alt" :data-testid="testid" />
      <span v-else>…</span>
    </div>
  </div>
</template>
