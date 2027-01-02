<script setup lang="ts">
import { computed } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import type { ProjectReader } from '../../platform/project-reader'
import { videoStages } from '../../platform/project-management'
import { personalVideos, rejectedVideos, filmCandidates, filmPreviews } from '../../platform/shot-video'
import { workbench, workObjects } from '../../platform/workbench'
import ShotCardMedia from '../ShotCardMedia.vue'
import ProjectMedia from '../ProjectMedia.vue'
import DramaIcon from '../drama/DramaIcon.vue'

const props=defineProps<{reader:ProjectReader;focus?:string;link:(key:string,position?:Record<string,string>)=>RouteLocationRaw}>()
const content=computed(()=>props.reader.content)
const files = computed(() => new Map(props.reader.project!.manifest.files.map(f => [f.file_id,f])))
const shots = computed(() => {
  const project = props.reader.project!
  const rejected = rejectedVideos(content.value, files.value)
  const clips = filmCandidates(content.value, files.value)
  const frames = new Map<string,string | null>()
  for (const shot of content.value?.creative_video?.shots || []) frames.set('shot/'+shot.key,shot.storyboard_file_id)
  for (const board of content.value?.video?.storyboards || []) frames.set('board/'+board.key,board.image_file_id)
  const notes = workbench(project)
  return workObjects(content.value,notes,'镜头').filter(item => item.formal).map((item,i) => {
    const {current,originals,previous,previousLabel} = personalVideos(project,item.key,notes,files.value,rejected.get(item.key))
    const ids = filmPreviews(clips.get(item.key),current,originals)
    const frame = frames.get(item.key)
    const pin = notes[item.key.replace(/^[^/]+/,'frame')]?.adopted
    const prior = !ids.length && frame && pin?.human && frame===pin.value ? previous : undefined
    const title = item.position?.item ? item.name : notes[item.key]?.title?.value
    return { key:item.key, video:ids[0] || prior, prior:prior && previousLabel, source:{key:item.key,ids,fallback:ids[0] || prior}, frame, label:['第 '+(i+1)+' 镜',title].filter(Boolean).join(' · ') }
  })
})
const active = computed(() => shots.value.find(s=>s.key===props.focus) || shots.value.find(s=>s.video) || shots.value[0])
const sample = computed(() => {
  const index = shots.value.findIndex(s=>s===active.value)
  const start = Math.max(0,Math.min(index-1, shots.value.length-3))
  return shots.value.slice(start,start+3)
})
const shoot = (target?:string) => props.link('desk', target ? {target} : undefined)
const brief=computed(()=>content.value?.creative_video?.brief.goal || content.value?.overview)
const cover=computed(()=>content.value?.cover_file_id || content.value?.video?.storyboards.find(b=>b.image_file_id)?.image_file_id)
const counts=computed(()=>{
  const legacy=content.value?.video, work=content.value?.creative_video
  const finished=shots.value.filter(shot=>shot.video).length
  const selected=new Set(work?.edits.flatMap(edit=>edit.items.map(item=>item.take_key)))
  return [
    brief.value?'已填写':'待填写',
    legacy?legacy.cast.length+' 位角色':(work?.rights.length||0)+' 项授权',
    (legacy?.storyboards.length??work?.shots.length??0)+' 镜',
    finished+' 镜有视频',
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
    <RouterLink v-for="(stage,index) in videoStages.slice(1)" :key="stage.key"  :to="stage.key==='shots' ? shoot(active?.key) : link(stage.key)">
      <DramaIcon :kind="stage.icon"/><strong>{{stage.label}}</strong><small>{{counts[index]}}</small>
    </RouterLink>
  </nav>
  <div v-if="sample.length" class="overview-shots">
    <article v-for="shot in sample" :key="shot.key">
      <ShotCardMedia v-if="shot.video" :reader="reader" :files="files" :source="shot.source" :fallback="shot.video" :poster="shot.frame" :label="shot.label"/>
      <ProjectMedia v-else-if="shot.frame" :reader="reader" :file-id="shot.frame" kind="image" thumbnail contain :label="shot.label"/>
      <small v-if="shot.prior">{{shot.prior}}</small>
      <RouterLink :to="shoot(shot.key)">{{ shot.label }} ›</RouterLink>
    </article>
  </div>
</template>
<style scoped>
.overview-shots {display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:16px;margin-block:20px}
.overview-shots article {min-width:0;display:grid;align-content:start;gap:8px}
.overview-shots a {overflow-wrap:anywhere}
.overview-shots :deep(.project-media.thumbnail.contain) {width:min(100%,384px);aspect-ratio:16/9;justify-self:center;display:grid;grid-template:minmax(0,1fr)/minmax(0,1fr)}
.overview-shots :deep(.image-open),.overview-shots :deep(.video-open) {grid-template:minmax(0,1fr)/minmax(0,1fr)}
.overview-shots :deep(img) {min-height:0;object-fit:contain}
.overview-shots :deep(.media-state) {min-height:0}
@media(max-width:700px){.overview-shots{grid-template-columns:1fr}}
.video-story{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(340px,100%),1fr));gap:32px;align-items:center;margin-block:24px}
.video-story article{white-space:pre-line;overflow-wrap:anywhere;line-height:1.85}
.video-story :deep(img){max-height:300px;object-fit:contain}
.video-map{display:grid;grid-template-columns:repeat(auto-fit,minmax(112px,1fr));gap:8px}
.video-map a{display:grid;gap:9px;padding:14px 8px;border-top:2px solid var(--line);text-decoration:none;color:inherit}
.video-map a:hover,.video-map a:focus-visible{color:var(--accent);border-color:currentColor}
.video-map svg{color:var(--accent)}
.video-map small{color:var(--muted);font-variant-numeric:tabular-nums}
</style>
