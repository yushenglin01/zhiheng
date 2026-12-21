<script setup lang="ts">
import { ui } from '../../i18n'

import { onMounted, ref } from 'vue'
import { triangles } from '../../mediaGeometry'
const props = defineProps<{ file: Blob }>()
const canvas = ref<HTMLCanvasElement>(),
  issue = ref(false),
  angle = ref(25),
  tilt = ref(20)
let data: number[][] = []
function paint() {
  const c = canvas.value?.getContext('2d')
  if (!c) return
  const a = (angle.value * Math.PI) / 180,
    t = (tilt.value * Math.PI) / 180
  c.clearRect(0, 0, 900, 520)
  c.lineWidth = 1.2
  c.strokeStyle = '#5450cdaa'
  c.beginPath()
  data.forEach(([x, y, z], i) => {
    const horizontal = x * Math.cos(a) + z * Math.sin(a)
    const vertical = y * Math.cos(t) - (z * Math.cos(a) - x * Math.sin(a)) * Math.sin(t)
    const px = 450 + horizontal * 286,
      py = 260 - vertical * 286
    if (i % 3 === 0) c.moveTo(px, py)
    else c.lineTo(px, py)
    if (i % 3 === 2) c.closePath()
  })
  c.stroke()
}
onMounted(async () => {
  try {
    data = triangles(await props.file.arrayBuffer())
    paint()
  } catch {
    issue.value = true
  }
})
</script>
<template>
  <p v-if="issue" class="muted">{{ ui('当前几何结构暂不支持快速预览，可下载 GLB 文件查看。') }}</p>
  <div v-else class="stack">
    <canvas width="900" height="520" :aria-label="ui('模型线框图')" ref="canvas" />
    <div class="row wrap">
      <label>
        {{ ui('旋转') }}
        <input type="range" min="-180" max="180" v-model.number="angle" @input="paint" />
      </label>
      <label>
        {{ ui('俯仰') }}
        <input type="range" min="-90" max="90" v-model.number="tilt" @input="paint" />
      </label>
    </div>
    <small>{{ ui('首个网格的线框抽样，材质和场景请在三维软件中查看。') }}</small>
  </div>
</template>
<style scoped>
canvas {
  width: 100%;
  background: radial-gradient(ellipse, var(--surface, #fff), var(--lavender, #eeeffc));
  border-radius: 12px;
}
label {
  display: flex;
  gap: 12px;
  align-items: center;
}
input {
  width: 112px;
}
</style>
