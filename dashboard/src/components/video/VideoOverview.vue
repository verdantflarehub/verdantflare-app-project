<script setup lang="ts">
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import type { ProjectReader } from '../../platform/project-reader'
import { videoStages } from '../../platform/project-management'
import ProjectMedia from '../ProjectMedia.vue'
import DramaIcon from '../drama/DramaIcon.vue'

const props=defineProps<{reader:ProjectReader;link:(key:string)=>RouteLocationRaw}>()
const content=computed(()=>props.reader.content)
const brief=computed(()=>content.value?.creative_video?.brief.goal || content.value?.overview)
const cover=computed(()=>content.value?.cover_file_id || content.value?.video?.storyboards.find(b=>b.image_file_id)?.image_file_id)
const counts=computed(()=>{
  const legacy=content.value?.video, work=content.value?.creative_video
  const finished=legacy?.storyboards.filter(board=>board.result_file_ids.length).length
  const selected=new Set(work?.edits.flatMap(edit=>edit.items.map(item=>item.take_key)))
  return [
    brief.value?'已填写':'待填写',
    legacy?legacy.cast.length+' 位角色':(work?.rights.length||0)+' 项授权',
    (legacy?.storyboards.length??work?.shots.length??0)+' 镜',
    finished!=null?finished+' 镜有画面':(work?.takes.length||0)+' 条素材',
    legacy?'查看画面':selected.size+' 条已剪入',
    legacy?(legacy.outputs?.length||Number(!!legacy.output_file_id))+' 份输出':(work?.edits.length||0)+' 份剪辑',
    legacy?(legacy.output_file_id?'已选成片':'待选成片'):(work?.packages.length||0)+' 份交付包'
  ]
})
</script>
<template>
  <section class="video-story">
    <article><h2>创意摘要</h2><p v-if="brief">{{ brief }}</p>
      <RouterLink v-else :to="link('brief')">打开创作任务书</RouterLink>
      <p v-if="content?.video?.duration_seconds">{{content.video.duration_seconds}} 秒　{{content.video.aspect}}</p>
    </article>
    <ProjectMedia v-if="cover" :reader="reader" :file-id="cover" kind="image" label="主画面" thumbnail :edge="640" />
  </section>
  <h2>项目全景</h2>
  <nav class="video-map" aria-label="各阶段成果">
    <RouterLink v-for="(stage,index) in videoStages.slice(1)" :key="stage.key" :to="link(stage.key)">
      <DramaIcon :kind="stage.icon"/><strong>{{stage.label}}</strong><small>{{counts[index]}}</small>
    </RouterLink>
  </nav>
</template>
<style scoped>
.video-story{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(340px,100%),1fr));gap:32px;align-items:center;margin-block:24px}
.video-story article{white-space:pre-line;overflow-wrap:anywhere;line-height:1.85}
.video-story :deep(img){max-height:300px;object-fit:contain}
.video-map{display:grid;grid-template-columns:repeat(auto-fit,minmax(112px,1fr));gap:8px}
.video-map a{display:grid;gap:9px;padding:14px 8px;border-top:2px solid var(--line);text-decoration:none;color:inherit}
.video-map a:hover,.video-map a:focus-visible{color:var(--accent);border-color:currentColor}
.video-map svg{color:var(--accent)}
.video-map small{color:var(--muted);font-variant-numeric:tabular-nums}
</style>
