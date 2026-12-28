<script setup lang="ts">
import { computed, ref, shallowRef, watch, onBeforeUnmount } from 'vue'
import { collectProjects } from '../platform/project-management'
import { callTool } from '../platform/mcp'
import {
  ProjectReader,
  isProjectID,
  type ProjectItem,
  type ProjectOpen,
  type SourceWork,
} from '../platform/project-reader'
import { selectedAudio, workbench, type WorkField, type WorkbenchChange } from '../platform/workbench'
import CreateProjectPage from '../pages/CreateProjectPage.vue'
import ProjectMedia from './ProjectMedia.vue'
import MVAudioComparison from './MVAudioComparison.vue'
import type { MVAudioChange } from '../platform/project-edit'
import { useHost } from '../platform/host'

const props = defineProps<{
  project: ProjectOpen
  object: string
  fields: Record<string, WorkField>
  disabled: boolean
  previewFile?: string
  comparingTrack?: boolean
  audioLabel?: string
  shots?: string[]
  editCount?: number
}>()
const emit = defineEmits<{ record: [ops: WorkbenchChange[]]; replaceAudio: [change: MVAudioChange] }>()
const comparing = ref(false)
const hidden = ref(false)
function toggleSource(event: Event) {
  if (!(event.currentTarget as HTMLDetailsElement).open) comparing.value = false
}
const script = computed(() => props.project.manifest.category === 'script')
const target = computed(() => (script.value ? 'ai_short_drama' : 'creative_video'))
const source = computed(
  () => props.project.manifest.extensions?.['studio.source_work'] as SourceWork | undefined,
)
const off = useHost().appSDK.lifecycle.subscribe(e => {
  if (!source.value) return
  if (e === 'hidden' || e === 'dispose') hidden.value = true
  if (e === 'active') hidden.value = false
})
onBeforeUnmount(off)
const audio = computed(() => selectedAudio(props.project, props.fields))
const previewingOther = computed(() => !!audio.value && !!props.previewFile && props.previewFile !== audio.value.file_id)
const ready = computed(() =>
  script.value ? finalized(props.fields) : !!audio.value && !props.comparingTrack && !previewingOther.value,
)
const dialog = ref<HTMLDialogElement>(),
  creating = ref(false),
  busy = ref(false),
  loading = ref(false),
  failed = ref(false)
const destinations = ref<ProjectItem[]>([])
const alreadyProduced = ref(false)
const versionUnknown = ref(false)
const latest = shallowRef<Record<string, WorkField>>()
const checking = ref(false)
const updated = ref(false)
const differences = computed(() => {
  if (!latest.value || !originalFields.value) return []
  return [
    ['characters', '人物小传'],
    ['scenes', '分场'],
    ['prompt', '正文'],
  ].flatMap(([field, label]) => {
    const before = originalFields.value?.[field]?.value || ''
    const after = latest.value?.[field]?.value || ''
    return before === after ? [] : [{ label, before, after }]
  })
})
const original = shallowRef<ProjectReader>()
const originalFields = shallowRef<Record<string, WorkField>>()
function finalized(fields: Record<string, WorkField>) {
  return fields.final?.human && fields.prompt?.value.trim() && fields.final.value === fields.prompt.version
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
let checkingReader: ProjectReader | undefined
async function compareScript() {
  const ref = source.value
  if (!ref || checking.value || original.value?.project?.manifest.category !== 'script') return
  const current = (checkingReader = new ProjectReader(ref.project_id))
  checking.value = true
  try {
    await current.load()
    if (current !== checkingReader) return
    const row = workbench(current.project!)[ref.object]
    if (current.project!.manifest.category !== 'script' || !row) throw Error()
    latest.value = row
  } catch {
    if (current === checkingReader) denyOriginal()
  } finally {
    current.dispose()
    if (current === checkingReader) {
      checkingReader = undefined
      checking.value = false
    }
  }
}
const retry = ref(0)
watch(
  [
    () => props.project.project_id,
    () => props.project.revision_id,
    () => props.object,
    () => props.fields.final?.version,
    () => props.fields.prompt?.version,
    () => props.fields.selected?.version,
    retry,
    hidden,
  ],
  async (_, __, cleanup) => {
    let active = true
    let reader: ProjectReader | undefined
    cleanup(() => {
      active = false
      reader?.dispose()
      checkingReader?.dispose()
      checkingReader = undefined
    })
    comparing.value = false
    original.value = undefined
    originalFields.value = undefined
    destinations.value = []
    alreadyProduced.value = false
    versionUnknown.value = false
    latest.value = undefined
    checking.value = false
    updated.value = false
    failed.value = false
    if (hidden.value) return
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
              props.project.manifest.extensions?.['studio.production_format'] === 'mv' &&
              selectedAudio(project, row))
          )
        )
          throw Error()
        original.value = reader
        originalFields.value = row
        updated.value = !!project.head_revision_id && project.head_revision_id !== project.revision_id
      } else {
        const items = await collectProjects(
          target.value,
          (args) => callTool('project.list', args),
          () => active,
        )
        if (!active) return
        destinations.value = items.filter(
          (p) =>
            p.source_work?.project_id === props.project.project_id && p.source_work.object === props.object,
        )
        // A change in a different draft advances the project revision without
        // changing this script. Compare the fixed text's version, not just the project head.
        if (script.value && ready.value) {
          const revisions = new Set(destinations.value.map((item) => item.source_work!.revision_id))
          if (revisions.has(props.project.revision_id)) {
            alreadyProduced.value = true
            return
          }
          for (const revision of revisions) {
            if (!active) return
            reader = new ProjectReader(props.project.project_id, revision)
            try {
              if (!isProjectID(revision)) throw Error()
              await reader.load()
              if (!active) return
              const row = workbench(reader.project!)[props.object]
              if (reader.project!.manifest.category !== 'script' || !row || !finalized(row)) throw Error()
              if (row.prompt.version === props.fields.prompt.version) {
                alreadyProduced.value = true
                break
              }
            } catch {
              if (active) versionUnknown.value = true
            } finally {
              reader.dispose()
              reader = undefined
            }
          }
        }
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
  latest.value = undefined
  original.value?.dispose()
  original.value = undefined
  originalFields.value = undefined
  failed.value = true
}
function beginHandoff() {
  if (
    props.disabled ||
    !ready.value ||
    loading.value ||
    failed.value ||
    alreadyProduced.value ||
    versionUnknown.value ||
    creating.value
  )
    return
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
  <div v-if="!hidden" class="handoff">
    <span v-if="loading">正在核对关联作品…</span>
    <span v-else-if="failed"
      >暂时无法读取{{ source ? '原作的固定版本，请检查原作权限' : '关联作品' }}。<button
        class="btn"
        @click="retry++"
      >
        重试
      </button></span
    >
    <details v-else-if="original && originalFields" @toggle="toggleSource">
      <summary>
        制作来源 · {{ original.project?.manifest.name
        }}<template v-if="originalFields.title?.value"> · {{ originalFields.title.value }}</template> ·
        固定版本
      </summary>
      <template v-if="original.project?.manifest.category === 'script'">
        <p v-if="originalFields.characters?.value">人物小传　{{ originalFields.characters.value }}</p>
        <p v-if="originalFields.scenes?.value">分场　{{ originalFields.scenes.value }}</p>
        <p>{{ originalFields.prompt.value }}</p>
        <button
          v-if="updated && !latest"
          type="button"
          class="btn"
          data-testid="compare-script"
          :disabled="checking"
          @click="compareScript"
        >
          {{ checking ? '正在读取…' : '核对最新稿' }}
        </button>
        <template v-if="latest">
          <p v-if="!differences.length">本稿正文、分场和人物没有变化。</p>
          <template v-else>
            <p>
              {{
                finalized(latest) ? '有新版定稿' : '当前稿尚未定稿'
              }}。本片仍使用原版，请核对涉及的场次和镜头。
            </p>
            <details v-for="diff in differences" :key="diff.label">
              <summary>{{ diff.label }}变化</summary>
              <p>本片使用　{{ diff.before || '（空）' }}</p>
              <p>最新稿　{{ diff.after || '（空）' }}</p>
            </details>
          </template>
        </template>
      </template>
      <MVAudioComparison
        v-else-if="comparing && source"
        :source="source"
        :disabled="disabled"
        :shots="shots || []"
        :edit-count="editCount || 0"
        @confirm="emit('replaceAudio', $event)"
        @cancel="comparing = false"
        @denied="denyOriginal"
      />
      <template v-else>
        <ProjectMedia
          :reader="original"
          :file-id="originalFields.selected.value"
          kind="audio"
          label="选用音频"
          @denied="denyOriginal"
        />
        <button
          v-if="updated && project.can_write && !project.production_phase && project.head_revision_id === project.revision_id"
          class="btn" type="button" data-testid="replace-audio" :disabled="disabled" @click="comparing = true"
        >更换音源</button>
      </template>
      <RouterLink
        v-if="source"
        :to="{
          path: '/projects',
          query: {
            category: original.project?.manifest.category,
            project: source.project_id,
            tab: 'desk',
            target: source.object,
          },
        }"
      >
        {{ original.project?.manifest.category === 'music' ? '返回歌曲工作台' : '打开剧本工作稿' }}
      </RouterLink>
    </details>
    <template v-else-if="!source">
      <RouterLink
        v-for="item in destinations"
        :key="item.project_id"
        class="btn"
        :to="{ path: '/projects', query: { category: target, project: item.project_id, tab: 'desk' } }"
        >打开{{ script ? '影视剧' : ' MV' }} · {{ item.name }}</RouterLink
      >
      <span v-if="previewingOther && !comparingTrack" role="status">正在预览其他版本。制作 MV 前请回到已选版，或先选用当前版本。</span>
      <span v-if="versionUnknown && !alreadyProduced"
        >关联定稿暂时无法核对。<button class="btn" @click="retry++">重试</button></span
      >
      <button
        v-if="ready && !alreadyProduced && !versionUnknown"
        data-testid="begin-handoff"
        class="btn"
        :disabled="disabled"
        @click="beginHandoff"
      >
        {{
          script
            ? destinations.length
              ? '用新版定稿创建影视剧'
              : '用定稿创建影视剧'
            : destinations.length
              ? '再制作一个 MV'
              : '用选中音频制作 MV'
        }}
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
        :source-label="audio ? audioLabel || [fields.title?.value || project.manifest.name, audio.path].join(' · ') : undefined"
        :source-unavailable="!ready || disabled"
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
details { min-width: 0; width: 100%; overflow-wrap: anywhere; }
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
