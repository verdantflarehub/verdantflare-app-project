<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ProjectReader, type DramaGlobal } from '../../platform/project-reader'
import {
  createCharacterBootstrapController,
  dramaCharacterImageFiles,
  type BridgeProjectSnapshot,
  type CharacterBootstrapState,
} from '../../platform/character-bridge'
import { useCreationDestination } from '../../platform/creation-destination'
import { useHost } from '../../platform/host'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{
  reader: ProjectReader
  material: DramaGlobal
}>()

const emit = defineEmits<{
  close: []
  bound: [dramaRevision: string]
}>()

const router = useRouter()
const { appSDK, dashboardHost } = useHost()
const project = computed(() => props.reader.project!)
const dialog = ref<HTMLDialogElement>()
const availableFiles = computed(() => dramaCharacterImageFiles(project.value, props.material))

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

const controller = createCharacterBootstrapController(appSDK, window.localStorage, {
  dramaProjectId: project.value.project_id,
  characterKey: props.material.key,
  loadProject: loadProjectSnapshot,
})

const saved = ref<CharacterBootstrapState | undefined>()
const canDiscard = ref(false)
const externalConflict = ref('')
const bindConflict = ref(false)

const name = ref(props.material.name)
const selectedFileIds = ref<string[]>(availableFiles.value[0] ? [availableFiles.value[0].file_id] : [])
const approveAndBind = ref(true)
const approvalBasis = ref(`确认将《${project.value.manifest.name}》人物「${props.material.name}」所选身份参考作为角色设计初版审定依据。`)
const busy = ref(false)
const stepLabel = ref('')
const error = ref('')

let alive = true
const hidden = ref(false)
const {destinations,destination,checking,groupWarning,groupID,permitted,refreshDestinations,selectDestination,resetDestination} =
  useCreationDestination(appSDK,()=>alive && !hidden.value,()=>busy.value)
function expire() {
  alive = false
  resetDestination()
  controller.dispose()
  emit('close')
}
const stopContext = appSDK.context.subscribe(expire)
const stopLifecycle = appSDK.lifecycle.subscribe(event=>{
  if(event==='dispose'){expire();return}
  hidden.value=event==='hidden'
  if(hidden.value)resetDestination(false)
  else void refreshDestinations()
})
const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : undefined

async function syncState() {
  try {
    const next = controller.readState()
    saved.value = next
    canDiscard.value = controller.canDiscardSaved()
    if (next) {
      name.value = next.characterName
      selectedFileIds.value = [...next.sourceFileIds]
      approveAndBind.value = Boolean(next.approveAndBind)
      if (next.approvalBasis) approvalBasis.value = next.approvalBasis
    }
    externalConflict.value = (await controller.inspectExternalConflict()) || ''
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : String(cause)
  }
}

function toggleFile(id: string) {
  if (saved.value) return
  if (selectedFileIds.value.includes(id)) selectedFileIds.value = selectedFileIds.value.filter(x => x !== id)
  else selectedFileIds.value = [...selectedFileIds.value, id]
}

async function runWorkflow() {
  if (busy.value || !alive || hidden.value || (!saved.value && !permitted.value)) return
  if (!name.value.trim()) { error.value = '请填写新建角色设计名称。'; return }
  if (!selectedFileIds.value.length) { error.value = '请至少选择一张当前人物的图片作为身份参考。'; return }
  if (approveAndBind.value && !approvalBasis.value.trim()) { error.value = '请填写审定依据说明，或先仅建项导入。'; return }

  busy.value = true
  error.value = ''
  bindConflict.value = false
  dashboardHost.setDirty(true)
  try {
    if (!saved.value) {
      const selected=destination.value
      await refreshDestinations()
      if (!alive || hidden.value || !permitted.value || destination.value!==selected) return
    }
    const outcome = await controller.run({
      groupId: saved.value ? saved.value.groupId : groupID.value || undefined,
      dramaProject: project.value,
      dramaName: project.value.manifest.name,
      readDramaDoc: id => props.reader.document(id),
      characterName: name.value.trim(),
      sourceFileIds: [...selectedFileIds.value],
      approveAndBind: approveAndBind.value,
      approvalBasis: approveAndBind.value ? approvalBasis.value.trim() : undefined,
      onStep: label => { if (alive) stepLabel.value = label },
    })
    if (!alive) return
    saved.value = undefined
    canDiscard.value = false
    dashboardHost.setDirty(false)
    if (outcome.kind === 'imported') {
      emit('close')
      void router.push({ path: '/projects', query: { category: 'character', project: outcome.projectId, tab: 'setting' } })
    } else {
      emit('bound', outcome.dramaRevisionId)
    }
  } catch (cause) {
    if (alive) {
      const msg = cause instanceof Error ? cause.message : '操作中断，原请求编号已保留，请点击继续恢复。'
      error.value = msg
      await syncState()
      bindConflict.value = Boolean(saved.value?.reviewedRevisionId && !saved.value?.boundDramaRevisionId && msg.includes('项目已更新'))
    }
  } finally {
    if (alive) {
      busy.value = false
      stepLabel.value = ''
      dashboardHost.setDirty(false)
    }
  }
}

async function retryBindLatest() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  bindConflict.value = false
  dashboardHost.setDirty(true)
  try {
    const outcome = await controller.retryBindAfterConflict(label => { if (alive) stepLabel.value = label })
    if (!alive) return
    saved.value = undefined
    canDiscard.value = false
    dashboardHost.setDirty(false)
    if (outcome.kind === 'bound') emit('bound', outcome.dramaRevisionId)
  } catch (cause) {
    if (alive) {
      error.value = cause instanceof Error ? cause.message : '无法在最新短剧修订上重试绑定，原记录已保留。'
      await syncState()
    }
  } finally {
    if (alive) {
      busy.value = false
      stepLabel.value = ''
      dashboardHost.setDirty(false)
    }
  }
}

async function resetSaved() {
  if (busy.value) return
  try {
    controller.discardSaved()
    saved.value = undefined
    canDiscard.value = false
    error.value = ''
    await syncState()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '无法清除建项恢复记录。'
  }
}

function close() { if (!busy.value) emit('close') }

onMounted(async () => {
  await nextTick()
  if (!alive) return
  void refreshDestinations()
  dialog.value?.showModal()
  await syncState()
})
onBeforeUnmount(() => {
  alive = false
  stopContext()
  stopLifecycle()
  resetDestination()
  controller.dispose()
  dialog.value?.close()
  dashboardHost.setDirty(false)
  previousFocus?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="bootstrap-dialog" aria-labelledby="bootstrap-title" data-testid="character-bootstrap-dialog" @cancel.prevent="close">
    <header>
      <div>
        <h2 id="bootstrap-title">从此人物建立角色设计</h2>
        <p class="muted">{{ project.manifest.name }} · {{ material.name }}</p>
      </div>
      <button type="button" class="btn" :disabled="busy" @click="close">关闭</button>
    </header>

    <p v-if="externalConflict" class="error" role="alert" data-testid="bootstrap-foreign-conflict">{{ externalConflict }}</p>
    <p v-if="error" class="error" role="alert">{{ error }}</p>
    <p v-if="stepLabel" class="muted" role="status">{{ stepLabel }}</p>

    <div v-if="saved" class="recovery-banner" role="status">
      <strong>检测到未完成的建项流程，点击确认将按原固定提交编号续做（不重复建项或重复回写）</strong>
      <p class="muted">
        建项：{{ saved.createdProjectId ? '已完成' : '待执行' }} ·
        导入：{{ saved.importedRevisionId ? '已完成' : '待执行' }} ·
        审定：{{ saved.reviewedRevisionId ? '已完成' : (saved.approveAndBind ? '待执行' : '跳过') }} ·
        回写：{{ saved.boundDramaRevisionId ? '已提交待清理' : (saved.approveAndBind ? '待执行' : '跳过') }}
      </p>
      <div class="banner-actions">
        <button v-if="canDiscard" type="button" class="btn" :disabled="busy" @click="resetSaved">清除未开始草稿</button>
        <button v-if="bindConflict" type="button" class="btn" :disabled="busy" @click="retryBindLatest">读取最新短剧修订并重试绑定</button>
      </div>
    </div>

    <form class="bootstrap-form" @submit.prevent="runWorkflow">
      <p v-if="saved" class="muted">原归属 · {{saved.groupId ? destinations.find(d=>d.id===saved?.groupId)?.label || '原指定组织' : '个人项目'}}</p>
      <template v-else>
        <label v-if="destinations.length">档案归属
          <select :value="destination" data-testid="creation-destination" :disabled="busy || checking || hidden"
            @change="selectDestination(($event.target as HTMLSelectElement).value)">
            <option disabled value="">请选择归属</option>
            <option v-for="d in destinations" :key="d.id" :value="d.id">{{d.label}}</option>
          </select>
        </label>
        <p v-if="checking" role="status">正在核对建项权限…</p>
        <p v-else-if="groupWarning" role="status">{{groupWarning}} <button type="button" class="btn" :disabled="busy || hidden" @click="refreshDestinations">重新读取</button></p>
        <p v-else-if="groupID" class="muted">所选组织内有权查看此档案的成员可以查看下方选中的参考图。</p>
      </template>
      <label>
        <span>新角色设计名称</span>
        <input v-model="name" type="text" required maxlength="256" :disabled="busy || Boolean(saved)">
      </label>

      <section>
        <h3>选择要导入的身份参考图（原短剧修订文件与哈希保持不变）</h3>
        <p v-if="!availableFiles.length" class="muted">此人物在当前短剧修订中暂无可导入的图片文件。</p>
        <div v-else class="file-grid">
          <label v-for="file in availableFiles" :key="file.file_id" class="file-card" :class="{ selected: selectedFileIds.includes(file.file_id) }">
            <ProjectMedia :reader="reader" :file-id="file.file_id" kind="image" :label="file.label" thumbnail :edge="320" />
            <div class="file-meta">
              <input type="checkbox" :checked="selectedFileIds.includes(file.file_id)" :disabled="busy || Boolean(saved)" @change="toggleFile(file.file_id)">
              <span>{{ file.label }}</span>
            </div>
          </label>
        </div>
      </section>

      <label class="inline-check">
        <input v-model="approveAndBind" type="checkbox" :disabled="busy || Boolean(saved)">
        <span>导入后立即记录人工审定并回绑到当前短剧人物（不勾选则保留草案并打开新角色设计页）</span>
      </label>

      <label v-if="approveAndBind">
        <span>审定依据说明（服务端生成持久化记录）</span>
        <textarea v-model="approvalBasis" rows="2" required :disabled="busy || Boolean(saved)" />
      </label>

      <div class="actions">
        <button type="button" class="btn" :disabled="busy" @click="close">取消</button>
        <button type="submit" class="btn primary" data-testid="confirm-bootstrap-character" :disabled="busy || hidden || (!saved && !permitted) || Boolean(externalConflict) || !selectedFileIds.length">
          {{ saved ? '按原请求恢复继续' : '建立角色设计' }}
        </button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.bootstrap-dialog { position: fixed; inset: 4vh 0 auto; width: min(720px, calc(100vw - 32px)); max-height: 92vh; margin: auto; padding: 24px; border: 1px solid var(--line); border-radius: 14px; background: var(--panel); color: var(--ink); overflow: auto; }
.bootstrap-dialog::backdrop { background: var(--aside); opacity: .85; }
header { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; margin-bottom: 16px; }
h2 { font-size: 19px; margin: 0 0 4px; }
h3 { font-size: 14px; margin: 0 0 10px; }
.bootstrap-form { display: grid; gap: 16px; }
label { display: grid; gap: 6px; font-size: 13px; }
.inline-check { display: flex; align-items: center; gap: 8px; }
input[type="text"], textarea { padding: 9px 12px; border: 1px solid var(--line); border-radius: 8px; background: var(--subtle); color: var(--ink); width: 100%; }
.file-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); gap: 10px; }
.file-card { border: 1px solid var(--line); border-radius: 8px; overflow: hidden; cursor: pointer; }
.file-card.selected { border-color: var(--accent); }
.file-meta { padding: 8px; display: flex; gap: 6px; align-items: center; font-size: 12px; }
.recovery-banner { padding: 12px; border: 1px solid var(--accent); border-radius: 8px; display: grid; gap: 6px; margin-bottom: 12px; font-size: 13px; }
.banner-actions { display: flex; gap: 8px; flex-wrap: wrap; }
.actions { display: flex; justify-content: flex-end; gap: 10px; }
.error { color: var(--danger); }
.muted { color: var(--muted); font-size: 12px; }
</style>
