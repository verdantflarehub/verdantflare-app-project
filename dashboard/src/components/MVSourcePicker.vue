<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { collectProjects } from '../platform/project-management'
import { callTool } from '../platform/mcp'
import { ProjectReader, type ProjectItem, type SourceWork } from '../platform/project-reader'
import { selectedAudio, workbench } from '../platform/workbench'
import ProjectMedia from './ProjectMedia.vue'

const props = defineProps<{ disabled: boolean }>()
const emit = defineEmits<{ pick: [source?: SourceWork] }>()
const projects = ref<ProjectItem[]>([])
const selected = ref(''),
  track = ref(''),
  retry = ref(0)
const reader = shallowRef<ProjectReader>()
const loading = ref(false),
  problem = ref('')
const tracks = computed(() => {
  const project = reader.value?.project
  if (!project) return []
  return Object.entries(workbench(project)).flatMap(([key, row]) => {
    const file = selectedAudio(project, row)
    return file ? [{ key, file, label: row.title?.value || file.path }] : []
  })
})
const current = computed(() => tracks.value.find((t) => t.key === track.value))
watch(
  [selected, retry],
  async ([projectId], _, cleanup) => {
    let active = true
    let source: ProjectReader | undefined
    cleanup(() => {
      active = false
      source?.dispose()
    })
    track.value = ''
    reader.value = undefined
    emit('pick')
    problem.value = ''
    loading.value = true
    try {
      if (!projectId) {
        const all = await collectProjects(
          'music',
          (args) => callTool('project.list', args),
          () => active,
        )
        if (active) projects.value = all
        return
      }
      const item = projects.value.find((p) => p.project_id === projectId)
      if (!item) throw Error()
      source = new ProjectReader(item.project_id, item.head_revision_id)
      await source.load()
      if (!active) return
      const project = source.project!
      if (project.manifest.category !== 'music') throw Error()
      workbench(project)
      reader.value = source
    } catch {
      if (active)
        problem.value = projectId ? '暂时无法读取所选歌曲，请重新核对来源。' : '暂时无法读取音乐项目。'
    } finally {
      if (active) loading.value = false
    }
  },
  { immediate: true, flush: 'sync' },
)
function choose(key: string) {
  if (props.disabled) return
  track.value = key
  const item = current.value,
    project = reader.value?.project
  if (!item || !project) return emit('pick')
  emit('pick', { project_id: project.project_id, revision_id: project.revision_id, object: item.key })
}
function denied() {
  reader.value?.dispose()
  reader.value = undefined
  emit('pick')
  problem.value = '无法读取所选音频，请检查来源权限。'
}
</script>
<template>
  <label
    >音乐项目
    <select data-testid="mv-source-project" v-model="selected" :disabled="disabled">
      <option value="">选择项目</option>
      <option v-for="item in projects" :key="item.project_id" :value="item.project_id">
        {{ item.name }}
      </option>
    </select>
  </label>
  <p v-if="problem" role="alert">
    {{ problem }} <button class="btn" type="button" :disabled="disabled" @click="retry++">重试</button>
  </p>
  <p v-else-if="loading" role="status">正在核对音源…</p>
  <p v-else-if="!projects.length">暂无可访问的音乐项目。</p>
  <template v-else-if="reader">
    <label v-if="tracks.length"
      >选用音频
      <select
        data-testid="mv-source-track"
        :value="track"
        :disabled="disabled"
        @change="choose(($event.target as HTMLSelectElement).value)"
      >
        <option value="">选择曲目并试听</option>
        <option v-for="item in tracks" :key="item.key" :value="item.key">{{ item.label }}</option>
      </select>
    </label>
    <p v-else>请先在音乐工作台选用一个音频版本。</p>
    <template v-if="current">
      <ProjectMedia
        :key="current.key"
        :reader="reader"
        :file-id="current.file.file_id"
        kind="audio"
        :label="current.label"
        @denied="denied"
      />
      <p>本片使用「{{ current.file.path }}」的固定版本。之后改选歌曲不会更换本片音源。</p>
    </template>
  </template>
</template>
<style scoped>
label {
  display: grid;
  gap: 8px;
  color: var(--muted);
  margin-top: 12px;
}
select {
  width: 100%;
  max-width: 680px;
  color: var(--ink);
  background: var(--subtle);
  border: 1px solid var(--line);
  border-radius: 7px;
  padding: 9px 12px;
}
p {
  color: var(--muted);
  margin: 10px 0;
  overflow-wrap: anywhere;
}
</style>
