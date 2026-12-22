<script setup lang="ts">
import { $t } from '@vben/locales';

// 一次请求的走向：访客 → 边缘节点 → 源站。纯示意，不代表任何实时数据。
// How one request travels. Illustrative only; it shows no live data.
</script>
<template>
  <svg class="cdn-auth-route" viewBox="0 0 444 190" aria-hidden="true">
    <path class="wire" d="M56 78 H188" />
    <path class="wire is-origin" d="M256 78 H388" />
    <path class="wire is-hit" d="M200 50 C170 10 90 14 46 52" />
    <text class="hit" x="122" y="14">{{ $t('cdnAuth.route.hit') }}</text>
    <text class="miss" x="323" y="64">{{ $t('cdnAuth.route.miss') }}</text>
    <circle class="pulse" r="4">
      <animateMotion dur="1.6s" repeatCount="indefinite" path="M56 78 H188" />
    </circle>
    <circle class="pulse is-hit" r="4">
      <animateMotion
        dur="1.6s"
        begin="0.8s"
        repeatCount="indefinite"
        path="M200 50 C170 10 90 14 46 52"
      />
    </circle>

    <g class="node" transform="translate(30 78)">
      <circle r="26" />
      <g class="glyph" transform="translate(-12 -12)">
        <circle cx="12" cy="8" r="3.6" />
        <path d="M5 20c.8-3.6 3.6-5.4 7-5.4s6.2 1.8 7 5.4" />
      </g>
      <text y="48">{{ $t('cdnAuth.route.visitor') }}</text>
    </g>
    <g class="node is-edge" transform="translate(222 78)">
      <circle r="34" />
      <g class="glyph" transform="translate(-12 -12)">
        <rect x="4" y="4" width="16" height="7" rx="2" />
        <rect x="4" y="13" width="16" height="7" rx="2" />
        <path d="M8 7.5h.01M8 16.5h.01" />
      </g>
      <text y="56">{{ $t('cdnAuth.route.edge') }}</text>
    </g>
    <g class="node" transform="translate(414 78)">
      <circle r="26" />
      <g class="glyph" transform="translate(-12 -12)">
        <ellipse cx="12" cy="6" rx="7" ry="3" />
        <path
          d="M5 6v12c0 1.7 3.1 3 7 3s7-1.3 7-3V6M5 12c0 1.7 3.1 3 7 3s7-1.3 7-3"
        />
      </g>
      <text y="48">{{ $t('cdnAuth.route.origin') }}</text>
    </g>
  </svg>
</template>
<style scoped>
.cdn-auth-route {
  width: 100%;
  overflow: visible;
}

.wire {
  fill: none;
  stroke: rgb(255 255 255 / 50%);
  stroke-width: 1.5;
}

.wire.is-origin {
  stroke: rgb(255 255 255 / 35%);
  stroke-dasharray: 4 6;
}

.wire.is-hit {
  opacity: 0.8;
  stroke: #7df3d0;
}

text {
  font-size: 12px;
  text-anchor: middle;
  fill: #fff;
}

text.hit {
  fill: #7df3d0;
}

text.miss {
  fill: rgb(255 255 255 / 68%);
}

.pulse {
  fill: #fff;
}

.pulse.is-hit {
  fill: #7df3d0;
}

.node > circle {
  fill: rgb(255 255 255 / 12%);
  stroke: rgb(255 255 255 / 35%);
}

.node.is-edge > circle {
  fill: rgb(255 255 255 / 20%);
  stroke: rgb(255 255 255 / 75%);
}

.node text {
  font-size: 13px;
}

.glyph {
  fill: none;
  stroke: #fff;
  stroke-linecap: round;
  stroke-linejoin: round;
  stroke-width: 1.6;
}

@media (prefers-reduced-motion: reduce) {
  .pulse {
    display: none;
  }
}
</style>
