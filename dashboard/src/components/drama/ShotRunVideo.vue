<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useHost } from '../../platform/host'
import { controlledContentPath, verifiedMediaBlob } from '../../platform/project-reader'
import type { ProjectOpen } from '../../platform/project-content'

const props = defineProps<{ project: ProjectOpen; task: string; artifact?:string; excluded?:string[]; label: string; compact?: boolean }>()
const { appSDK } = useHost()
const player = ref<HTMLVideoElement>()
const src = ref(''), error = ref(''), busy = ref(false)
let request: AbortController | undefined

function reset() {
  request?.abort()
  request = undefined
  if (src.value) URL.revokeObjectURL(src.value)
  src.value = error.value = ''
  busy.value = false
}
watch([() => props.project, () => props.task, () => props.artifact], (_, __, cleanup) => cleanup(reset), { immediate: true, flush: 'sync' })

// The session handle is for a complete download. Browsers send Range requests
// for a direct <video src>, so verify the bytes first, only on explicit play.
async function play() {
  if (busy.value) return
  reset()
  busy.value = true
  const { signal } = request = new AbortController()
  try {
    const r = await appSDK.capabilities.call('artifact.read', {
      mode: 'download', project_video_run_id: props.task, project_id: props.project.project_id,
      project_revision_id: props.project.revision_id
    }, { signal }) as Record<string, unknown>
    if (signal.aborted) return
    if (r?.status !== 'hit' || (props.artifact && r.artifact_id !== props.artifact) || r.mime !== 'video/mp4' || typeof r.content_path !== 'string' ||
        !r.content_path.startsWith('/studio/dashboards/') || typeof r.artifact_id !== 'string' ||
        !/^vfa1_[0-9a-f-]{36}$/.test(r.artifact_id) || props.excluded?.includes(r.artifact_id.slice(5)) || typeof r.sha256 !== 'string' || !/^[a-f0-9]{64}$/.test(r.sha256) ||
        typeof r.size !== 'number' || !Number.isSafeInteger(r.size) || r.size <= 0) throw Error()
    if (r.size > 128 * 1024 * 1024) {
      error.value = '视频超过 128 MB，无法预览'
      return
    }
    const response = await fetch(controlledContentPath(r.content_path), {
      credentials: 'same-origin', redirect: 'error', cache: 'no-store', signal
    })
    if (response.status !== 200 || response.headers.get('Content-Type')?.split(';')[0] !== r.mime) throw Error()
    const blob = await verifiedMediaBlob(response, {size: r.size, sha256: r.sha256}, r.mime)
    if (signal.aborted) return
    src.value = URL.createObjectURL(blob)
    await nextTick()
    if (!signal.aborted) await player.value?.play().catch(() => {}) // Native controls remain available.
  } catch {
    if (!signal.aborted) error.value = '视频暂不可用，重试'
  } finally {
    if (!signal.aborted) busy.value = false
  }
}
</script>
<template>
  <div class="shot-run" :class="{compact}">
    <video v-if="src && !error" ref="player" :src="src" controls playsinline :aria-label="label" @error="error='视频解码失败，重试'"/>
    <template v-else>
      <slot/>
      <button type="button" :disabled="busy" @click.stop="play">{{ busy ? '正在载入…' : error || '▶ 播放视频' }}</button>
    </template>
  </div>
</template>
<style scoped>
.shot-run {position:relative;min-width:0;min-height:100px;display:grid;place-items:center;background:#111;border-radius:10px;overflow:hidden}
video {display:block;width:100%;max-height:54vh;aspect-ratio:16/9;object-fit:contain}
button {position:absolute;z-index:1;padding:10px 18px;border:1px solid #ffffff70;border-radius:24px;color:white;background:#111c;cursor:pointer;font:inherit}
.compact {width:100%;aspect-ratio:16/9}.compact video {max-height:30vh}
</style>
