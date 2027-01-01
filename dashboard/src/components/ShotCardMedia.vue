<script setup lang="ts">
import { computed } from 'vue'
import type { ProjectReader } from '../platform/project-reader'
import type { FilmSource } from '../platform/shot-video-time'
import { useShotFilms } from '../platform/use-shot-films'
import type { ProjectFile } from '../platform/project-content'
import ProjectMedia from './ProjectMedia.vue'
import ShotRunVideo from './drama/ShotRunVideo.vue'

const props = defineProps<{reader:ProjectReader; files:Map<string,ProjectFile>; source:FilmSource; fallback:string; poster?:string|null; label:string}>()
const emit = defineEmits<{ denied:[] }>()
const project = computed(() => props.reader.project!)
const { latest, extra, hold } = useShotFilms(() => project.value, () => props.files, () => props.source)
const range=computed(()=>props.source.ranges?.find(r=>r.file===(latest.value || props.fallback)))
</script>
<template>
  <ShotRunVideo v-if="latest === 'run' && extra" compact :project="project" :task="extra.run" :artifact="extra.artifact" :label="label">
    <ProjectMedia v-if="poster" inert :reader="reader" :file-id="poster" kind="image" thumbnail contain :label="label + ' · 分镜参考'"/>
  </ShotRunVideo>
  <ProjectMedia v-else :reader="reader" :file-id="latest || fallback" kind="video" thumbnail contain :poster-frame="poster" :label="range?.label || label"
    @click.capture="hold" @play.capture="hold" @denied="emit('denied')"/>
  <small v-if="range">{{ range.label }}</small>
</template>
