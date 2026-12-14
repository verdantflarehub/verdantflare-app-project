<script setup lang="ts">
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import type { ProjectReader } from '../../platform/project-reader'
import type { DramaBody } from '../../platform/drama-edit'
import { importedOutputs } from '../../platform/production-board'
import DramaFile from './DramaFile.vue'
const props=defineProps<{reader:ProjectReader;body:DramaBody;link:(change:Record<string,string|undefined>)=>RouteLocationRaw}>()
const edits=computed(()=>{
  const files=props.reader.project!.manifest.files
  const {kinds}=importedOutputs(props.body.deliverables,files)
  const available=new Set(files.map(f=>f.file_id))
  const uploads=props.body.deliverables.filter(d=>['project','edit'].includes(kinds.get(d.key)||''))
  const existing=new Set(uploads.map(d=>d.file_ids[0]))
  const episodes=props.body.episodes.filter(e=>e.edit_file_id && available.has(e.edit_file_id) && !existing.has(e.edit_file_id))
  return {episodes,uploads,kinds}
})
</script>
<template>
  <h2>剪辑表与后期工程</h2>
  <p v-if="!edits.episodes.length&&!edits.uploads.length">还没有登记剪辑表或后期工程。</p>
  <section v-for="ep in edits.episodes" :key="ep.key">
    <DramaFile :reader="reader" :file-id="ep.edit_file_id!" :label="ep.title+' · 剪辑文件'"/>
  </section>
  <RouterLink v-for="d in edits.uploads" :key="d.key" class="edit-row" :to="link({tab:'delivery',deliverable:d.key,view:undefined})">
    <small>{{body.episodes.find(e=>e.key===d.episode_key)?.title || '全剧'}} · {{edits.kinds.get(d.key)==='edit'?'剪辑表':'后期工程'}}</small>
    <strong>{{d.title}}</strong>
  </RouterLink>
  <RouterLink class="btn" :to="link({tab:'delivery',view:undefined})">查看全部成果与上传入口</RouterLink>
</template>
<style scoped>
section,.edit-row {display:grid;gap:6px;padding:16px;margin-bottom:12px;border:1px solid var(--line);border-radius:10px;overflow-wrap:anywhere;color:var(--ink)}
small {color:var(--muted)}
.edit-row:hover,.edit-row:focus-visible {border-color:var(--accent)}
</style>
