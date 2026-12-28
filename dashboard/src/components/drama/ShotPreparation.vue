<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useHost} from '../../platform/host'
import {ProjectReader, readerError} from '../../platform/project-reader'
import {type EditChanges,createProjectEditor,verifyEditReadback} from '../../platform/project-edit'
import {rangeChanges,type shotRange} from '../../platform/shot-range'
import type {LookTarget} from '../../platform/shot-looks'
import {previewSelectable,workbench,mediaKind,type WorkbenchChange} from '../../platform/workbench'
import WorkbenchGeneration from '../WorkbenchGeneration.vue'
import ProjectMedia from '../ProjectMedia.vue'

// Keyed by revision and shot coordinates. A pending write is always checked by
// its original commit id, even after the page has been reopened.
const props=defineProps<{reader:ProjectReader; draft?:string; range?:ReturnType<typeof shotRange>; frame?:LookTarget & {original:string|null}}>()
const emit=defineEmits<{saved:[];updated:[reader:ProjectReader];draft:[key:string,value:string]}>()
const {appSDK,dashboardHost}=useHost()
const project=computed(()=>props.reader.project!)
const board=computed(()=>workbench(project.value))
const range=props.range, frame=props.frame
const requirement=ref(props.draft ?? range?.requirement ?? ''), file=ref('')
watch(requirement,value=>{if(range?.object)emit('draft',range.object,value)})
const key=frame ? ['frame',frame.episode,frame.scene,frame.shot].join('/') : ''
const row=computed(()=>board.value[key] || {})
const files=computed(()=>project.value.manifest.files)
const original=computed(()=>files.value.find(f=>f.file_id===frame?.original))
const docVersion=computed(()=>{
  const doc=project.value.manifest.domain_documents.find(d=>d.document_type==='project-content')
  return files.value.find(f=>f.file_id===doc?.file_id)?.content_ref.version_id
})
const canGenerate=computed(()=>original.value && /[.](png|jpe?g|webp)$/i.test(original.value.path) && !!docVersion.value)
const prompt=ref(row.value.prompt?.value || '')
const generating=ref(false)
const preview=computed(()=>({
  ...row.value,
  prompt:{value:prompt.value,version:row.value.prompt?.version||'',human:true},
  reference:{value:frame?.original||'',file_version:original.value?.content_ref.version_id,
    version:row.value.reference?.version||'',human:true}
}))
const changed=computed(()=>row.value.prompt?.value!==prompt.value || row.value.source?.value!==docVersion.value ||
  row.value.reference?.value!==frame?.original || row.value.reference?.file_version!==original.value?.content_ref.version_id)
const images=computed(()=>files.value.filter(f=>mediaKind(f.path)==='image' && f.file_id!==frame?.original &&
  !f.path.startsWith('workbench/candidate/')))
const selected=computed(()=>files.value.find(f=>f.file_id===file.value))
const candidate=computed(()=>{
  const saved=row.value.candidate
  if(!saved || !saved.file_version)return
  const receipt=frameResult(row.value.generation?.value)
  if(receipt?.outputs.some(o=>o.artifactId==='vfa1_'+saved.file_version))return saved.value
})
watch(candidate,(id,prior)=>{
  if(id && id!==frame?.original)file.value=id
  else if(file.value===prior)file.value=''
},{immediate:true})
const stale=computed(()=>!!file.value && file.value===candidate.value &&
  (changed.value || !previewSelectable(project.value,board.value,key,file.value)))
const edits=computed(()=>range && requirement.value.trim() ? rangeChanges(board.value,range,requirement.value) : [])
const ready=computed(()=>range ? edits.value.length>0 : !!selected.value && !stale.value && selected.value.file_id!==frame?.original)
const busy=ref(false), pending=ref(false), retry=ref(false), failed=ref(false), message=ref(''), blocked=ref(false)
let editor:ReturnType<typeof createProjectEditor>|undefined, alive=true
onMounted(()=>{
  try{
    editor=createProjectEditor(appSDK,window.localStorage,project.value.project_id)
    const prior=editor.pending()?.request.changes
    if(!prior)return
    if(prior.workbench?.some(c=>c.object===(range?.object || key)) || (frame && prior.set_shot_frame?.object===key)){
      pending.value=true
      message.value='上次保存尚未核对，请先查原提交。'
    }else{blocked.value=true;message.value='请先回原页面核对上次保存。'}
  }catch{blocked.value=true;message.value='无法核对本地保存记录。'}
})
async function prepare(){
  if(!canGenerate.value || !docVersion.value || !frame?.original || !prompt.value.trim())return false
  const inputs={source:docVersion.value,prompt:prompt.value,reference:frame.original}
  return persist({workbench:Object.entries(inputs).map(([field,value])=>({
    object:key,field,value,action:'edit',base:row.value[field]?.version,
  }))})
}
function frameResult(value?:string):{taskId:string;outputs:{artifactId:string;sha256:string}[]}|undefined {
  if(!value)return
  try{
    const r=JSON.parse(value)
    if(['completed','succeeded'].includes(r.status) && typeof r.taskId==='string' && r.taskId &&
      Array.isArray(r.outputs) && r.outputs.every((o:Record<string,unknown>)=>
        typeof o.artifactId==='string' && /^vfa1_[0-9a-f-]{36}$/.test(o.artifactId) &&
        typeof o.sha256==='string' && /^[a-f0-9]{64}$/.test(o.sha256)))return r
  }catch{return}
}
async function record(ops:WorkbenchChange[]){
  if(ops.length!==1 || ops[0].object!==key || !await persist({workbench:ops}) || ops[0].field!=='generation')return
  const receipt=frameResult(row.value.generation?.value)
  if(receipt?.outputs.length!==1)return
  const {artifactId,sha256}=receipt.outputs[0]
  await persist({workbench:[{object:key,field:'candidate',action:'attach',value:artifactId,
    sha256,task_id:receipt.taskId,base:row.value.candidate?.version}]})
}
function save(){
  if(pending.value)return persist()
  if(!ready.value || generating.value)return
  if(range)return persist({workbench:edits.value})
  const image=selected.value
  if(frame && image)return persist({set_shot_frame:{object:key,file_id:image.file_id,version_id:image.content_ref.version_id}})
}
async function persist(payload?:EditChanges):Promise<boolean>{
  if(!editor||busy.value||blocked.value||(!pending.value&&!payload))return false
  busy.value=true;dashboardHost.setDirty(true);message.value=''
  try{
    if(failed.value){await editor.clearTerminal();emit('saved');return false}
    const old=editor.pending()?.request
    const stale=!!old && old.expected_revision_id!==project.value.revision_id
    const check=!!old && (!retry.value||stale)
    if(!old && payload){
      await editor.begin(project.value.revision_id,payload)
      pending.value=true
    }
    if(!alive)return false
    retry.value=false
    const result=await (check?editor.status(stale):editor.submit())
    if(!alive)return false
    if(result.state!=='committed'||!result.revision){
      failed.value=['conflict','failed'].includes(result.state)
      retry.value=!stale && result.state==='preparing'
      message.value=failed.value?'项目已变化，请重新读取。':'保存结果待核对。'
      return false
    }
    const verify=new ProjectReader(project.value.project_id,result.revision)
    let transferred=false
    try{
      await verify.load()
      const req=editor.pending()!.request
      if(verify.project?.parent_revision_id!==req.expected_revision_id)throw Error('项目版本不符。')
      await verifyEditReadback(req,verify.project!,id=>verify.document(id))
      if(!alive)return false
      await editor.clearTerminal()
      if(!alive)return false
      pending.value=false
      if(frame && req.changes.workbench && verify.project.revision_id===verify.project.head_revision_id){
        transferred=true
        emit('updated',verify)
        await nextTick()
        if(req.changes.workbench.some(c=>c.field==='candidate'))file.value=candidate.value||''
        return alive && project.value.revision_id===result.revision
      }
      emit('saved')
      return false
    }finally{if(!transferred)verify.dispose()}
  }catch(e){
    if(!alive)return false
    failed.value=['conflict','failed'].includes(editor.state())
    retry.value=e instanceof Error && e.name==='EditNotReceived' && !failed.value
    message.value=failed.value?'项目已变化或保存失败，请重读后核对。':readerError(e)
    return false
  }finally{if(alive){busy.value=false;dashboardHost.setDirty(false)}}
}
async function copy(){
  if(!range || busy.value || pending.value || ready.value || !requirement.value.trim())return
  busy.value=true
  const latest=new ProjectReader(project.value.project_id)
  try{
    await latest.load()
    if(!alive)return
    if(!latest.project?.can_write || latest.project.head_revision_id!==project.value.revision_id || latest.project.revision_id!==project.value.revision_id){
      message.value='项目已变化，请重读后再委托。';return
    }
    await navigator.clipboard.writeText([
      '请核对合拍准备。项目 '+project.value.project_id+' 修订 '+project.value.revision_id+' 范围 '+range.object,
      '按 '+range.order+' 的剧情顺序。共同要求：'+requirement.value,
      '合拍范围 '+JSON.stringify({kind:'crew',stage:'shooting',target_kind:'shot_range',
        episode_key:range.object?.split('/')[1],scene_key:range.object?.split('/')[2],
        target_key:range.rows?.[0].shot.key,shot_keys:range.rows?.map(r=>r.shot.key),human_required:true}),
      '接手前重读最新项目。逐镜核对动作、对白、人物、造型、参考和人工指定，范围或内容有变化请先指出。仅交回合拍建议，不生成、不拆单、不改选用。'
    ].join('\n'))
    message.value='已复制 VF 委托，尚未派发。'
  }catch{message.value='未能核对或复制，请重试。'}finally{busy.value=false;latest.dispose()}
}
onBeforeUnmount(()=>{alive=false;editor?.dispose();if(busy.value)dashboardHost.setDirty(false)})
</script>
<template>
  <div class="prepare">
    <div v-if="frame && canGenerate && !blocked" :hidden="pending && !busy">
      <label>仅改 {{frame.shot}} · 修改要求
        <textarea v-model="prompt" data-testid="frame-prompt" rows="3" placeholder="例如，把风灯移到画面右侧" :disabled="busy || generating || pending"/>
      </label>
      <WorkbenchGeneration :project="project" :object="key" medium="image" :fields="preview"
        :disabled="busy || pending" :unsaved="changed" :prepare="prepare" @record="record" @pending="generating=$event"/>
    </div>
    <template v-if="!pending">
      <template v-if="range">
        <label>共同要求<textarea v-model="requirement" data-testid="range-note" :disabled="busy" rows="4"/></label>
        <small>只保存合拍要求，保留原分镜和选用。正式拍摄暂只支持单镜。</small>
      </template>
      <template v-else-if="frame">
        <label v-if="images.length">选择项目内的替代图
          <select v-model="file" data-testid="frame-file" :disabled="busy || generating">
            <option value="">请选择图片</option>
            <option v-if="candidate && candidate!==frame.original" :value="candidate">本镜生成的候选</option>
            <option v-for="image in images" :key="image.file_id" :value="image.file_id">{{image.path}}</option>
          </select>
        </label>
        <small v-else-if="!canGenerate && !file">项目还没有可替换的图片。</small>
        <small v-if="stale">要求或原图已变化，此候选只供对照。</small>
        <div v-if="file" class="comparison">
          <figure v-for="(id,i) in [frame.original,file]" :key="i">
            <figcaption>{{i?'待选新图':'原图'}}</figcaption>
            <ProjectMedia v-if="id" :key="id" :reader="reader" :file-id="id" kind="image" :label="i?'替代图':'原图'" thumbnail contain/>
            <small v-else>暂无原图</small>
          </figure>
        </div>
      </template>
    </template>
    <button v-if="!blocked && (pending||ready)" class="btn primary" :disabled="busy || generating" data-testid="save-preparation" @click="save">
      {{failed?'重读项目':pending?retry?'重试原单':'查询保存结果':range?'保存合拍要求':'用这张分镜图'}}
    </button>
    <button v-if="range && !pending && !blocked && !ready && requirement.trim()" class="btn" :disabled="busy" @click="copy">复制 VF 委托</button>
    <small v-if="message" role="status">{{message}}</small>
  </div>
</template>
<style scoped>
.prepare {display:grid;gap:10px;min-width:0}
textarea {margin-bottom:12px}
textarea,select {display:block;box-sizing:border-box;width:100%;padding:9px;margin-top:6px;border-radius:8px;border:1px solid var(--line);background:var(--shell-panel);color:inherit;font:inherit}
.comparison {display:grid;grid-template-columns:1fr 1fr;gap:8px}
figure {margin:0;min-width:0}
small,figcaption {color:var(--muted);line-height:1.6}
</style>
