<script setup lang="ts">
import { computed, nextTick, onMounted, onBeforeUnmount, ref } from 'vue'
import { useHost } from '../platform/host'
import { contentChanges, createProjectEditor, verifyEditReadback } from '../platform/project-edit'
import { ProjectReader, readerError } from '../platform/project-reader'
import { moveShot, saveOrder, shotPriorities, type ShotGroup } from '../platform/shot-order'
import { workbench } from '../platform/workbench'

const props = defineProps<{reader:ProjectReader;group:ShotGroup;shot:string;autoOpen?:boolean}>()
const emit = defineEmits<{saved:[revision:string];close:[]}>()
const {appSDK,dashboardHost} = useHost()
const project = props.reader.project!
const group = props.group
const scene = 'episode' in group ? props.reader.content?.ai_short_drama?.episodes.find(e=>e.key===group.episode)?.scenes.find(s=>s.key===group.scene) : undefined
const film = props.reader.content?.creative_video
const sequence = 'sequence' in group ? film?.sequences.find(s=>s.key===group.sequence) : undefined
const original = scene?.shots.map(s=>s.key) || sequence?.shot_keys || []
const prefix = 'episode' in group ? 'shot/'+group.episode+'/'+group.scene+'/' : 'shot/'
const scope = film?.shots.map(s=>s.key) || original
const board = workbench(project)
const object = prefix+props.shot
const current = board[object]
const source = scene?.shots.find(s=>s.key===props.shot)
const title = scene?.title || sequence?.label || '本段'
const labels = new Map(scene?.shots.map(s=>[s.key,s.title]) || film?.shots.map(s=>[s.key,board[prefix+s.key]?.title?.value || s.planned_frames+' 帧']))
const modal = ref<HTMLDialogElement>(), list = ref<HTMLElement>()
const mode = ref<'order'|'priority'|'add'>('order')
const order = ref(original.slice()), selected = ref(props.shot)
const index = computed(()=>order.value.indexOf(selected.value))
const important = ref(false), first = ref(false), action = ref(''), reason = ref('')
const extraKey = ref(''), extraTitle = ref(''), anchor = ref(''), seconds = ref<number|string>('')
const oldFirst = scope.find(k=>k!==props.shot && board[prefix+k]?.first?.value==='1')
const changes = () => shotPriorities(board,scope.map(k=>prefix+k),object,action.value,important.value?reason.value:'',first.value)
const valid = computed(()=>{
  if(mode.value==='priority')return (!important.value || !!(action.value.trim() && reason.value.trim())) && changes().length>0
  if(mode.value==='add')return /^[a-zA-Z0-9_-]{1,128}$/.test(extraKey.value) && !original.includes(extraKey.value) && !board[prefix+extraKey.value] &&
    !!extraTitle.value.trim() && !!anchor.value.trim() && (seconds.value==='' || Number(seconds.value)>0)
  return order.value.some((k,i)=>k!==original[i])
})
const busy=ref(false),pending=ref(false),retry=ref(false),terminal=ref(false),error=ref(''),blocked=ref(false)
let editor:ReturnType<typeof createProjectEditor>|undefined, alive=true, drag=''
function start(){
  error.value=''; blocked.value=false; pending.value=false; retry.value=false
  mode.value='order';order.value=original.slice();selected.value=props.shot
  reason.value=current?.priority?.value || ''; important.value=!!reason.value
  action.value=current?.board?.value || source?.overview || ''
  first.value=current?.first?.value==='1'
  anchor.value=source?.script_anchor || source?.overview || scene?.overview || ''
  extraKey.value='';extraTitle.value='';seconds.value=''
  try{
    editor??=createProjectEditor(appSDK,window.localStorage,project.project_id)
    const saved=editor.pending()?.request.changes
    if(saved){
      if(!saved.upsert_files && !saved.workbench?.some(c=>c.field==='priority'||c.field==='first')){
        blocked.value=true;error.value='请先在原页面核对上一次保存。'
      } else pending.value=true
    }
  }catch{blocked.value=true;error.value='请检查本地保存记录。'}
  modal.value?.showModal()
  void nextTick(()=>list.value?.querySelector('[aria-pressed="true"]')?.scrollIntoView({block:'nearest'}))
}
function move(key:string,to:number){
  order.value=moveShot(order.value,key,to)
  selected.value=key
  void nextTick(()=>list.value?.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus())
}
async function prepare(){
  if(mode.value==='priority')return {workbench:changes()}
  const doc=project.manifest.domain_documents.find(d=>d.document_type==='project-content')
  if(!doc)throw Error('缺少原稿。')
  const text=(await props.reader.document(doc.file_id)).text
  const extra=mode.value==='add'?{key:extraKey.value,title:extraTitle.value,script_anchor:anchor.value,duration_seconds:seconds.value===''?undefined:Number(seconds.value)}:undefined
  const keys=extra?original.slice():order.value
  if(extra)keys.splice(original.indexOf(props.shot)+1,0,extra.key)
  return contentChanges(project,saveOrder(text,group,keys,extra))
}
async function save(){
  if(!editor || busy.value || blocked.value || (!pending.value && !valid.value))return
  busy.value=true;error.value='';dashboardHost.setDirty(true)
  try{
    if(terminal.value){await editor.clearTerminal();emit('saved',project.revision_id);return}
    const stale=pending.value && editor.pending()?.request.expected_revision_id!==project.revision_id
    const check=pending.value && (!retry.value || stale)
    if(!pending.value){
      const payload=await prepare()
      if(!alive)return
      await editor.begin(project.revision_id,payload)
      pending.value=true
    }
    retry.value=false
    const result=await (check?editor.status(stale):editor.submit())
    if(!alive)return
    if(result.state!=='committed'||!result.revision){error.value='请核对原单结果。';return}
    const verify=new ProjectReader(project.project_id,result.revision)
    try{
      await verify.load()
      const req=editor.pending()!.request
      if(verify.project?.parent_revision_id!==req.expected_revision_id)throw Error('保存修订与原稿不符。')
      await verifyEditReadback(req,verify.project!,id=>verify.document(id))
    }finally{verify.dispose()}
    if(!alive)return
    await editor.clearTerminal()
    modal.value?.close()
    emit('saved',result.revision)
  }catch(e){
    if(!alive)return
    terminal.value=['conflict','failed'].includes(editor.state())
    retry.value=e instanceof Error && e.name==='EditNotReceived' && !terminal.value
    error.value=terminal.value?'未保存。请保留本次输入，重读项目后核对。':readerError(e)
  }finally{if(alive){busy.value=false;dashboardHost.setDirty(false)}}
}
onMounted(()=>{if(props.autoOpen)start()})
onBeforeUnmount(()=>{alive=false;editor?.dispose();if(busy.value)dashboardHost.setDirty(false)})
</script>

<template>
  <button v-if="!autoOpen && original.includes(shot) && project.can_write && project.revision_id===project.head_revision_id" type="button" class="btn" @click="start">排镜</button>
  <dialog ref="modal" aria-label="排镜" @close="emit('close')" @cancel="busy && $event.preventDefault()">
    <form @submit.prevent="save">
      <h2>{{ title }} · {{ shot }}</h2>
      <fieldset v-if="!blocked && (!pending || terminal)" :disabled="busy||pending">
        <select v-model="mode" aria-label="排镜操作">
          <option value="order">调整播放顺序</option>
          <option value="priority">关键镜与首拍</option>
          <option v-if="scene" value="add">从原段加镜</option>
        </select>
        <template v-if="mode==='order'">
          <small>拖动或选镜后按 ↑ ↓ 预览。保存只改分镜顺序，保留首拍和已有剪辑。</small>
          <div ref="list" class="sequence">
            <button v-for="(key,i) in order" :key="key" type="button" :aria-pressed="key===selected" draggable="true"
              @dragstart="drag=key;$event.dataTransfer?.setData('text/plain',key)" @dragend="drag=''" @dragover.prevent
              @drop.prevent="drag && move(drag,i)" @click="selected=key" @keydown.up.prevent="move(key,i-1)" @keydown.down.prevent="move(key,i+1)">
              <span>{{ i+1 }}</span><b>{{ key }}</b>{{ labels.get(key) }}
            </button>
          </div>
          <div class="controls"><button class="btn" type="button" :disabled="index<=0" @click="move(selected,index-1)">前移</button>
            <button class="btn" type="button" :disabled="index>=order.length-1" @click="move(selected,index+1)">后移</button>
            <small aria-live="polite">第 {{ index+1 }} 镜 / 共 {{ order.length }} 镜</small></div>
        </template>
        <template v-else-if="mode==='priority'">
          <label><input type="checkbox" v-model="important"> 标为关键镜</label>
          <template v-if="important">
            <label>必拍动作 · 同步到本镜拍摄单<textarea v-model="action" rows="3" maxlength="4096"/></label>
            <label>优先理由<textarea v-model="reason" rows="2" maxlength="512"/></label>
          </template>
          <label><input type="checkbox" v-model="first"> {{ scene?'本场':'本片' }}首拍</label>
          <small>{{ first && oldFirst ? '将接替 '+oldFirst+' 首拍。' : '' }}首拍不改变播放顺序。</small>
        </template>
        <template v-else>
          <label>对应原段<textarea v-model="anchor" rows="3"/></label>
          <label>新镜号<input v-model.trim="extraKey" maxlength="128" placeholder="字母、数字、连字符或下划线"></label>
          <small v-if="extraKey&&(original.includes(extraKey)||board[prefix+extraKey])">镜号已使用，请换一个。</small>
          <label>画面短名<input v-model="extraTitle" maxlength="128"></label>
          <label>计划秒数（可留空）<input v-model="seconds" type="number" step="any" min="0"></label>
          <small>插在 {{ shot }} 之后，保留原镜时长、素材和选用。</small>
        </template>
      </fieldset>
      <p v-if="pending && !terminal">正在核对项目上一次保存。原单确认前不会另建提交。</p>
      <p v-if="error" role="alert">{{ error }}</p>
      <footer><button class="btn" type="button" :disabled="busy" @click="modal?.close()">{{ pending?'稍后核对':'取消' }}</button>
        <button v-if="!blocked" class="btn primary" type="submit" :disabled="busy||(!pending&&!valid)">{{ terminal?'重读项目':pending?retry?'重试原单':'查询保存结果':'确认保存' }}</button></footer>
    </form>
  </dialog>
</template>

<style scoped>
dialog {position:fixed;inset:0;margin:auto;box-sizing:border-box;width:min(490px,90vw);max-height:85vh;color:var(--text);background:var(--panel);border:1px solid var(--line);border-radius:16px;padding:0;overflow:auto;overflow-wrap:anywhere}
dialog::backdrop {background:rgb(0 0 0 / .48)}
form,fieldset {display:grid;gap:15px;min-width:0;margin:0;border:0;padding:0}
form {padding:22px}
h2 {font-size:17px;margin:0}
select,textarea,input:not([type=checkbox]) {box-sizing:border-box;display:block;font:inherit;background:var(--shell-panel);color:inherit;width:100%;border:1px solid var(--line);border-radius:8px;padding:9px}
label textarea,label input:not([type=checkbox]) {margin-top:6px}
.sequence {max-height:39vh;overflow:auto;display:grid;gap:4px}
.sequence button {display:flex;align-items:center;gap:12px;text-align:left;padding:9px 12px;cursor:grab;background:transparent;color:inherit;border:1px solid transparent;border-radius:8px;font:inherit}
.sequence span {width:2ch;color:var(--muted)}
.sequence button[aria-pressed=true] {border-color:var(--accent);background:color-mix(in srgb,var(--accent) 10%,transparent)}
small {color:var(--muted);line-height:1.6}
footer,.controls {display:flex;gap:8px;align-items:center;flex-wrap:wrap}
footer {justify-content:flex-end;border-top:1px solid var(--line);padding-top:14px}
</style>
