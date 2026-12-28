<script setup lang="ts">
import { computed, inject, onBeforeUnmount, ref } from 'vue'
import { useHost } from '../../platform/host'
import { ProjectReader, readerError } from '../../platform/project-reader'
import { createProjectEditor, verifyEditReadback } from '../../platform/project-edit'
import ShotPreparation from './ShotPreparation.vue'
import ProjectMedia from '../ProjectMedia.vue'
import { workbench } from '../../platform/workbench'
import { isShotLook,shotUses,lookOriginal,duplicateNames, lookReviewLabel, appearance, appearances, replacementConflicts, lookPreview, sceneId, shotId, type LookEdit, type LookTarget } from '../../platform/shot-looks'

const emit=defineEmits<{updated:[reader:ProjectReader]}>()
const props = defineProps<{ reader:ProjectReader; target:LookTarget }>()
const {appSDK,dashboardHost}=useHost()
const reload=inject<()=>void>('reloadProject',()=>{})
const project=computed(()=>props.reader.project!)
const body=props.reader.content!.ai_short_drama!
const here=props.target
const cast=body.globals.filter(g=>appearance(g) && g.states.length)
const duplicates=duplicateNames(cast)
const inShot=shotUses(body,here)
const present=new Set(inShot.map(u=>u.global_key))
const hidden=new Set(inShot.map(u=>u.replaces_global_key))
const nameOf=(key:string)=>{
  const g=cast.find(g=>g.key===key)
  return g ? g.name+(duplicates.has(g.name)?'（'+key+'）':'') : '原人物待核对'
}
const replacement=ref('')
const material=ref(inShot.find(u=>u.replaces_global_key)?.global_key || cast.find(g=>present.has(g.key))?.key || cast[0]?.key || '')
const source=computed(()=>cast.find(g=>g.key===material.value))
const owner=computed(()=>replacement.value ? cast.find(g=>g.key===replacement.value) : source.value)
const people=computed(()=>cast.filter(g=>g.kind==='character' && g.key!==material.value))
const state=ref(''), version=ref('')
const applied=inShot.flatMap(u=>{
  if(u.replaces_global_key){
    const state=cast.find(g=>g.key===u.global_key)?.states.find(s=>s.key===u.state_key)
    return [[nameOf(u.replaces_global_key)+' → '+nameOf(u.global_key),state?.name].filter(Boolean).join(' · ')]
  }
  if(!u.human||!u.version_key||!isShotLook(u.version_key))return []
  const g=cast.find(g=>g.key===u.global_key),v=g?.versions.find(v=>v.key===u.version_key)
  return g && v ? [g.name+' · '+v.label] : []
})
const mode=ref<'one'|'scene'|'chosen'|'shots'>('one')
const picked=ref<string[]>([])
const selected=ref<string[]>([])
const entries=computed(()=>appearances(body,material.value))
const current=computed(()=>entries.value.find(e=>shotId(e.target)===shotId(here)))
const initial=computed(()=>current.value?.rows[0])
const scenes=computed(()=>new Map(entries.value.filter(e=>e.rows.length).map(e=>[sceneId(e.target),e.scene])))
const versions=computed(()=>owner.value?.versions.filter(v=>v.state_key===state.value && v.review.state!=='rejected')||[])
const selectedVersion=computed(()=>owner.value?.versions.find(v=>v.key===version.value))
const making=ref(false),locked=ref(false)
const original=computed(()=>owner.value && lookOriginal(owner.value,state.value,version.value,
  id=>project.value.manifest.files.find(f=>f.file_id===id)?.path))
const scoped=computed(()=>lookPreview(entries.value,here,mode.value==='one'?null:mode.value==='chosen'?selected.value:[sceneId(here)],state.value,version.value,making.value || !!replacement.value))
const preview=computed(()=>mode.value==='shots'?{...scoped.value,update:scoped.value.update.filter(e=>picked.value.includes(shotId(e.target)))}:scoped.value)
const conflicts=computed(()=>replacement.value
  ? replacementConflicts(preview.value.update,appearances(body,replacement.value),material.value) : [])
const conflictByShot=computed(()=>new Map(conflicts.value.map(c=>[shotId(c.entry.target),c.reason])))
const look=computed(()=>{
  const g=owner.value,s=g?.states.find(s=>s.key===state.value)
  if(!g || !s)return
  return {material:g.key,state:s.key,version:version.value,shots:preview.value.update.map(e=>e.target),
    label:g.name+' · '+s.name,description:[g.name+' · '+s.name,g.description,...s.marks.map(m=>m.description)].filter(Boolean).join('，')}
})
const ready=computed(()=>!conflicts.value.length && !!owner.value?.states.some(s=>s.key===state.value) &&
  (!version.value || versions.value.some(v=>v.key===version.value)) && preview.value.update.length>0)
const busy=ref(false), terminal=ref(false), retry=ref(false), blocked=ref(false)
const message=ref(''), pending=ref<LookEdit>(), opened=ref(false)
const pendingChoice=computed(()=>{
  const op=pending.value
  if(!op)return
  const g=body.globals.find(g=>g.key===op.material)
  const stateName=g?.states.find(s=>s.key===op.state)?.name
  const versionName=op.image?'待核对的新造型':op.version ? g?.versions.find(v=>v.key===op.version)?.label : '仅使用文字设定'
  return [(op.replaces?nameOf(op.replaces)+' → ':'')+(g?.name||'原素材待核对'),stateName||'原造型待核对',versionName||'原版本待核对'].join(' · ')
})
const pendingShots=computed(()=>{
  const op=pending.value
  if(!op)return []
  const labels=new Map(appearances(body,op.material).map(e=>[shotId(e.target),e.scene+' · '+e.title]))
  return op.shots.map(t=>({key:shotId(t),title:labels.get(shotId(t)) || '原镜头待核对 · '+shotId(t)}))
})
let editor:ReturnType<typeof createProjectEditor>|undefined, alive=true

function changePerson(){
  making.value=false
  const states=owner.value?.states || []
  state.value=replacement.value ? (states.length===1 ? states[0].key : '') : initial.value?.state_key||''
  version.value=replacement.value ? '' : initial.value?.version_key||''
  message.value=''
}
function reset(){
  replacement.value=''
  making.value=false
  state.value=initial.value?.state_key||''
  version.value=initial.value?.version_key||''
  mode.value='one'
  selected.value=[sceneId(here)]
  picked.value=[shotId(here)]
  message.value=''
}
function start(){
  if(busy.value || pending.value)return
  reset()
  try {
    editor??=createProjectEditor(appSDK,window.localStorage,project.value.project_id)
    const saved=editor.pending()?.request
    if(!saved)return
    const ops=saved.changes.workbench
    const prefix='look/'+shotId(here)+'/'
    if(ops?.length && ops[0].object.startsWith(prefix)){
      material.value=ops[0].object.slice(prefix.length)
      reset()
      const prior=workbench(project.value)[ops[0].object]
      state.value=ops.find(op=>op.field==='look_state')?.value || prior?.look_state?.value || state.value
      version.value=ops.find(op=>op.field==='look_version')?.value ?? prior?.look_version?.value ?? version.value
      if(look.value){making.value=true;return}
    }
    if(!saved.changes.set_shot_look){
      blocked.value=true
      message.value='请先在原页面核对上一次保存。'
      return
    }
    if(saved.changes.set_shot_look.default){
      blocked.value=true
      message.value='请先到拍摄备料中的人物或服装造型核对上一次保存。'
      return
    }
    pending.value=saved.changes.set_shot_look
  }catch{blocked.value=true;message.value='无法读取原保存记录，请检查浏览器存储。'}
}
function toggle(event:Event){
  opened.value=(event.target as HTMLDetailsElement).open
  if(opened.value && !making.value)start()
}
async function save(){
  if(making.value||!editor||busy.value||blocked.value||(!pending.value&&!ready.value))return
  busy.value=true
  dashboardHost.setDirty(true)
  message.value=''
  try{
    if(terminal.value){await editor.clearTerminal();reload();return}
    const stale=editor.pending()?.request.expected_revision_id!==project.value.revision_id
    const check=pending.value && (!retry.value||stale)
    if(!pending.value){
      const op={material:owner.value!.key,...(replacement.value?{replaces:material.value}:{}),
        ...(mode.value!=='one'?{origin:here}:{}),state:state.value,...(version.value?{version:version.value}:{}),shots:preview.value.update.map(e=>e.target)}
      await editor.begin(project.value.revision_id,{set_shot_look:op})
      if(!alive)return
      pending.value=op
    }
    retry.value=false
    const result=await (check?editor.status(stale):editor.submit())
    if(!alive)return
    if(result.state!=='committed'||!result.revision){message.value='保存结果待核对，请查询原提交。';return}
    const reader=new ProjectReader(project.value.project_id,result.revision)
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
    <summary>人物与造型<small v-if="applied.length"> · 本镜已指定 {{applied.join('、')}}</small></summary>
    <small v-if="applied.length && current?.hasPicture">请核对分镜图与人物、服装是否一致。</small>
    <div v-if="opened || making" class="look-form">
      <fieldset v-if="!pending" :disabled="busy||blocked||locked">
        <label>人物或服装
          <select v-model="material" @change="reset" aria-label="人物或服装">
            <option v-for="g in cast.filter(g=>!hidden.has(g.key))" :value="g.key" :key="g.key">{{nameOf(g.key)}} · {{g.kind==='character'?'人物':'服装'}}{{present.has(g.key)?'':' · 新增到本镜'}}</option>
          </select>
        </label>
        <label v-if="source?.kind==='character' && initial && !initial.segment && current?.rows.length===1 && people.length">使用人物
          <select v-model="replacement" @change="changePerson" aria-label="使用人物">
            <option value="">{{nameOf(material)}} · 不换人</option>
            <option v-for="g in people" :key="g.key" :value="g.key">换成{{nameOf(g.key)}}</option>
          </select>
        </label>
        <label>造型
          <select v-model="state" @change="version='';making=false" aria-label="本镜造型">
            <option disabled value="">选择形象或服装状态</option>
            <option v-for="s in owner?.states" :value="s.key" :key="s.key">{{s.name}}</option>
          </select>
        </label>
        <p v-for="mark in owner?.states.find(s=>s.key===state)?.marks" :key="mark.key">{{mark.description}}</p>
        <label v-if="versions.length || version">固定版本
          <select v-model="version" @change="making=false" aria-label="造型版本">
            <option value="">仅使用文字设定</option>
            <option v-for="v in versions" :key="v.key" :value="v.key">{{v.label}}</option>
          </select>
        </label>
        <p v-if="selectedVersion" class="muted" role="status">{{lookReviewLabel[selectedVersion.review.state]}}</p>
        <div v-if="look && (!replacement || original) && !project.production_phase && (!version || versions.some(v=>v.key===version))" class="look-source">
          <ProjectMedia v-if="original" :key="original" :reader="reader" :file-id="original" kind="image" :label="look.label" thumbnail contain/>
          <button v-if="!replacement" type="button" class="btn" data-testid="make-look" @click="making=!making">{{making?'取消新造型':'做新造型'}}</button>
        </div>
        <label v-if="initial && !initial.segment && current?.rows.length===1">使用范围
          <select v-model="mode" aria-label="造型使用范围">
            <option value="one">仅本镜</option>
            <option value="scene">本场相同造型</option>
            <option value="shots">本场指定镜头</option>
            <option value="chosen">指定场次</option>
          </select>
        </label>
        <div v-if="mode==='chosen'" class="list">
          <label v-for="[id,name] in scenes" :key="id"><input v-model="selected" type="checkbox" :value="id"> {{name}} · {{id}}</label>
        </div>
        <div v-if="replacement || state || initial?.segment || (current?.rows.length||0)>1" class="list" aria-live="polite">
          <template v-if="mode==='shots'">
            <label v-for="e in scoped.update" :key="shotId(e.target)">
              <input v-model="picked" type="checkbox" :value="shotId(e.target)"> {{e.title}}<strong v-if="conflictByShot.has(shotId(e.target))"> · {{conflictByShot.get(shotId(e.target))}}</strong><template v-else-if="e.hasPicture"> · 已有画面需复核</template>
            </label>
          </template>
          <p v-else v-for="e in preview.update" :key="shotId(e.target)">{{e.scene}} · {{e.title}}<strong v-if="conflictByShot.has(shotId(e.target))"> · {{conflictByShot.get(shotId(e.target))}}</strong><template v-else-if="e.hasPicture"> · 已有画面需复核</template></p>
          <p v-for="item in preview.kept" :key="shotId(item.entry.target)" class="muted">保留 {{item.entry.scene}} · {{item.entry.title}} · {{item.reason}}</p>
          <p v-if="mode==='shots' && !preview.update.length">请选择要应用的镜头。</p>
          <p v-else-if="!preview.kept.length && !preview.update.length">请选择使用场次。</p>
        </div>
        <p v-if="conflicts.length" role="alert">{{nameOf(replacement)}}无法替换，请另选人物或缩小范围。</p>
        <small v-else-if="replacement">{{nameOf(material)}} → {{nameOf(replacement)}}。保留原画面和独立服装，请核对是否需要调整。</small>
        <small v-else>{{making?'应用后保存为未审核的造型版本，保留默认定妆和原片。':'只改出场记录，保留原片、共用设定和交付版本。'}}</small>
      </fieldset>
      <div v-else class="list">
        <p>待核对 · {{pendingChoice}}</p>
        <p v-for="t in pendingShots" :key="t.key">{{t.title}}</p>
      </div>
      <p v-if="message" role="status">{{message}}</p>
      <ShotPreparation v-if="making && look" :key="JSON.stringify([material,state,version])"
        :reader="reader" :frame="{...here,original:original||null}" :look="look"
        @locked="locked=$event" @updated="emit('updated',$event)" @saved="reload"/>
      <button v-else type="button" @click="save" class="btn primary" data-testid="save-shot-look" :disabled="busy||blocked||(!pending&&!ready)">
        {{busy?'正在核对…':terminal?'重读项目':pending?(retry?'重试原提交':'查询保存结果'):mode==='one'?'应用到本镜':'应用到 '+preview.update.length+' 镜'}}
      </button>
    </div>
  </details>
</template>
<style scoped>
.look {margin-block:12px;border-block:1px solid var(--line);padding:10px 0;overflow-wrap:anywhere}
summary {cursor:pointer;font-weight:600}
.look-form,fieldset {display:grid;gap:10px;min-width:0;border:0;padding:0;margin:10px 0 0}
label {min-width:0;font-size:13px}
select {display:block;width:100%;max-width:100%;margin-top:4px;border:1px solid var(--line);padding:8px;border-radius:8px;background:var(--panel);color:inherit}
.look-source {display:flex;align-items:center;gap:10px}
.look-source > :first-child:not(button){width:104px}
.list {display:grid;gap:5px;max-height:180px;overflow:auto}
strong,[role="alert"] {color:var(--danger, #b74828)}
p,small {font-size:13px;line-height:1.55;margin:0}
</style>
