<script setup lang="ts">
import { computed } from 'vue'
import { types, workbench } from '../../platform/workbench'
import type { ProjectOpen } from '../../platform/project-content'

const props = defineProps<{project: ProjectOpen; episode: string; scene: string; shot: string}>()
const first = computed(() => workbench(props.project)[['shot',props.episode,props.scene,props.shot].join('/')]?.first?.value==='1')
const fields = computed(() => {
  const key = ['shot', props.episode, props.scene, props.shot].join('/')
  const saved = workbench(props.project)[key]
  if (!saved) return []
  const {prompt, sections} = types.ai_short_drama
  return [['priority','关键镜 · 优先理由'], ['requirement','本次要求'], ...sections, ['prompt',prompt]]
    .filter(([name]) => saved[name]?.human)
    .map(([name,label]) => ({ name, label, text:saved[name].value || '已清空' }))
})
</script>

<template>
  <details v-if="fields.length || first" class="shot-changes">
    <summary>本镜已改 {{ fields.length }} 项{{ first ? ' · 本场首拍' : '' }}</summary>
    <dl>
      <template v-for="field in fields" :key="field.name">
        <dt>{{ field.label }}</dt>
        <dd>{{ field.text }}</dd>
      </template>
    </dl>
  </details>
</template>

<style scoped>
.shot-changes {min-width:0;overflow-wrap:anywhere}
summary {cursor:pointer;font-size:13px;color:var(--accent)}
dl {margin:0}
dt {font-size:12px;color:var(--muted);margin:12px 0 3px}
dd {margin:0;font-size:13px;line-height:1.65;white-space:pre-wrap}
</style>
