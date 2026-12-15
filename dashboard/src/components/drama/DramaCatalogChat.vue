<script setup lang="ts">
import { onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { useHost } from '../../platform/host'
import { accessStatus } from '../../platform/client'
import { callTool } from '../../platform/mcp'
import type { ProjectItem, ProjectOpen } from '../../platform/project-content'
import { collectProjects } from '../../platform/project-management'
import { createProjectEditor } from '../../platform/project-edit'
import { catalogEditable, catalogProposal, recheckCatalog, type CatalogAction } from '../../platform/drama-catalog'

const props = defineProps<{
  items: ProjectItem[]
  visible: ProjectItem[]
  ready: boolean
  remove: (item: ProjectItem) => Promise<void>
}>()
const emit = defineEmits<{ changed: [message?:string] }>()
const { appSDK } = useHost()
const open = ref(false), text = ref(''), note = ref(''), busy = ref(false)
const pending = shallowRef<CatalogAction>()
const recovery = shallowRef<{ op: CatalogAction; commit: string }>()
const identity = JSON.stringify(appSDK.context.get())
let generation = 0, activeEditor: ReturnType<typeof createProjectEditor> | undefined

function close() {
  ++generation
  activeEditor?.dispose()
  open.value = busy.value = false
  pending.value = undefined
  text.value = note.value = ''
  recovery.value = undefined
}
function propose() {
  if (busy.value || !props.ready) return
  note.value = ''
  try {
    const next = catalogProposal(text.value, props.items)
    if (!props.visible.some(row => row.project_id === next.item.project_id))
      throw Error('这部短剧不在当前搜索结果中，请先清除筛选。')
    pending.value = next
  } catch (error) {
    note.value = error instanceof Error ? error.message : '请核对片名。'
  }
}
function cancel() {
  if (!busy.value) { pending.value = undefined; note.value = '' }
}
async function confirm(checkOnly = false) {
  const op = checkOnly ? recovery.value?.op : pending.value
  if (!op || busy.value || !props.ready) return
  const turn = ++generation
  const current = () => generation === turn && open.value && props.ready &&
    JSON.stringify(appSDK.context.get()) === identity
  busy.value = true
  let editor: ReturnType<typeof createProjectEditor> | undefined
  try {
    let item = op.item
    if (!checkOnly) {
      const rows = await collectProjects('ai_short_drama',
        args => callTool('project.list', { ...args, deleted: false }), current)
      if (!current()) return
      item = recheckCatalog(op, rows)
    }
    if (op.action === 'delete') {
      await props.remove(item)
    } else {
      editor = activeEditor = createProjectEditor(appSDK, window.localStorage, item.project_id)
      if (!checkOnly) {
        if (editor.pending()) throw Error('这部作品还有一项保存待核对，请从作品卡打开重命名并查询原请求。')
        await editor.begin(item.head_revision_id, { set_metadata: { name: op.next! } })
        if (!current()) return
        recovery.value = { op, commit: editor.pending()!.request.commit_id }
      }
      const original = editor.pending()?.request
      if (!original || original.commit_id !== recovery.value?.commit ||
          original.expected_revision_id !== item.head_revision_id || original.changes.set_metadata?.name !== op.next) {
        recovery.value = undefined
        throw Error('原保存记录已变化，请刷新核对。')
      }
      const saved = checkOnly ? await editor.status() : await editor.submit()
      if (!current()) return
      if (saved.state === 'conflict' || saved.state === 'failed') {
        await editor.clearTerminal()
        if (!current()) return
        recovery.value = undefined
        note.value = '原改名未生效，请刷新后重新核对。'
        emit('changed')
        return
      }
      if (!current()) return
      if (!saved.revision) throw Error('未收到片名保存回执。')
      const readback = await callTool<ProjectOpen>('project.open',
        { project_id: item.project_id, revision_id: saved.revision }, item.project_id)
      if (!current()) return
      if (readback.project_id !== item.project_id || readback.revision_id !== saved.revision ||
          readback.parent_revision_id !== item.head_revision_id ||
          readback.manifest.category !== 'ai_short_drama' || readback.manifest.name !== op.next)
        throw Error('保存结果与所选作品不一致。')
      await editor.clearTerminal()
    }
    if (!current()) return
    text.value = ''
    recovery.value = undefined
    note.value = op.action === 'delete' ? '已删除《' + item.name + '》，可在已删除项目中恢复。' : '片名已改为《' + op.next + '》。'
    emit('changed',note.value)
  } catch (error) {
    if (!current()) return
    if (accessStatus(error) || (error instanceof Error && error.name === 'ProjectAccessChanged')) {
      close()
      note.value = '当前账号已无编辑权限，请刷新核对。'
      emit('changed')
    } else if (recovery.value) {
      note.value = '《' + op.item.name + '》改名结果待核对，请查询原请求。'
    } else {
      note.value = error instanceof Error ? error.message : '未能确认结果，请刷新核对。'
    }
  } finally {
    editor?.dispose()
    if (activeEditor === editor) activeEditor = undefined
    if (generation === turn) { busy.value = false; pending.value = undefined }
  }
}

watch(() => props.visible, () => {
  if (pending.value || (!catalogEditable(props.visible) && !note.value)) close()
})
watch(() => props.ready, value => {
  if (!value && pending.value) close()
})
const stop = appSDK.lifecycle.subscribe(e => { if (e === 'hidden' || e === 'dispose') close() })
const identityStop = appSDK.context.subscribe(c => { if (JSON.stringify(c) !== identity) close() })
onBeforeUnmount(() => { close(); stop(); identityStop() })
</script>

<template>
  <div v-if="catalogEditable(visible) || (open && note)" class="catalog-chat" @keydown.esc="close">
    <p v-if="!open && note" role="status">{{ note }}</p>
    <button v-if="ready && catalogEditable(visible)" data-testid="catalog-chat" class="btn trigger" :disabled="!ready"
      :aria-expanded="open" aria-controls="drama-catalog-chat" @click="open ? close() : (note = '', open = true)">
      <svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"><path d="M5 4h14a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H9l-5 3v-3a2 2 0 0 1-1-2V6a2 2 0 0 1 2-2Z"/><path d="M8 9h8m-8 4h5"/></svg>
      MCP 对话
    </button>
    <aside v-if="open" id="drama-catalog-chat" aria-label="当前作品对话" :aria-busy="busy">
      <div class="row"><strong>短剧制作 · 全部项目</strong><button aria-label="关闭对话" class="btn close" @click="close">×</button></div>
      <p v-if="note" role="status">{{ note }}</p>
      <button v-if="recovery && !pending && ready" type="button" class="btn" :disabled="busy"
        data-testid="catalog-status" @click="confirm(true)">{{ busy ? '正在查询…' : '查询原请求' }}</button>
      <template v-else-if="pending && ready">
        <p v-if="pending.action==='delete'">确认删除《{{ pending.item.name }}》？已保存的成果会保留，删除后可恢复。</p>
        <p v-else>《{{ pending.item.name }}》改名为《{{ pending.next }}》</p>
        <div class="row">
          <button data-testid="cancel-operation" class="btn" :disabled="busy" @click="cancel">取消</button>
          <button data-testid="confirm-operation" class="btn primary" :disabled="busy" @click="confirm()">{{ busy ? '正在核对…' : pending.action==='delete' ? '确认删除' : '确认改名' }}</button>
        </div>
      </template>
      <form v-else-if="ready && catalogEditable(visible)" @submit.prevent="propose">
        <p class="muted">用《》写出完整片名，可改名或删除自己的短剧。</p>
        <input autocomplete="off" spellcheck="false" data-testid="catalog-input" v-model="text" type="text" maxlength="560" aria-label="项目操作要求" placeholder="把《潮声》改名为《归潮》" />
        <button type="button" class="btn primary" data-testid="catalog-preview" :disabled="!text.trim()" @click="propose">预览</button>
      </form>
    </aside>
  </div>
</template>

<style scoped>
.catalog-chat { position: relative; }
.trigger,.row { display:flex; gap:8px; align-items:center; }
.row { justify-content:space-between; }
aside { box-sizing:border-box; position:absolute; inset:calc(100% + 10px) 0 auto auto; width:min(390px,calc(100vw - 52px)); max-height:65vh; overflow:auto; z-index:15; background:var(--panel); color:var(--ink); padding:18px; border-radius:16px; border:1px solid var(--line); box-shadow:0 12px 40px #0002; font-size:14px; line-height:1.65; overflow-wrap:anywhere; }
.close { font-size:20px; width:32px; height:32px; padding:0; }
form { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:10px; }
form p { grid-column:1/-1; margin:10px 0 0; font-size:13px; }
input { min-width:0; width:100%; padding:8px 10px; border:1px solid var(--line); background:var(--bg); border-radius:8px; color:inherit; font:inherit; }
</style>
