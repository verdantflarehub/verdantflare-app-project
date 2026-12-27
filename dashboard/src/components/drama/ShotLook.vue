<script setup lang="ts">
import { computed, inject, onBeforeUnmount, ref } from 'vue'
import { useHost } from '../../platform/host'
import { ProjectReader, readerError } from '../../platform/project-reader'
import { createProjectEditor, verifyEditReadback } from '../../platform/project-edit'
import { appearance, appearances, atShot, lookPreview, sceneId, shotId, type LookEdit, type LookTarget } from '../../platform/shot-looks'

const props = defineProps<{ reader:ProjectReader; target:LookTarget }>()
const {appSDK,dashboardHost}=useHost()
const reload=inject<()=>void>('reloadProject',()=>{})
const project=props.reader.project!
const body=props.reader.content!.ai_short_drama!
const here=props.target
const cast=body.globals.filter(g=>appearance(g) && g.states.length)
const names=new Set<string>(), duplicates=new Set<string>()
for(const g of cast){
  if(names.has(g.name))duplicates.add(g.name)
  names.add(g.name)
}
const present=new Set(body.usages.filter(u=>atShot(u,here)).map(u=>u.global_key))
const material=ref(cast.find(g=>present.has(g.key))?.key || cast[0]?.key || '')
const owner=computed(()=>cast.find(g=>g.key===material.value))
const state=ref(''), version=ref('')
const mode=ref<'one'|'scene'|'chosen'>('one')
const selected=ref<string[]>([])
const entries=computed(()=>appearances(body,material.value))
const current=computed(()=>entries.value.find(e=>shotId(e.target)===shotId(here)))
const initial=computed(()=>current.value?.rows[0])
const scenes=computed(()=>new Map(entries.value.filter(e=>e.rows.length).map(e=>[sceneId(e.target),e.scene])))
const versions=computed(()=>owner.value?.versions.filter(v=>v.state_key===state.value && v.review.state!=='rejected')||[])
const selectedVersion=computed(()=>owner.value?.versions.find(v=>v.key===version.value))
const reviewLabel={unreviewed:'未审核，仅作参考',in_review:'审核中，仅作参考',approved:'已审核',rejected:'已退回，请重新选择'}
const preview=computed(()=>lookPreview(entries.value,here,mode.value==='one'?null:mode.value==='scene'?[sceneId(here)]:selected.value,state.value,version.value))
const ready=computed(()=>!!owner.value?.states.some(s=>s.key===state.value) &&
  (!version.value || versions.value.some(v=>v.key===version.value)) && preview.value.update.length>0)
const busy=ref(false), terminal=ref(false), retry=ref(false), blocked=ref(false)
const message=ref(''), pending=ref<LookEdit>(), opened=ref(false)
const pendingChoice=computed(()=>{
  const op=pending.value
  if(!op)return
  const g=body.globals.find(g=>g.key===op.material)
  const stateName=g?.states.find(s=>s.key===op.state)?.name
  const versionName=op.version ? g?.versions.find(v=>v.key===op.version)?.label : '仅使用文字设定'
  return [g?.name||'原素材待核对',stateName||'原造型待核对',versionName||'原版本待核对'].join(' · ')
})
const pendingShots=computed(()=>{
  const op=pending.value
  if(!op)return []
  const labels=new Map(appearances(body,op.material).map(e=>[shotId(e.target),e.scene+' · '+e.title]))
  return op.shots.map(t=>({key:shotId(t),title:labels.get(shotId(t)) || '原镜头待核对 · '+shotId(t)}))
})
let editor:ReturnType<typeof createProjectEditor>|undefined, alive=true

function reset(){
  state.value=initial.value?.state_key||''
  version.value=initial.value?.version_key||''
  mode.value='one'
  selected.value=[sceneId(here)]
  message.value=''
}
function start(){
  if(busy.value || pending.value)return
  reset()
  try {
    editor??=createProjectEditor(appSDK,window.localStorage,project.project_id)
    const saved=editor.pending()?.request
    if(!saved)return
    if(!saved.changes.set_shot_look){
      blocked.value=true
      message.value='请先在原页面核对上一次保存。'
      return
    }
    pending.value=saved.changes.set_shot_look
  }catch{blocked.value=true;message.value='无法读取原保存记录，请检查浏览器存储。'}
}
function toggle(event:Event){
  opened.value=(event.target as HTMLDetailsElement).open
  if(opened.value)start()
}
async function save(){
  if(!editor||busy.value||blocked.value||(!pending.value&&!ready.value))return
  busy.value=true
  dashboardHost.setDirty(true)
  message.value=''
  try{
    if(terminal.value){await editor.clearTerminal();reload();return}
    const stale=editor.pending()?.request.expected_revision_id!==project.revision_id
    const check=pending.value && (!retry.value||stale)
    if(!pending.value){
      const op={material:material.value,state:state.value,...(version.value?{version:version.value}:{}),shots:preview.value.update.map(e=>e.target)}
      await editor.begin(project.revision_id,{set_shot_look:op})
      if(!alive)return
      pending.value=op
    }
    retry.value=false
    const result=await (check?editor.status(stale):editor.submit())
    if(!alive)return
    if(result.state!=='committed'||!result.revision){message.value='保存结果待核对，请查询原提交。';return}
    const reader=new ProjectReader(project.project_id,result.revision)
    try{
      await reader.load()
      await verifyEditReadback(editor.pending()!.request,reader.project!,id=>reader.document(id))
    }finally{reader.dispose()}
    if(!alive)return
    await editor.clearTerminal()
    reload()
  }catch(e){
    if(!alive)return
    terminal.value=['conflict','failed'].includes(editor.state())
    retry.value=e instanceof Error && e.name==='EditNotReceived' && !terminal.value
    if(e instanceof Error && e.name==='ProjectAccessChanged')blocked.value=true
    message.value=terminal.value?'原稿已变化或本次选择无法保存，请重读后核对。':readerError(e)
  }finally{if(alive){busy.value=false;dashboardHost.setDirty(false)}}
}
onBeforeUnmount(()=>{alive=false;editor?.dispose();if(busy.value)dashboardHost.setDirty(false)})
</script>

<template>
  <details v-if="cast.length && project.can_write && project.revision_id===project.head_revision_id" class="look" data-testid="shot-look" @toggle="toggle">
    <summary>人物与造型</summary>
    <form v-if="opened" @submit.prevent="save">
      <fieldset v-if="!pending" :disabled="busy||blocked">
        <label>人物或服装
          <select v-model="material" @change="reset" aria-label="人物或服装">
            <option v-for="g in cast" :value="g.key" :key="g.key">{{g.name}}{{duplicates.has(g.name)?'（'+g.key+'）':''}} · {{g.kind==='character'?'人物':'服装'}}{{present.has(g.key)?'':' · 新增到本镜'}}</option>
          </select>
        </label>
        <label>造型
          <select v-model="state" @change="version=''" aria-label="本镜造型">
            <option disabled value="">选择形象或服装状态</option>
            <option v-for="s in owner?.states" :value="s.key" :key="s.key">{{s.name}}</option>
          </select>
        </label>
        <p v-for="mark in owner?.states.find(s=>s.key===state)?.marks" :key="mark.key">{{mark.description}}</p>
        <label v-if="versions.length || version">固定版本
          <select v-model="version" aria-label="造型版本">
            <option value="">仅使用文字设定</option>
            <option v-for="v in versions" :key="v.key" :value="v.key">{{v.label}}</option>
          </select>
        </label>
        <p v-if="selectedVersion" class="muted" role="status">{{reviewLabel[selectedVersion.review.state]}}</p>
        <label v-if="initial && !initial.segment && current?.rows.length===1">使用范围
          <select v-model="mode" aria-label="造型使用范围">
            <option value="one">仅本镜</option>
            <option value="scene">本场相同造型</option>
            <option value="chosen">指定场次</option>
          </select>
        </label>
        <div v-if="mode==='chosen'" class="list">
          <label v-for="[id,name] in scenes" :key="id"><input v-model="selected" type="checkbox" :value="id"> {{name}} · {{id}}</label>
        </div>
        <div v-if="state || initial?.segment || (current?.rows.length||0)>1" class="list" aria-live="polite">
          <p v-for="e in preview.update" :key="shotId(e.target)">{{e.scene}} · {{e.title}}{{e.hasPicture?' · 已有画面需复核':''}}</p>
          <p v-for="item in preview.kept" :key="shotId(item.entry.target)" class="muted">保留 {{item.entry.scene}} · {{item.entry.title}} · {{item.reason}}</p>
          <p v-if="!preview.kept.length && !preview.update.length">请选择使用场次。</p>
        </div>
        <small>只改出场记录，保留原片、共用设定和交付版本。</small>
      </fieldset>
      <div v-else class="list">
        <p>待核对 · {{pendingChoice}}</p>
        <p v-for="t in pendingShots" :key="t.key">{{t.title}}</p>
      </div>
      <p v-if="message" role="status">{{message}}</p>
      <button class="btn primary" data-testid="save-shot-look" :disabled="busy||blocked||(!pending&&!ready)">
        {{busy?'正在核对…':terminal?'重读项目':pending?(retry?'重试原提交':'查询保存结果'):mode==='one'?'应用到本镜':'应用到 '+preview.update.length+' 镜'}}
      </button>
    </form>
  </details>
</template>
<style scoped>
.look {margin-block:12px;border-block:1px solid var(--line);padding:10px 0;overflow-wrap:anywhere}
summary {cursor:pointer;font-weight:600}
form,fieldset {display:grid;gap:10px;min-width:0;border:0;padding:0;margin:10px 0 0}
label {min-width:0;font-size:13px}
select {display:block;width:100%;max-width:100%;margin-top:4px;border:1px solid var(--line);padding:8px;border-radius:8px;background:var(--panel);color:inherit}
.list {display:grid;gap:5px;max-height:180px;overflow:auto}
p,small {font-size:13px;line-height:1.55;margin:0}
</style>
