<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ProjectReader } from '../platform/project-reader'
import { characterCandidateReferences } from '../platform/project-source'
import {
  createCharacterReviewController,
  type BridgeOpState,
  type BridgeProjectSnapshot,
  type CharacterReviewIntent,
  type PendingOwnership,
} from '../platform/character-bridge'
import { useHost } from '../platform/host'
import ProjectMedia from './ProjectMedia.vue'

const props = defineProps<{
  reader: ProjectReader
}>()

const emit = defineEmits<{
  close: []
  reviewed: [revision: string]
}>()

const { appSDK, dashboardHost } = useHost()
const project = computed(() => props.reader.project!)
const candidates = computed(() => characterCandidateReferences(project.value, props.reader.content))
const dialog = ref<HTMLDialogElement>()
const selectedIds = ref<string[]>(candidates.value.filter(c => !c.approved).map(c => c.file_id))
const basisText = ref('')
const busy = ref(false)
const hidden = ref(false)
const error = ref('')
const state = ref<BridgeOpState>('unknown')
const pendingStatus = ref<PendingOwnership>('none')
const ownedIntent = ref<CharacterReviewIntent | undefined>()
const foreignMessage = ref('')

let alive = true
let controller: ReturnType<typeof createCharacterReviewController> | undefined
const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : undefined

async function loadProjectSnapshot(projectId: string, revisionId?: string): Promise<BridgeProjectSnapshot> {
  const reader = new ProjectReader(projectId, revisionId)
  try {
    await reader.load()
    if (!reader.project) throw new Error('无法读取目标项目修订。')
    return {
      project: reader.project,
      content: reader.content,
      document: id => reader.document(id),
      dispose: () => reader.dispose(),
    }
  } catch (cause) {
    reader.dispose()
    throw cause
  }
}

try {
  controller = createCharacterReviewController(appSDK, window.localStorage, {
    projectId: project.value.project_id,
    expectedRevisionId: project.value.revision_id,
    loadProject: loadProjectSnapshot,
  })
} catch (cause) {
  error.value = cause instanceof Error ? cause.message : String(cause)
}

watch(candidates, next => {
  if (pendingStatus.value === 'owned') return
  const valid = new Set(next.map(c => c.file_id))
  selectedIds.value = selectedIds.value.filter(id => valid.has(id))
})

function toggleFile(id: string) {
  if (selectedIds.value.includes(id)) selectedIds.value = selectedIds.value.filter(x => x !== id)
  else selectedIds.value = [...selectedIds.value, id]
}

async function sync() {
  if (!controller || !alive) return
  try {
    const inspected = await controller.inspect()
    if (!alive) return
    pendingStatus.value = inspected.status
    state.value = inspected.state
    ownedIntent.value = inspected.intent
    foreignMessage.value = inspected.status === 'foreign' ? (inspected.message || '当前角色项目存在其他未确认审定提交，已保留原记录。') : ''
    if (inspected.status === 'owned' && inspected.intent) {
      selectedIds.value = [...inspected.intent.fileIds]
      basisText.value = inspected.intent.basisText
    }
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : String(cause)
  }
}

async function submit(statusOnly = false) {
  if (!controller || busy.value || hidden.value) return
  busy.value = true
  error.value = ''
  dashboardHost.setDirty(true)
  try {
    await sync()
    if (pendingStatus.value === 'foreign') {
      throw new Error(foreignMessage.value)
    }
    const res = pendingStatus.value === 'owned'
      ? await controller.recover(statusOnly)
      : await controller.submit({
        project: project.value,
        fileIds: selectedIds.value,
        basisText: basisText.value,
        statusOnly,
      })
    state.value = res.state
    if (res.state === 'committed' && res.revision) {
      if (alive) {
        dashboardHost.setDirty(false)
        emit('reviewed', res.revision)
      }
    }
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : '审定提交未确认，原请求已保留。'
  } finally {
    if (alive) {
      await sync()
      busy.value = false
      dashboardHost.setDirty(false)
    }
  }
}

async function clearFailed() {
  if (!controller || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await controller.clearOwnedFailed()
    await sync()
    error.value = '已清理失败状态，请核对后重试。'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法清理原记录。'
  } finally {
    if (alive) busy.value = false
  }
}

function close() { if (!busy.value) emit('close') }

onMounted(async () => {
  await nextTick()
  dialog.value?.showModal()
  await sync()
})
const stop = appSDK.lifecycle.subscribe(event => { hidden.value = event === 'hidden'; if (event === 'dispose') { alive = false; controller?.dispose() } })
onBeforeUnmount(() => { alive = false; controller?.dispose(); stop(); dialog.value?.close(); dashboardHost.setDirty(false); previousFocus?.focus() })
</script>

<template>
  <dialog ref="dialog" class="review-dialog" aria-labelledby="char-review-title" data-testid="character-review-dialog" @cancel.prevent="close">
    <header>
      <div>
        <h2 id="char-review-title">补录参考图审定依据</h2>
        <p class="muted">{{ project.manifest.name }} · 固定修订 {{ project.revision_id }}</p>
      </div>
      <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
    </header>

    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="busy" class="muted" role="status">正在提交服务端审定记录…</p>

    <div v-if="pendingStatus === 'foreign'" class="foreign-banner" role="alert" data-testid="review-foreign-pending">
      <p class="error">{{ foreignMessage }}</p>
      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
      </div>
    </div>

    <template v-else-if="pendingStatus === 'owned'">
      <p>
        本修订审定提交{{ ({ unknown: '结果待确认', preparing: '正在准备', committed: '已完成，等待清理收据', conflict: '发生修订冲突', failed: '已被拒绝' })[state] }}。
        <span v-if="ownedIntent" class="muted">（{{ ownedIntent.fileIds.length }} 张参考图）</span>
      </p>
      <div class="actions">
        <button v-if="state !== 'committed'" type="button" class="btn" :disabled="busy || hidden" @click="submit(true)">查询结果</button>
        <button v-if="state === 'unknown' || state === 'preparing' || state === 'committed'" type="button" class="btn primary" :disabled="busy || hidden" @click="submit()">
          {{ state === 'committed' ? '完成清理并返回' : '恢复提交' }}
        </button>
        <button v-if="state === 'conflict' || state === 'failed'" type="button" class="btn" :disabled="busy || hidden" @click="clearFailed">清除后重填</button>
      </div>
    </template>

    <form v-else class="review-form" @submit.prevent="submit()">
      <section>
        <h3>选择本次人类审定通过的参考图</h3>
        <p v-if="!candidates.length" class="muted">当前修订没有可选图片。</p>
        <div v-else class="ref-grid">
          <label v-for="cand in candidates" :key="cand.file_id" class="ref-card" :class="{ selected: selectedIds.includes(cand.file_id) }">
            <ProjectMedia :reader="reader" :file-id="cand.file_id" kind="image" :label="cand.label" thumbnail :edge="320" />
            <div class="ref-meta">
              <input type="checkbox" :checked="selectedIds.includes(cand.file_id)" :disabled="busy || hidden" @change="toggleFile(cand.file_id)">
              <span>{{ cand.label }}{{ cand.approved ? '（已审）' : '' }}</span>
            </div>
          </label>
        </div>
      </section>

      <label>
        <span>人工审定依据（写入不可变记录文件并绑定所选参考图摘要）</span>
        <textarea v-model="basisText" rows="3" required placeholder="例如：确认正面定妆五官、发饰与肤色合格，可用于短剧人物引用。" :disabled="busy || hidden" />
      </label>

      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="close">取消</button>
        <button type="submit" class="btn primary" :disabled="busy || hidden || !controller || !selectedIds.length || !basisText.trim()">确认记录审定</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.review-dialog { position: fixed; inset: 4vh 0 auto; width: min(680px, calc(100vw - 32px)); max-height: 92vh; margin: auto; padding: 24px; border: 1px solid var(--line); border-radius: 14px; background: var(--panel); color: var(--ink); overflow: auto; }
.review-dialog::backdrop { background: var(--aside); opacity: .85; }
header { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; margin-bottom: 16px; }
h2 { font-size: 19px; margin: 0 0 4px; }
h3 { font-size: 14px; margin: 0 0 10px; }
.review-form { display: grid; gap: 16px; }
.foreign-banner { display: grid; gap: 12px; padding: 12px; border: 1px solid var(--danger); border-radius: 8px; }
label { display: grid; gap: 6px; font-size: 13px; }
textarea { padding: 9px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--subtle); color: var(--ink); width: 100%; }
.ref-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.ref-card { border: 1px solid var(--line); border-radius: 8px; overflow: hidden; cursor: pointer; }
.ref-card.selected { border-color: var(--accent); }
.ref-meta { padding: 8px; display: flex; gap: 6px; align-items: center; font-size: 12px; }
.actions { display: flex; justify-content: flex-end; gap: 10px; }
.error { color: var(--danger); }
.muted { color: var(--muted); font-size: 12px; }
</style>
