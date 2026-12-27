<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import ProjectMedia from '../ProjectMedia.vue'
import { useHost } from '../../platform/host'
import { useOriginalDownload } from '../../platform/original-download'
import { ProjectReader } from '../../platform/project-reader'
import type { CreativeVideoContent } from '../../platform/project-content'
import {
  createProjectEditor,
  exportAspects,
  verifyEditReadback,
  type ExportAspect,
} from '../../platform/project-edit'

const props = defineProps<{
  reader: ProjectReader
  edit: CreativeVideoContent['edits'][number]
  title: string
}>()
const emit = defineEmits<{ saved: [revision: string] }>()
const project = props.reader.project!
const work = props.reader.content!.creative_video!
const { appSDK } = useHost()
const enabled =
  project.can_write && project.head_revision_id === project.revision_id && !project.production_phase
const outputs = computed(() =>
  work.packages
    .filter((p) => p.edit_key === props.edit.key)
    .map((pack) => ({
      pack,
      variant: work.delivery_variants.find((v) => v.key === pack.variant_key),
    }))
    .reverse(),
)
const selected = ref('')
const active = computed(() => outputs.value.find((o) => o.pack.key === selected.value) || outputs.value[0])
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload()
watch(() => active.value?.pack.media_file_id, cancelDownload)
const aspect = ref<ExportAspect>('original')
const busy = ref(false),
  message = ref(''),
  pending = ref(false)
let editor: ReturnType<typeof createProjectEditor> | undefined
let alive = true
if (project.can_write) {
  try {
    editor = createProjectEditor(appSDK, window.localStorage, project.project_id, 'export')
    pending.value = !!editor.pending()
  } catch {
    message.value = '无法读取导出记录，请检查浏览器存储。'
  }
}
const pendingLabel = computed(() => {
  if (!pending.value) return ''
  const op = editor?.pending()?.request.changes.creative_export
  if (!op) return ''
  const i = work.edits.findIndex((e) => e.key === op.edit_key)
  return (i >= 0 ? '方案 ' + (i + 1) : '原剪辑') + ' · ' + exportAspects[op.aspect]
})
async function generate() {
  const job = editor
  if (!job || busy.value || !alive) return
  busy.value = true
  message.value = ''
  try {
    let result
    const prior = job.pending()
    if (prior) {
      const stale = project.head_revision_id !== prior.request.expected_revision_id
      try {
        result = await job.status(stale)
      } catch (e) {
        if (!enabled || stale || !(e instanceof Error) || e.name !== 'EditNotReceived') throw e
        result = await job.submit()
      }
      if (result.state === 'preparing' && !stale && enabled) result = await job.submit()
    } else {
      if (!enabled) throw Error('请返回可编辑的当前修订。')
      await job.begin(project.revision_id, {
        creative_export: { edit_key: props.edit.key, aspect: aspect.value },
      })
      result = await job.submit()
    }
    if (result.state !== 'committed' || !result.revision) throw Error('成片尚未确认，请查询原单。')
    const verified = new ProjectReader(project.project_id, result.revision)
    try {
      await verified.load()
      await verifyEditReadback(job.pending()!.request, verified.project!, (id) => verified.document(id))
    } finally {
      verified.dispose()
    }
    if (!alive) return
    await job.clearTerminal()
    emit('saved', result.revision)
  } catch (e) {
    if (!alive) return
    const state = job.state()
    if (state === 'failed' || state === 'conflict') {
      message.value =
        state === 'conflict'
          ? '项目已更新，请刷新后核对剪辑。'
          : '导出失败，请检查原片、时长、剪点与配乐授权。旧版已保留。'
      await job.clearTerminal().catch(() => {
        message.value += ' 请保留原单。'
      })
    } else message.value = e instanceof Error ? e.message : '导出尚未确认，请恢复原单。'
  } finally {
    if (alive) {
      pending.value = !!job.pending()
      busy.value = false
    }
  }
}
onBeforeUnmount(() => {
  alive = false
  editor?.dispose()
})
</script>
<template>
  <section class="export">
    <div v-if="enabled || pending" class="controls">
      <template v-if="pending"
        ><span>{{ pendingLabel }}</span
        ><button class="btn" :disabled="busy" @click="generate">恢复导出</button></template
      >
      <template v-else>
        <label
          >输出画幅<select v-model="aspect" :disabled="busy">
            <option v-for="(name, key) in exportAspects" :key="key" :value="key">{{ name }}</option>
          </select></label
        >
        <button data-testid="export-cut" class="btn primary" :disabled="!editor || busy" @click="generate">
          生成成片
        </button>
      </template>
    </div>
    <p v-if="busy" role="status">正在核对剪辑与成片…</p>
    <p v-else-if="enabled && !pending" class="muted">
      {{ title }} · 等比补边，保留原声{{ edit.music_source ? '，混入已授权配乐' : '' }}。最多 12 段，共 120
      秒。导出只新增候选。
    </p>
    <p v-if="message" role="alert">{{ message }}</p>
    <template v-if="active">
      <label v-if="outputs.length > 1"
        >成片版本<select
          data-testid="export-version"
          :value="active.pack.key"
          @change="selected = ($event.target as HTMLSelectElement).value"
        >
          <option v-for="(output, i) in outputs" :key="output.pack.key" :value="output.pack.key">
            第 {{ outputs.length - i }} 版 · {{ output.variant?.width }} × {{ output.variant?.height }}
          </option>
        </select></label
      >
      <div class="controls">
        <strong data-testid="export-info"
          >成片 · {{ active.variant?.width }} × {{ active.variant?.height }} ·
          {{ active.variant?.target_frames }} 帧</strong
        >
        <button
          class="btn"
          data-testid="download-export"
          :disabled="downloading"
          @click="downloadOriginal(reader, active.pack.media_file_id)"
        >
          {{ downloading ? '正在取回…' : '下载成片' }}
        </button>
      </div>
      <p v-if="downloadProblem" role="alert">{{ downloadProblem }}</p>
      <ProjectMedia
        :key="active.pack.media_file_id"
        :reader="reader"
        :file-id="active.pack.media_file_id"
        kind="video"
        label="成片"
      />
    </template>
  </section>
</template>
<style scoped>
.export {
  display: grid;
  min-width: 0;
  gap: 10px;
}
.controls,
label {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
select {
  max-width: 100%;
  padding: 8px;
  color: inherit;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 6px;
}
p {
  margin: 0;
}
</style>
