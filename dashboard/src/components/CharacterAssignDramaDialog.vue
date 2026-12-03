<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { ProjectReader, type DramaGlobal, type ProjectItem } from '../platform/project-reader'
import { collectProjects } from '../platform/project-management'
import { callTool } from '../platform/mcp'
import type { EditState } from '../platform/project-edit'
import { characterCandidateReferences, fixedCharacterSource } from '../platform/project-source'
import {
  createDramaCharacterEditController,
  readOwnedAssignDramaIntent,
  type BridgeProjectSnapshot,
  type DramaCharacterEditIntent,
  type PendingOwnership,
} from '../platform/character-bridge'
import { useHost } from '../platform/host'
import ProjectMedia from './ProjectMedia.vue'

const props = defineProps<{
  characterReader: ProjectReader
}>()

const emit = defineEmits<{
  close: []
  assigned: [target: { dramaProjectId: string; dramaRevisionId: string; characterKey: string }]
}>()

const { appSDK, dashboardHost } = useHost()
const charProject = computed(() => props.characterReader.project!)
const candidates = computed(() => characterCandidateReferences(charProject.value, props.characterReader.content))
const approvedCandidates = computed(() => candidates.value.filter(c => c.approved))

const dialog = ref<HTMLDialogElement>()
const dramas = ref<ProjectItem[]>([])
const selectedDramaId = ref('')
const dramaReader = shallowRef<ProjectReader>()
const dramaCharacters = ref<DramaGlobal[]>([])
const selectedCharacterKey = ref('')
const selectedRefIds = ref<string[]>(approvedCandidates.value[0] ? [approvedCandidates.value[0].file_id] : [])

const loadingDramas = ref(false)
const loadingDrama = ref(false)
const busy = ref(false)
const hidden = ref(false)
const error = ref('')
const state = ref<EditState>('unknown')
const pendingStatus = ref<PendingOwnership>('none')
const ownedIntent = ref<DramaCharacterEditIntent | undefined>()
const foreignMessage = ref('')

let alive = true, dramaGeneration = 0
let controller: ReturnType<typeof createDramaCharacterEditController> | undefined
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

watch(approvedCandidates, next => {
  if (pendingStatus.value === 'owned') return
  const valid = new Set(next.map(c => c.file_id))
  const kept = selectedRefIds.value.filter(id => valid.has(id))
  selectedRefIds.value = kept.length ? kept : (next[0] ? [next[0].file_id] : [])
})

async function sync() {
  if (!controller || !alive) return
  try {
    const inspected = await controller.inspect()
    if (!alive) return
    pendingStatus.value = inspected.status
    state.value = inspected.state
    ownedIntent.value = inspected.intent
    foreignMessage.value = inspected.status === 'foreign' ? (inspected.message || '目标短剧存在其他未确认保存，已保留原记录。') : ''
    if (inspected.status === 'owned' && inspected.intent) {
      selectedCharacterKey.value = inspected.intent.characterKey
      selectedRefIds.value = [...inspected.intent.source.reference_file_ids]
    }
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : String(cause)
  }
}

async function resetController() {
  controller?.dispose()
  controller = undefined
  pendingStatus.value = 'none'
  state.value = 'unknown'
  ownedIntent.value = undefined
  foreignMessage.value = ''
  if (!selectedDramaId.value) return
  try {
    controller = createDramaCharacterEditController(appSDK, window.localStorage, {
      scope: 'assign',
      dramaProjectId: selectedDramaId.value,
      sourceProjectId: charProject.value.project_id,
      sourceRevisionId: charProject.value.revision_id,
      loadProject: loadProjectSnapshot,
    })
    await sync()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : String(cause)
  }
}

async function loadTargetDrama() {
  const token = ++dramaGeneration
  dramaReader.value?.dispose()
  dramaReader.value = undefined
  dramaCharacters.value = []
  selectedCharacterKey.value = ''
  error.value = ''
  await resetController()
  if (!selectedDramaId.value || hidden.value || !alive || token !== dramaGeneration) return
  const next = new ProjectReader(selectedDramaId.value)
  loadingDrama.value = true
  dramaReader.value = next
  try {
    await next.load()
    if (!alive || hidden.value || token !== dramaGeneration) { next.dispose(); return }
    if (next.project?.manifest.category !== 'ai_short_drama' || next.project.can_write !== true) {
      throw new Error('当前身份无法编辑该短剧项目。')
    }
    dramaCharacters.value = (next.content?.ai_short_drama?.globals || []).filter(g => g.kind === 'character')
    if (pendingStatus.value === 'owned' && ownedIntent.value) {
      selectedCharacterKey.value = ownedIntent.value.characterKey
    } else if (dramaCharacters.value.length === 1) {
      selectedCharacterKey.value = dramaCharacters.value[0].key
    }
  } catch (cause) {
    next.dispose()
    if (alive && token === dramaGeneration) {
      dramaReader.value = undefined
      error.value = cause instanceof Error ? cause.message : '无法读取目标短剧人物。'
    }
  } finally {
    if (alive && token === dramaGeneration) loadingDrama.value = false
  }
}

watch(selectedDramaId, () => { void loadTargetDrama() })

function toggleRef(id: string) {
  if (selectedRefIds.value.includes(id)) selectedRefIds.value = selectedRefIds.value.filter(x => x !== id)
  else selectedRefIds.value = [...selectedRefIds.value, id]
}

async function save(statusOnly = false) {
  if (!controller || busy.value || hidden.value) return
  busy.value = true
  error.value = ''
  dashboardHost.setDirty(true)
  try {
    await sync()
    if (pendingStatus.value === 'foreign') {
      throw new Error(foreignMessage.value)
    }
    let result: { state: EditState; revision?: string; characterKey: string }
    if (pendingStatus.value === 'owned') {
      result = await controller.recover(statusOnly)
    } else {
      const targetDrama = dramaReader.value?.project
      if (!targetDrama || !dramaReader.value) throw new Error('请先选择可编辑的目标短剧。')
      if (!selectedCharacterKey.value) throw new Error('请选择目标短剧人物。')
      const fixed = fixedCharacterSource(charProject.value, props.characterReader.content, selectedRefIds.value)
      result = await controller.save({
        dramaSnapshot: {
          project: targetDrama,
          content: dramaReader.value.content,
          document: id => dramaReader.value!.document(id),
        },
        characterKey: selectedCharacterKey.value,
        source: fixed,
        statusOnly,
      })
    }
    state.value = result.state
    if (result.state === 'committed' && result.revision) {
      if (alive) {
        dashboardHost.setDirty(false)
        emit('assigned', {
          dramaProjectId: selectedDramaId.value,
          dramaRevisionId: result.revision,
          characterKey: result.characterKey,
        })
      }
    }
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : '暂未确认保存结果，原请求已保留。'
  } finally {
    if (alive) {
      await sync()
      busy.value = false
      dashboardHost.setDirty(false)
    }
  }
}

async function refreshAfterConflict() {
  if (!controller || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await controller.clearOwnedConflict()
    await loadTargetDrama()
    error.value = '已刷新目标短剧最新修订，请重新核对后确认。'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法刷新目标短剧。'
  } finally {
    if (alive) busy.value = false
  }
}

function close() { if (!busy.value) emit('close') }

onMounted(async () => {
  await nextTick()
  dialog.value?.showModal()
  loadingDramas.value = true
  try {
    const list = await collectProjects('ai_short_drama', args => callTool('project.list', { ...args, require_write: true }), () => alive && !hidden.value)
    if (!alive) return
    dramas.value = list.filter(item => item.can_write === true)
    // Auto-select any drama that has an owned pending assign from this exact character fixed revision.
    if (!selectedDramaId.value) {
      const pendingDrama = dramas.value.find(d => Boolean(readOwnedAssignDramaIntent(appSDK, window.localStorage, charProject.value.project_id, charProject.value.revision_id, d.project_id)))
      if (pendingDrama) selectedDramaId.value = pendingDrama.project_id
    }
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : '无法读取可编辑短剧列表。'
  } finally {
    if (alive) loadingDramas.value = false
  }
})

const stop = appSDK.lifecycle.subscribe(event => {
  hidden.value = event === 'hidden'
  if (event === 'hidden' || event === 'dispose') { dramaGeneration++; dramaReader.value?.dispose(); dramaReader.value = undefined }
  if (event === 'dispose') { alive = false; controller?.dispose() }
})

onBeforeUnmount(() => {
  alive = false
  dramaGeneration++
  dramaReader.value?.dispose()
  controller?.dispose()
  stop()
  dialog.value?.close()
  dashboardHost.setDirty(false)
  previousFocus?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="assign-dialog" aria-labelledby="assign-drama-title" data-testid="assign-drama-dialog" @cancel.prevent="close">
    <header>
      <div>
        <h2 id="assign-drama-title">用于短剧人物</h2>
        <p class="muted">{{ charProject.manifest.name }} · 固定修订 {{ charProject.revision_id }}</p>
      </div>
      <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
    </header>

    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="busy || loadingDramas || loadingDrama" class="muted" role="status">正在处理…</p>

    <div v-if="pendingStatus === 'foreign'" class="foreign-banner" role="alert" data-testid="assign-foreign-pending">
      <p class="error">{{ foreignMessage }}</p>
      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="selectedDramaId = ''">更换其他短剧</button>
        <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
      </div>
    </div>

    <template v-else-if="pendingStatus === 'owned'">
      <p>
        目标短剧人物（{{ ownedIntent?.characterKey }}）原保存{{ ({ unknown: '结果待确认', preparing: '正在准备', committed: '已完成，等待清理收据', conflict: '发生冲突', failed: '已被拒绝' })[state] }}。
      </p>
      <div class="actions">
        <button v-if="state !== 'committed'" type="button" class="btn" :disabled="busy || hidden" @click="save(true)">查询结果</button>
        <button v-if="state === 'unknown' || state === 'preparing' || state === 'committed'" type="button" class="btn primary" :disabled="busy || hidden" @click="save()">
          {{ state === 'committed' ? '完成清理并返回' : '恢复原保存' }}
        </button>
        <button v-if="state === 'conflict' || state === 'failed'" type="button" class="btn" :disabled="busy || hidden" @click="refreshAfterConflict">读取最新修订后重试</button>
      </div>
    </template>

    <form v-else class="assign-form" @submit.prevent="save()">
      <label>
        <span>目标短剧（仅显示当前身份可编辑的短剧）</span>
        <select v-model="selectedDramaId" required :disabled="busy || hidden || loadingDramas" data-testid="assign-drama-select">
          <option value="" disabled>{{ dramas.length ? '选择可编辑短剧' : '当前身份暂无可编辑短剧' }}</option>
          <option v-for="d in dramas" :key="d.project_id" :value="d.project_id">{{ d.name }}（{{ d.project_id.slice(0, 8) }}）</option>
        </select>
      </label>

      <label v-if="selectedDramaId">
        <span>目标人物</span>
        <select v-model="selectedCharacterKey" required :disabled="busy || hidden || loadingDrama" data-testid="assign-character-select">
          <option value="" disabled>{{ dramaCharacters.length ? '选择短剧人物' : '该短剧暂无人物条目' }}</option>
          <option v-for="c in dramaCharacters" :key="c.key" :value="c.key">{{ c.name }}（{{ c.key }}）</option>
        </select>
      </label>

      <section>
        <h3>本固定修订的已审定参考图</h3>
        <p v-if="!approvedCandidates.length" class="muted">此固定修订尚无已审定参考图，请先补录审定依据后再用于短剧人物。</p>
        <div v-else class="ref-grid">
          <label v-for="cand in approvedCandidates" :key="cand.file_id" class="ref-card" :class="{ selected: selectedRefIds.includes(cand.file_id) }">
            <ProjectMedia :reader="characterReader" :file-id="cand.file_id" kind="image" :label="cand.label" thumbnail :edge="320" />
            <div class="ref-meta">
              <input type="checkbox" :checked="selectedRefIds.includes(cand.file_id)" :disabled="busy || hidden" @change="toggleRef(cand.file_id)">
              <span>{{ cand.label }}</span>
            </div>
          </label>
        </div>
      </section>

      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="close">取消</button>
        <button type="submit" class="btn primary" data-testid="confirm-assign-drama" :disabled="busy || hidden || !controller || !selectedDramaId || !selectedCharacterKey || !selectedRefIds.length">确认用于该人物</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.assign-dialog { position: fixed; inset: 4vh 0 auto; width: min(680px, calc(100vw - 32px)); max-height: 92vh; margin: auto; padding: 24px; border: 1px solid var(--line); border-radius: 14px; background: var(--panel); color: var(--ink); overflow: auto; }
.assign-dialog::backdrop { background: var(--aside); opacity: .85; }
header { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; margin-bottom: 16px; }
h2 { font-size: 19px; margin: 0 0 4px; }
h3 { font-size: 14px; margin: 0 0 10px; }
.assign-form { display: grid; gap: 16px; }
.foreign-banner { display: grid; gap: 12px; padding: 12px; border: 1px solid var(--danger); border-radius: 8px; }
label { display: grid; gap: 6px; font-size: 13px; }
select { padding: 9px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--subtle); color: var(--ink); width: 100%; }
.ref-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.ref-card { border: 1px solid var(--line); border-radius: 8px; overflow: hidden; cursor: pointer; }
.ref-card.selected { border-color: var(--accent); }
.ref-meta { padding: 8px; display: flex; gap: 6px; align-items: center; font-size: 12px; }
.actions { display: flex; justify-content: flex-end; gap: 10px; }
.error { color: var(--danger); }
.muted { color: var(--muted); font-size: 12px; }
</style>
