<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { musicDestinations, type Destination } from '../platform/music-uses'
import type { ProjectReader } from '../platform/project-reader'
import { workbench, workObjects } from '../platform/workbench'
import { projectAssets } from '../platform/workbench-assets'

const props = defineProps<{ reader: ProjectReader; fileId: string }>()
const open = ref(false)
const retry = ref(0)
const loading = ref(false)
const incomplete = ref(false)
const uses = shallowRef<Destination[]>([])
const local = computed(() => {
  const { project, content } = props.reader
  if (!open.value || !project) return []
  const board = workbench(project)
  const rows = projectAssets(project, content, board, workObjects(content, board, '曲目'))
  return rows.find(row => row.file?.file_id === props.fileId)?.uses || []
})

watch(
  [open, () => props.reader, () => props.fileId, retry],
  async ([expanded, reader, file], _, cleanup) => {
    uses.value = []
    incomplete.value = false
    loading.value = expanded
    if (!expanded) return
    const controller = new AbortController()
    cleanup(() => controller.abort())
    const active = () => !controller.signal.aborted
    try {
      const result = await musicDestinations(reader, active, controller.signal)
      if (!active()) return
      uses.value = result.links.get(file) || []
      incomplete.value = result.incomplete
    } catch {
      if (active()) incomplete.value = true
    } finally {
      if (active()) loading.value = false
    }
  },
)
</script>

<template>
  <details
    class="music-usage"
    data-testid="music-usage"
    @toggle="open = ($event.currentTarget as HTMLDetailsElement).open"
  >
    <summary>这版音频的使用位置</summary>
    <div v-if="open" class="locations">
      <span v-for="(item, index) in local" :key="index">本项目 · {{ item.label }}</span>
      <span v-if="loading" role="status">正在核对关联作品…</span>
      <span v-else-if="incomplete" role="status">
        {{ uses.length ? '部分关联作品暂时无法核对。' : '暂时无法核对关联作品。' }}
        <button type="button" class="btn" data-testid="retry-usage" @click="retry++">重试</button>
      </span>
      <span v-else-if="!uses.length">可查看的其他作品中未找到这版音频。</span>
      <RouterLink v-for="use in uses" :key="use.key" :to="use.to">{{ use.label }} ›</RouterLink>
    </div>
  </details>
</template>

<style scoped>
.music-usage {
  min-width: 0;
  overflow-wrap: anywhere;
  font-size: 14px;
}
summary { cursor: pointer; padding: 6px 0; }
.locations { display: grid; gap: 10px; padding: 8px 0; color: var(--muted); }
.locations a { color: var(--ink); text-decoration: underline; text-underline-offset: 3px; }
</style>
