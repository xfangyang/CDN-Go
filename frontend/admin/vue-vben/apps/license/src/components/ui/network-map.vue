<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';

import { CITIES, landDots, LINKS, project } from './world';

const canvas = ref<HTMLCanvasElement>();
let frame = 0;
let observer: ResizeObserver | undefined;

onMounted(() => {
  const element = canvas.value;
  const context = element?.getContext('2d');
  if (!element || !context) return;
  const dots = landDots(2.4);
  const still = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  let width = 0;
  let height = 0;

  function resize() {
    const ratio = window.devicePixelRatio || 1;
    width = element!.clientWidth;
    height = element!.clientHeight;
    element!.width = width * ratio;
    element!.height = height * ratio;
    context!.setTransform(ratio, 0, 0, ratio, 0, 0);
  }

  function circle(x: number, y: number, radius: number) {
    context!.beginPath();
    context!.arc(x, y, Math.max(0, radius), 0, Math.PI * 2);
  }

  function draw(time: number) {
    const g = context!;
    g.clearRect(0, 0, width, height);
    g.fillStyle = 'rgba(128,160,255,0.34)';
    for (const dot of dots) {
      const [x, y] = project(dot, width, height);
      circle(x, y, Math.max(1, width / 620));
      g.fill();
    }
    // 连线与沿线流动的光点 / arcs with a pulse travelling along each
    for (const [index, [from, to]] of LINKS.entries()) {
      const a = project(CITIES[from]!, width, height);
      const b = project(CITIES[to]!, width, height);
      const lift = Math.hypot(b[0] - a[0], b[1] - a[1]) * 0.28;
      const m = [(a[0] + b[0]) / 2, Math.min(a[1], b[1]) - lift] as const;
      const line = g.createLinearGradient(a[0], a[1], b[0], b[1]);
      line.addColorStop(0, '#7a5cff');
      line.addColorStop(1, '#2ee6ff');
      g.strokeStyle = line;
      g.globalAlpha = 0.35;
      g.lineWidth = 1.2;
      g.beginPath();
      g.moveTo(a[0], a[1]);
      g.quadraticCurveTo(m[0], m[1], b[0], b[1]);
      g.stroke();
      const head = (time / 2600 + index * 0.17) % 1;
      g.fillStyle = '#2ee6ff';
      for (let i = 0; i < 14; i++) {
        const s = head - i * 0.014;
        if (s < 0) break;
        const t = 1 - s;
        g.globalAlpha = 1 - i / 14;
        circle(
          t * t * a[0] + 2 * t * s * m[0] + s * s * b[0],
          t * t * a[1] + 2 * t * s * m[1] + s * s * b[1],
          2.4 - i * 0.13,
        );
        g.fill();
      }
    }
    // 节点与扩散的圆环 / nodes with a spreading ring
    for (const [index, city] of CITIES.entries()) {
      const [x, y] = project(city, width, height);
      const phase = (time / 1800 + index * 0.13) % 1;
      g.strokeStyle = '#2ee6ff';
      g.globalAlpha = (1 - phase) * 0.7;
      circle(x, y, 3 + phase * 13);
      g.stroke();
      g.globalAlpha = 1;
      g.shadowColor = '#2ee6ff';
      g.shadowBlur = 14;
      g.fillStyle = '#eafcff';
      circle(x, y, 3.2);
      g.fill();
      g.shadowBlur = 0;
    }
  }

  function redraw() {
    resize();
    draw(1900);
  }
  redraw();
  if (window.ResizeObserver) {
    observer = new ResizeObserver(redraw);
    observer.observe(element);
  }
  if (!still) {
    const loop = (time: number) => {
      draw(time + 1900);
      frame = requestAnimationFrame(loop);
    };
    frame = requestAnimationFrame(loop);
  }
});
onBeforeUnmount(() => {
  cancelAnimationFrame(frame);
  observer?.disconnect();
});
</script>
<template>
  <canvas ref="canvas" class="lc-map" aria-hidden="true"></canvas>
</template>
<style scoped>
.lc-map {
  display: block;
  width: 100%;
  height: 100%;
}
</style>
