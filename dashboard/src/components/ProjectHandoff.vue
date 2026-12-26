<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { collectProjects } from '../platform/project-management'
import { callTool } from '../platform/mcp'
import {
  ProjectReader,
  isProjectID,
  type ProjectItem,
  type ProjectOpen,
  type SourceWork,
} from '../platform/project-reader'
import { mediaKind, workbench, type WorkField, type WorkbenchChange } from '../platform/workbench'
import CreateProjectPage from '../pages/CreateProjectPage.vue'
import ProjectMedia from './ProjectMedia.vue'

const props = defineProps<{
  project: ProjectOpen
  object: string
  fields: Record<string, WorkField>
  disabled: boolean
}>()
const emit = defineEmits<{ record: [ops: WorkbenchChange[]] }>()
const script = computed(() => props.project.manifest.category === 'script')
const target = computed(() => (script.value ? 'ai_short_drama' : 'creative_video'))
const source = computed(() => props.project.manifest.extensions?.['studio.source_work'] as SourceWork | undefined)
const ready = computed(() => (script.value ? finalized(props.fields) : !!audio(props.project, props.fields)))
const dialog = ref<HTMLDialogElement>(),
  creating = ref(false),
  busy = ref(false),
  loading = ref(false),
  failed = ref(false)
const destinations = ref<ProjectItem[]>([])
const original = shallowRef<ProjectReader>()
const originalFields = shallowRef<Record<string, WorkField>>()
function finalized(fields: Record<string, WorkField>) {
  return fields.final?.human && fields.prompt?.value.trim() && fields.final.value === fields.prompt.version
}
function audio(project: ProjectOpen, fields: Record<string, WorkField>) {
  const selected = fields.selected
  return (
    selected?.human &&
    project.manifest.files.find(
      (f) =>
        f.file_id === selected.value &&
        f.content_ref.version_id === selected.file_version &&
        mediaKind(f.path) === 'audio',
    )
  )
}
function confirmDraft() {
  if (
    props.disabled ||
    !props.fields.prompt?.value.trim() ||
    !window.confirm('确认将这版正文定稿？后续改稿不会改变已交接的版本。')
  )
    return
  emit('record', [
    {
      object: props.object,
      field: 'final',
      action: 'edit',
      base: props.fields.final?.version,
      value: props.fields.prompt.version,
    },
  ])
}
const retry = ref(0)
watch(
  [
    () => props.project.project_id,
    () => props.object,
    () => props.fields.final?.version,
    () => props.fields.selected?.version,
    retry,
  ],
  async (_, __, cleanup) => {
    let active = true
    let reader: ProjectReader | undefined
    cleanup(() => {
      active = false
      reader?.dispose()
    })
    original.value = undefined
    originalFields.value = undefined
    destinations.value = []
    failed.value = false
    loading.value = true
    try {
      const ref = source.value
      if (ref) {
        if (!isProjectID(ref.project_id) || !isProjectID(ref.revision_id) || !ref.object) throw Error()
        reader = new ProjectReader(ref.project_id, ref.revision_id)
        await reader.load()
        if (!active) return
        const project = reader.project!
        const row = workbench(project)[ref.object]
        if (
          !row ||
          !(
            (project.manifest.category === 'script' &&
              props.project.manifest.category === 'ai_short_drama' &&
              finalized(row)) ||
            (project.manifest.category === 'music' &&
              props.project.manifest.category === 'creative_video' &&
              audio(project, row))
          )
        )
          throw Error()
        original.value = reader
        originalFields.value = row
      } else {
        const items = await collectProjects(
          target.value,
          (args) => callTool('project.list', args),
          () => active,
        )
        if (active)
          destinations.value = items.filter(
            (p) => p.source_work?.project_id === props.project.project_id && p.source_work.object === props.object,
          )
      }
    } catch {
      if (active) failed.value = true
    } finally {
      if (active) loading.value = false
    }
  },
  { immediate: true },
)
function denyOriginal() {
  original.value?.dispose()
  original.value = undefined
  originalFields.value = undefined
  failed.value = true
}
function beginHandoff() {
  if (props.disabled || !ready.value || loading.value || failed.value) return
  creating.value = true
  dialog.value?.showModal()
}
function close() {
  if (!busy.value) {
    dialog.value?.close()
    creating.value = false
    retry.value++
  }
}
</script>
<template>
  <div class="handoff">
    <span v-if="loading">正在核对关联作品…</span>
    <span v-else-if="failed"
      >暂时无法读取{{ source ? '原作的固定版本，请检查原作权限' : '关联作品' }}。<button
        class="btn"
        @click="retry++"
      >
        重试
      </button></span
    >
    <details v-else-if="original && originalFields">
      <summary>制作来源 · {{ original.project?.manifest.name }} · 固定版本</summary>
      <template v-if="original.project?.manifest.category === 'script'">
        <p v-if="originalFields.characters?.value">人物小传　{{ originalFields.characters.value }}</p>
        <p>{{ originalFields.prompt.value }}</p>
      </template>
      <ProjectMedia
        v-else
        :reader="original"
        :file-id="originalFields.selected.value"
        kind="audio"
        label="选用音频"
        @denied="denyOriginal"
      />
    </details>
    <template v-else-if="!source">
      <RouterLink
        v-for="item in destinations"
        :key="item.project_id"
        class="btn"
        :to="{ path: '/projects', query: { category: target, project: item.project_id, tab: 'desk' } }"
        >打开{{ script ? '影视剧' : ' MV' }} · {{ item.name }}</RouterLink
      >
      <button
        v-if="ready && (!script || !destinations.length)"
        class="btn"
        :disabled="disabled"
        @click="beginHandoff"
      >
        {{ script ? '用定稿创建影视剧' : destinations.length ? '再制作一个 MV' : '用选中音频制作 MV' }}
      </button>
    </template>
    <button
      v-if="script && !ready && fields.prompt?.value.trim()"
      class="btn"
      :disabled="disabled"
      @click="confirmDraft"
    >
      确认定稿
    </button>
    <dialog ref="dialog" @cancel.prevent="close">
      <button class="btn close" :disabled="busy" @click="close">关闭</button>
      <CreateProjectPage
        v-if="creating"
        modal
        :initial-category="target"
        :source-work="{ project_id: project.project_id, revision_id: project.revision_id, object }"
        @busy="busy = $event"
        @close="close"
      />
    </dialog>
  </div>
</template>
<style scoped>
.handoff {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.handoff:has(> dialog:only-child:not([open])) {
  display: none;
}
summary {
  cursor: pointer;
}
p {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  line-height: 1.8;
}
dialog {
  color: var(--ink);
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: 12px;
  margin: auto;
  padding: 24px;
  width: min(740px, 94vw);
  max-height: 90vh;
}
dialog::backdrop {
  background: #0008;
}
.close {
  float: right;
}
</style>
