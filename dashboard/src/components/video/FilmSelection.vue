<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import type { ProjectReader } from '../../platform/project-reader'
import { shootingList, shotPlanFps } from '../../platform/shot-order'
import { filmCandidates } from '../../platform/shot-video'
import { shotSamples, type ShotSample } from '../../platform/shot-samples'
import { workbench } from '../../platform/workbench'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{ reader: ProjectReader }>()
const route = useRoute()
const query = computed(() => props.reader.content?.creative_video ? 'shot' : 'item')
const target = computed(() => route.query[query.value])
const links = computed(() => ({ ...route.query, shot: undefined, item: undefined, target: undefined }))
const shoot = (key?: string) => ({ path: route.path, query: { ...links.value, tab: 'desk', target: key } })
const wall = computed(() => ({ path: route.path, query: links.value }))
const shots = computed(() => {
  const content = props.reader.content
  const film = content?.creative_video
  const project = props.reader.project!
  const notes = workbench(project)
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const candidates = filmCandidates(content, files)
  const samples = shotSamples(project, content)
  const selected = new Set(film?.takes.filter(t => t.status === 'selected').map(t => t.shot_key + '/' + t.file_id))
  const rows = film ? shootingList(film).map(shot => ({
    id: shot.key, key: 'shot/' + shot.key, title: notes['shot/' + shot.key]?.title?.value,
    seconds: shot.planned_frames / shotPlanFps, poster: shot.storyboard_file_id,
  })) : (content?.video?.storyboards ?? []).map(item => ({
    id: item.key, key: 'board/' + item.key, title: item.title, seconds: item.duration_seconds, poster: item.image_file_id,
  }))
  return rows.map((row, i) => {
    const seen = new Set<string>()
    const clips: (ShotSample & { selected?: boolean })[] = []
    const official = candidates.get(row.key) ?? []
    for (const file of official) {
      const version = files.get(file)?.content_ref?.version_id
      if (!version || seen.has(version)) continue
      seen.add(version)
      const chosen = selected.has(row.id + '/' + file)
      clips.push({ file, selected: chosen, label: chosen ? '已选用' : '镜头候选' })
    }
    clips.push(...(samples.get(row.key) ?? []))
    const title = ['第 ' + (i + 1) + ' 镜', row.title].filter(Boolean).join(' · ')
    return { ...row, title, clips }
  })
})
const current = computed(() => shots.value.find(s => s.id === target.value))
const visible = computed(() => (target.value === undefined ? shots.value : current.value ? [current.value] : [])
  .flatMap(s => s.clips.map((clip, i) => ({shot:s, clip, index:i})))
  .sort((a,b) => Number(!!a.clip.selected) - Number(!!b.clip.selected)))
</script>

<template>
  <RouterLink v-if="target !== undefined" :to="wall" replace>返回选片</RouterLink>
  <p v-if="target !== undefined && !current" role="status">镜头链接已失效，请重新选择镜头。</p>
  <div v-else-if="visible.length" class="film-selection">
    <article v-for="{shot,clip,index} of visible" :key="shot.key + '/' + clip.file">
      <ProjectMedia :reader="reader" :file-id="clip.file" :poster-frame="shot.poster"
        kind="video" thumbnail contain :label="shot.title + ' · ' + clip.label" />
      <strong>{{ shot.title }}</strong>
      <span>{{ clip.label }}{{ shot.clips.length > 1 ? ' · 第 ' + (index + 1) + ' 条' : '' }}
        <small v-if="shot.seconds"> · 计划 {{ Number(shot.seconds.toFixed(2)) }} 秒</small>
      </span>
      <RouterLink :to="shoot(shot.key)">回本镜拍摄</RouterLink>
    </article>
  </div>
  <p v-else class="empty">{{ current ? '本镜还没有拍摄视频' : '还没有拍摄视频' }}　<RouterLink :to="shoot(current?.key)">去拍摄</RouterLink></p>
</template>

<style scoped>
.film-selection { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:16px }
article { display:grid; min-width:0; align-content:start; gap:8px; overflow-wrap:anywhere }
article :deep(.project-media.thumbnail) { aspect-ratio:16/9 }
@media(max-width:900px){ .film-selection { grid-template-columns:repeat(2,minmax(0,1fr)) } }
@media(max-width:600px){ .film-selection { grid-template-columns:1fr } }
</style>
