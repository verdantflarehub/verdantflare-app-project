<script setup lang="ts">
import {computed, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useHost} from '../../platform/host'
import {ProjectReader, readerError} from '../../platform/project-reader'
import {contentChanges,createProjectEditor,verifyEditReadback} from '../../platform/project-edit'
import {rangeChanges,replaceFrame,type shotRange} from '../../platform/shot-range'
import type {LookTarget} from '../../platform/shot-looks'
import {workbench,mediaKind} from '../../platform/workbench'
import ProjectMedia from '../ProjectMedia.vue'

// Keyed by revision and shot coordinates. A pending write is always checked by
// its original commit id, even after the page has been reopened.
const props=defineProps<{reader:ProjectReader; draft?:string; range?:ReturnType<typeof shotRange>; frame?:LookTarget & {original:string|null}}>()
const emit=defineEmits<{saved:[];draft:[key:string,value:string]}>()
const {appSDK,dashboardHost}=useHost()
const project=props.reader.project!
const board=workbench(project)
const range=props.range, frame=props.frame
const requirement=ref(props.draft ?? range?.requirement ?? ''), file=ref('')
watch(requirement,value=>{if(range?.object)emit('draft',range.object,value)})
const images=project.manifest.files.filter(f=>mediaKind(f.path)==='image' && f.file_id!==frame?.original)
const edits=computed(()=>range && requirement.value.trim() ? rangeChanges(board,range,requirement.value) : [])
const ready=computed(()=>range ? edits.value.length>0 : images.some(f=>f.file_id===file.value))
const busy=ref(false), pending=ref(false), retry=ref(false), failed=ref(false), message=ref(''), blocked=ref(false)
let editor:ReturnType<typeof createProjectEditor>|undefined, alive=true
onMounted(()=>{
  try{
    editor=createProjectEditor(appSDK,window.localStorage,project.project_id)
    const prior=editor.pending()?.request.changes
    if(!prior)return
    if(range ? prior.workbench?.some(c=>c.object===range.object) : prior.upsert_files?.length){
      pending.value=true
      message.value='上次保存尚未核对，请先查原提交。'
    }else{blocked.value=true;message.value='请先回原页面核对上次保存。'}
  }catch{blocked.value=true;message.value='无法核对本地保存记录。'}
})
async function changes(){
  if(range)return {workbench:edits.value}
  const doc=project.manifest.domain_documents.find(d=>d.document_type==='project-content')
  if(!frame||!doc||!images.some(f=>f.file_id===file.value))throw Error('请重新核对本镜。')
  const text=(await props.reader.document(doc.file_id)).text
  return contentChanges(project,replaceFrame(text,frame,frame.original,file.value))
}
async function save(){
  if(!editor||busy.value||blocked.value||(!pending.value&&!ready.value))return
  busy.value=true;dashboardHost.setDirty(true);message.value=''
  try{
    if(failed.value){await editor.clearTerminal();emit('saved');return}
    const stale=pending.value && editor.pending()?.request.expected_revision_id!==project.revision_id
    const check=pending.value && (!retry.value||stale)
    if(!pending.value){
      const payload=await changes()
      if(!alive)return
      await editor.begin(project.revision_id,payload)
      pending.value=true
    }
    if(!alive)return
    retry.value=false
    const result=await (check?editor.status(stale):editor.submit())
    if(!alive)return
    if(result.state!=='committed'||!result.revision){message.value='保存结果待核对。';return}
    const verify=new ProjectReader(project.project_id,result.revision)
    try{
      await verify.load()
      const req=editor.pending()!.request
      if(verify.project?.parent_revision_id!==req.expected_revision_id)throw Error('项目版本不符。')
      await verifyEditReadback(req,verify.project!,id=>verify.document(id))
    }finally{verify.dispose()}
    if(!alive)return
    await editor.clearTerminal()
    emit('saved')
  }catch(e){
    if(!alive)return
    failed.value=['conflict','failed'].includes(editor.state())
    retry.value=e instanceof Error && e.name==='EditNotReceived' && !failed.value
    message.value=failed.value?'项目已变化或保存失败，请重读后核对。':readerError(e)
  }finally{if(alive){busy.value=false;dashboardHost.setDirty(false)}}
}
async function copy(){
  if(!range || busy.value || pending.value || ready.value || !requirement.value.trim())return
  busy.value=true
  const latest=new ProjectReader(project.project_id)
  try{
    await latest.load()
    if(!alive)return
    if(!latest.project?.can_write || latest.project.head_revision_id!==project.revision_id || latest.project.revision_id!==project.revision_id){
      message.value='项目已变化，请重读后再委托。';return
    }
    await navigator.clipboard.writeText([
      '请核对合拍准备。项目 '+project.project_id+' 修订 '+project.revision_id+' 范围 '+range.object,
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
    <template v-if="!pending">
      <template v-if="range">
        <label>共同要求<textarea v-model="requirement" data-testid="range-note" :disabled="busy" rows="4"/></label>
        <small>只保存合拍要求，保留原分镜和选用。正式拍摄暂只支持单镜。</small>
      </template>
      <template v-else-if="frame">
        <label v-if="images.length">选择项目内的替代图
          <select v-model="file" data-testid="frame-file" :disabled="busy">
            <option value="">请选择图片</option>
            <option v-for="image in images" :key="image.file_id" :value="image.file_id">{{image.path}}</option>
          </select>
        </label>
        <small v-else>项目还没有可替换的图片。</small>
        <div v-if="file" class="comparison">
          <figure v-for="(id,i) in [frame.original,file]" :key="i">
            <figcaption>{{i?'替代图':'原图'}}</figcaption>
            <ProjectMedia v-if="id" :key="id" :reader="reader" :file-id="id" kind="image" :label="i?'替代图':'原图'" thumbnail contain/>
            <small v-else>暂无原图</small>
          </figure>
        </div>
      </template>
    </template>
    <button v-if="!blocked && (pending||ready)" class="btn primary" :disabled="busy" data-testid="save-preparation" @click="save">
      {{failed?'重读项目':pending?retry?'重试原单':'查询保存结果':range?'保存合拍要求':'仅替换本镜画面'}}
    </button>
    <button v-if="range && !pending && !blocked && !ready && requirement.trim()" class="btn" :disabled="busy" @click="copy">复制 VF 委托</button>
    <small v-if="message" role="status">{{message}}</small>
  </div>
</template>
<style scoped>
.prepare {display:grid;gap:10px;min-width:0}
textarea,select {display:block;box-sizing:border-box;width:100%;padding:9px;margin-top:6px;border-radius:8px;border:1px solid var(--line);background:var(--shell-panel);color:inherit;font:inherit}
.comparison {display:grid;grid-template-columns:1fr 1fr;gap:8px}
figure {margin:0;min-width:0}
small,figcaption {color:var(--muted);line-height:1.6}
</style>
