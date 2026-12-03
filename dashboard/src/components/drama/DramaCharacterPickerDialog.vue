<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { ProjectReader, type DramaGlobal, type ProjectItem } from '../../platform/project-reader'
import { collectProjects } from '../../platform/project-management'
import { callTool } from '../../platform/mcp'
import type { EditState } from '../../platform/project-edit'
import { characterCandidateReferences, fixedCharacterSource, type CharacterCandidateReference } from '../../platform/project-source'
import {
  createDramaCharacterEditController,
  type BridgeProjectSnapshot,
  type DramaCharacterEditIntent,
  type PendingOwnership,
} from '../../platform/character-bridge'
import { useHost } from '../../platform/host'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{
  reader: ProjectReader
  material: DramaGlobal
}>()

const emit = defineEmits<{
  close: []
  saved: [revision: string]
}>()

const { appSDK, dashboardHost } = useHost()
const baseReader = shallowRef(props.reader)
const dramaProject = computed(() => baseReader.value.project!)
const dialog = ref<HTMLDialogElement>()
const sources = ref<ProjectItem[]>([])
const filterText = ref('')
const selectedProjectId = ref(props.material.character_source?.project_id || '')
const customRevisionId = ref(props.material.character_source?.revision_id || '')
const sourceReader = shallowRef<ProjectReader>()
const candidates = ref<CharacterCandidateReference[]>([])
const selectedRefIds = ref<string[]>([...(props.material.character_source?.reference_file_ids || [])])
const loadingList = ref(false)
const loadingSource = ref(false)
const busy = ref(false)
const hidden = ref(false)
const error = ref('')
const state = ref<EditState>('unknown')
const pendingStatus = ref<PendingOwnership>('none')
const ownedIntent = ref<DramaCharacterEditIntent | undefined>()
const foreignMessage = ref('')

let alive = true, sourceGeneration = 0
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

try {
  controller = createDramaCharacterEditController(appSDK, window.localStorage, {
    scope: 'picker',
    dramaProjectId: dramaProject.value.project_id,
    characterKey: props.material.key,
    loadProject: loadProjectSnapshot,
  })
} catch (cause) {
  error.value = cause instanceof Error ? cause.message : String(cause)
}

async function sync() {
  if (!controller || !alive) return
  try {
    const inspected = await controller.inspect()
    if (!alive) return
    pendingStatus.value = inspected.status
    state.value = inspected.state
    ownedIntent.value = inspected.intent
    foreignMessage.value = inspected.status === 'foreign' ? (inspected.message || '当前短剧存在其他未确认保存，已保留原记录。') : ''
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : String(cause)
  }
}

const filteredSources = computed(() => {
  const q = filterText.value.trim().toLocaleLowerCase()
  if (!q) return sources.value
  return sources.value.filter(s => (s.name + ' ' + s.project_id + ' ' + s.head_revision_id).toLocaleLowerCase().includes(q))
})

async function loadSelectedSource(revision?: string) {
  const token = ++sourceGeneration
  sourceReader.value?.dispose()
  sourceReader.value = undefined
  candidates.value = []
  error.value = ''
  if (!selectedProjectId.value || hidden.value || !alive) return
  const chosen = sources.value.find(p => p.project_id === selectedProjectId.value)
  const targetRev = revision?.trim() || chosen?.head_revision_id || undefined
  const next = new ProjectReader(selectedProjectId.value, targetRev)
  loadingSource.value = true
  sourceReader.value = next
  try {
    await next.load()
    if (!alive || hidden.value || token !== sourceGeneration) { next.dispose(); return }
    if (next.project?.manifest.category !== 'character') throw new Error('所选项目不是角色设计项目。')
    customRevisionId.value = next.project.revision_id
    const refs = characterCandidateReferences(next.project, next.content)
    candidates.value = refs
    const approvedIds = new Set(refs.filter(r => r.approved).map(r => r.file_id))
    const preserved = selectedRefIds.value.filter(id => approvedIds.has(id))
    if (preserved.length) {
      selectedRefIds.value = preserved
    } else {
      const firstApproved = refs.find(r => r.approved)
      selectedRefIds.value = firstApproved ? [firstApproved.file_id] : []
    }
  } catch (cause) {
    next.dispose()
    if (alive && token === sourceGeneration) {
      sourceReader.value = undefined
      error.value = cause instanceof Error ? cause.message : '无法读取来源角色设计。'
    }
  } finally {
    if (alive && token === sourceGeneration) loadingSource.value = false
  }
}

watch(selectedProjectId, (nextId, prevId) => {
  if (nextId !== prevId) {
    selectedRefIds.value = nextId === props.material.character_source?.project_id ? [...(props.material.character_source?.reference_file_ids || [])] : []
    void loadSelectedSource(nextId === props.material.character_source?.project_id ? props.material.character_source?.revision_id : undefined)
  }
})

function toggleRef(fileId: string) {
  if (selectedRefIds.value.includes(fileId)) {
    selectedRefIds.value = selectedRefIds.value.filter(id => id !== fileId)
  } else {
    selectedRefIds.value = [...selectedRefIds.value, fileId]
  }
}

function makePrimary(fileId: string) {
  selectedRefIds.value = [fileId, ...selectedRefIds.value.filter(id => id !== fileId)]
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
      if (!sourceReader.value?.project) throw new Error('请先选择角色设计项目。')
      const fixed = fixedCharacterSource(sourceReader.value.project, sourceReader.value.content, selectedRefIds.value)
      result = await controller.save({
        dramaSnapshot: {
          project: dramaProject.value,
          content: baseReader.value.content,
          document: id => baseReader.value.document(id),
        },
        characterKey: props.material.key,
        source: fixed,
        statusOnly,
      })
    }
    state.value = result.state
    if (result.state === 'committed' && result.revision) {
      if (alive) {
        dashboardHost.setDirty(false)
        emit('saved', result.revision)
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
    const latest = new ProjectReader(dramaProject.value.project_id)
    await latest.load()
    if (!latest.project?.can_write) { latest.dispose(); throw new Error('当前身份没有编辑权限。') }
    const stillExists = latest.content?.ai_short_drama?.globals.some(g => g.key === props.material.key && g.kind === 'character')
    if (!stillExists) { latest.dispose(); throw new Error('最新短剧修订中已不存在此人物。') }
    await controller.clearOwnedConflict()
    if (baseReader.value !== props.reader) baseReader.value.dispose()
    baseReader.value = latest
    await sync()
    error.value = '已读取最新短剧修订，选择已保留，请核对后再次保存。'
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法读取最新短剧修订。'
  } finally {
    if (alive) busy.value = false
  }
}

function close() { if (!busy.value) emit('close') }

onMounted(async () => {
  await nextTick()
  dialog.value?.showModal()
  await sync()
  loadingList.value = true
  try {
    const list = await collectProjects('character', args => callTool('project.list', args), () => alive && !hidden.value)
    if (!alive) return
    sources.value = list
    if (selectedProjectId.value) {
      await loadSelectedSource(props.material.character_source?.revision_id)
    }
  } catch (cause) {
    if (alive) error.value = cause instanceof Error ? cause.message : '无法读取角色设计列表。'
  } finally {
    if (alive) loadingList.value = false
  }
})

const stop = appSDK.lifecycle.subscribe(event => {
  hidden.value = event === 'hidden'
  if (event === 'hidden' || event === 'dispose') { sourceGeneration++; sourceReader.value?.dispose(); sourceReader.value = undefined }
  if (event === 'dispose') { alive = false; controller?.dispose() }
})

onBeforeUnmount(() => {
  alive = false
  sourceGeneration++
  sourceReader.value?.dispose()
  controller?.dispose()
  if (baseReader.value !== props.reader) baseReader.value.dispose()
  stop()
  dialog.value?.close()
  dashboardHost.setDirty(false)
  previousFocus?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="picker-dialog" aria-labelledby="char-pick-title" data-testid="character-picker-dialog" @cancel.prevent="close">
    <header>
      <div>
        <h2 id="char-pick-title">选用角色设计 · {{ material.name }}</h2>
        <p class="muted">仅使用当前用户在 Project 内可读的角色设计；保存仅接受该固定修订中已审定的参考图。</p>
      </div>
      <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
    </header>

    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="busy || loadingList || loadingSource" class="muted" role="status">正在处理…</p>

    <div v-if="pendingStatus === 'foreign'" class="foreign-banner" role="alert" data-testid="picker-foreign-pending">
      <p class="error">{{ foreignMessage }}</p>
      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
      </div>
    </div>

    <template v-else-if="pendingStatus === 'owned'">
      <p>
        本人物选用保存{{ ({ unknown: '结果待确认', preparing: '正在准备', committed: '已完成，等待清理收据', conflict: '发生冲突', failed: '已被拒绝' })[state] }}。
        <span v-if="ownedIntent" class="muted mono">（目标角色 {{ ownedIntent.source.project_id.slice(0, 8) }} · 修订 {{ ownedIntent.source.revision_id.slice(0, 8) }}）</span>
      </p>
      <div class="actions">
        <button v-if="state !== 'committed'" type="button" class="btn" :disabled="busy || hidden" @click="save(true)">查询结果</button>
        <button v-if="state === 'unknown' || state === 'preparing' || state === 'committed'" type="button" class="btn primary" :disabled="busy || hidden" @click="save()">
          {{ state === 'committed' ? '完成清理并返回' : '恢复原保存' }}
        </button>
        <button v-if="state === 'conflict' || state === 'failed'" type="button" class="btn" :disabled="busy || hidden" @click="refreshAfterConflict">读取最新修订后重试</button>
      </div>
    </template>

    <form v-else class="picker-form" @submit.prevent="save()">
      <label>
        <span>筛选角色设计（按名称、项目 ID 或修订号区分同名角色）</span>
        <input v-model="filterText" type="search" placeholder="输入角色名或项目 ID" :disabled="busy || hidden">
      </label>

      <div class="source-list" role="radiogroup" aria-label="角色设计候选列表">
        <label v-for="item in filteredSources" :key="item.project_id" class="source-option" :class="{ active: selectedProjectId === item.project_id }">
          <input v-model="selectedProjectId" type="radio" name="character-source" :value="item.project_id" :disabled="busy || hidden">
          <div>
            <strong>{{ item.name }}</strong>
            <div class="muted mono">项目 {{ item.project_id }} · 最新修订 {{ item.head_revision_id }}</div>
          </div>
        </label>
        <p v-if="!loadingList && !filteredSources.length" class="muted">暂无可读的角色设计项目。</p>
      </div>

      <div v-if="selectedProjectId" class="revision-row">
        <label>
          <span>固定修订 ID</span>
          <input v-model="customRevisionId" type="text" class="mono" placeholder="UUIDv7 固定修订号" :disabled="busy || hidden">
        </label>
        <button type="button" class="btn" :disabled="busy || loadingSource || hidden" @click="loadSelectedSource(customRevisionId)">载入此修订</button>
      </div>

      <section v-if="sourceReader?.project" class="candidate-section">
        <h3>固定修订参考图（勾选已审定参考，首项作为人物卡预览）</h3>
        <p v-if="!candidates.length" class="muted">此固定修订尚未登记图片参考。</p>
        <div v-else class="candidate-grid">
          <article v-for="cand in candidates" :key="cand.file_id" class="candidate-card" :class="{ selected: selectedRefIds.includes(cand.file_id), unapproved: !cand.approved }">
            <ProjectMedia :reader="sourceReader" :file-id="cand.file_id" kind="image" :label="cand.label" thumbnail :edge="320" />
            <div class="candidate-meta">
              <strong>{{ cand.label }}</strong>
              <span class="badge" :class="cand.approved ? 'ok' : 'warn'">{{ cand.approved ? '已审定' : '未审定（仅预览）' }}</span>
              <div class="candidate-controls">
                <label>
                  <input type="checkbox" :checked="selectedRefIds.includes(cand.file_id)" :disabled="!cand.approved || busy || hidden" @change="toggleRef(cand.file_id)">
                  选用
                </label>
                <button v-if="selectedRefIds.includes(cand.file_id) && selectedRefIds[0] !== cand.file_id" type="button" class="link-btn" @click="makePrimary(cand.file_id)">设为主预览</button>
                <span v-else-if="selectedRefIds[0] === cand.file_id" class="muted">主预览</span>
              </div>
            </div>
          </article>
        </div>
      </section>

      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="close">取消</button>
        <button type="submit" class="btn primary" data-testid="confirm-character-source" :disabled="busy || hidden || !controller || !selectedRefIds.length">确认选用</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.picker-dialog { position: fixed; inset: 4vh 0 auto; width: min(780px, calc(100vw - 32px)); max-height: 92vh; margin: auto; padding: 24px; border: 1px solid var(--line); border-radius: 14px; background: var(--panel); color: var(--ink); overflow: auto; }
.picker-dialog::backdrop { background: var(--aside); opacity: .85; }
header { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; margin-bottom: 16px; }
h2 { font-size: 19px; margin: 0 0 4px; }
h3 { font-size: 14px; margin: 0 0 10px; }
.picker-form { display: grid; gap: 16px; }
.foreign-banner { display: grid; gap: 12px; padding: 12px; border: 1px solid var(--danger); border-radius: 8px; }
label { display: grid; gap: 6px; font-size: 13px; }
input[type="search"], input[type="text"] { padding: 9px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--subtle); color: var(--ink); width: 100%; }
.source-list { display: grid; gap: 8px; max-height: 200px; overflow: auto; padding: 4px 0; }
.source-option { display: flex; align-items: flex-start; gap: 10px; padding: 10px 12px; border: 1px solid var(--line); border-radius: 8px; cursor: pointer; }
.source-option.active { border-color: var(--accent); background: var(--subtle); }
.revision-row { display: flex; gap: 8px; align-items: flex-end; }
.revision-row label { flex: 1; }
.candidate-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 12px; }
.candidate-card { border: 1px solid var(--line); border-radius: 8px; overflow: hidden; display: flex; flex-direction: column; }
.candidate-card.selected { border-color: var(--accent); }
.candidate-card.unapproved { opacity: .85; }
.candidate-meta { padding: 8px 10px; display: grid; gap: 6px; font-size: 12px; }
.candidate-controls { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.candidate-controls label { display: inline-flex; align-items: center; gap: 4px; }
.badge { display: inline-block; padding: 2px 6px; border-radius: 999px; font-size: 11px; width: fit-content; }
.badge.ok { color: var(--accent); border: 1px solid var(--accent); }
.badge.warn { color: var(--muted); border: 1px solid var(--line); }
.link-btn { border: 0; background: transparent; color: var(--accent); cursor: pointer; font-size: 11px; padding: 0; }
.actions { display: flex; justify-content: flex-end; gap: 10px; }
.error { color: var(--danger); }
.muted { color: var(--muted); font-size: 12px; }
.mono { font-family: monospace; font-size: 11px; }
</style>
