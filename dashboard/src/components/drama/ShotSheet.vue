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
  return [['priority','关键镜 · 优先理由'], ['requirement','本次要求'], ...sections, ['prompt',prompt], ['plan','导演安排']]
    .filter(([name]) => saved[name]?.value.trim())
    .map(([name,label]) => ({ name, label, text:saved[name].value, human:saved[name].human }))
})
</script>

<template>
  <section v-if="fields.length || first" class="shot-sheet" aria-label="已保存的拍摄单">
    <h3>拍摄单{{ first ? ' · 本场首拍' : '' }}</h3>
    <dl>
      <template v-for="field in fields" :key="field.name">
        <dt>{{ field.label }} <small v-if="field.human">手改</small></dt>
        <dd>{{ field.text }}</dd>
      </template>
    </dl>
  </section>
</template>

<style scoped>
.shot-sheet {min-width:0;overflow-wrap:anywhere}
h3 {font-size:15px;margin:0}
dl {margin:0}
dt {font-size:12px;color:var(--muted);margin:12px 0 3px}
small {font-size:11px;margin-left:5px;color:var(--accent)}
dd {margin:0;font-size:13px;line-height:1.65;white-space:pre-wrap}
</style>
