<script setup lang="ts">
import {computed,ref,onBeforeUnmount} from 'vue'
import {ProjectReader,readerError} from '../../platform/project-reader'
import {accessStatus} from '../../platform/client'
import {commitID} from '../../platform/asset-import'
import {useHost} from '../../platform/host'
import {createProjectEditor, verifyEditReadback} from '../../platform/project-edit'
import {dramaHref} from '../../platform/drama-route'
const props=defineProps<{reader:ProjectReader;episode?:string;scene?:string}>()
const emit=defineEmits<{saved:[]}>()
const {appSDK,dashboardHost}=useHost()
const project=props.reader.project!
const drama=props.reader.content?.ai_short_drama
const open=ref(false),busy=ref(false),pending=ref(false),retry=ref(false),terminal=ref(false),disabled=ref(false)
const outdated=ref(false),lostAccess=ref(false)
const title=ref(''),episode=ref(props.episode||''),scene=ref(props.scene||''),message=ref('')
const current=computed(()=>drama?.episodes.find(e=>e.key===episode.value))
const valid=computed(()=>(!episode.value||!!current.value)&&(!scene.value||!!current.value?.scenes.some(s=>s.key===scene.value)))
const cues=computed(()=>!drama?[]:drama.globals.filter(g=>g.kind==='music'&&(!episode.value||drama.usages.some(u=>u.global_key===g.key&&u.target.episode_key===episode.value&&(!scene.value||u.target.scene_key===scene.value)))))
let editor:ReturnType<typeof createProjectEditor>|undefined,alive=true
function toggle(){
  if(busy.value)return
  open.value=!open.value
  if(!open.value)return
  try{
    editor??=createProjectEditor(appSDK,window.localStorage,project.project_id)
    const record=editor.pending()?.request
    if(record){
      const saved=record.changes.set_drama_text
      if(saved?.kind!=='score'){disabled.value=true;message.value='请先核对项目中上一次保存结果。';return}
      outdated.value=record.expected_revision_id!==project.revision_id
      if(outdated.value)message.value='项目已更新，仅查询原配乐的保存结果。'
      title.value=saved.text
      episode.value=saved.episode||''
      scene.value=saved.scene||''
      pending.value=true
    }
  }catch{disabled.value=true;message.value='无法核对本地保存记录，请检查浏览器存储。'}
}
async function save(){
  if(!editor||busy.value||disabled.value||!alive)return
  busy.value=true
  dashboardHost.setDirty(true)
  message.value=''
  try{
    if(terminal.value){await editor.clearTerminal();emit('saved');return}
    const check=pending.value&&(!retry.value||outdated.value)
    if(!pending.value){
      if(!title.value.trim()||!valid.value)return
      const id=commitID()
      await editor.begin(project.revision_id,{set_drama_text:{kind:'score',key:'score_'+id.replaceAll('-',''),text:title.value.trim(),...(episode.value?{episode:episode.value}:{}),...(scene.value?{scene:scene.value}:{})}},id)
      pending.value=true
    }
    retry.value=false
    const result=await (check?editor.status(outdated.value):editor.submit())
    if(!alive)return
    if(result.state!=='committed'||!result.revision){message.value='请核对原配乐保存结果。';return}
    const verify=new ProjectReader(project.project_id,result.revision)
    try{
      await verify.load()
      await verifyEditReadback(editor.pending()!.request,verify.project!,key=>verify.document(key))
    }finally{verify.dispose()}
    if(!alive)return
    await editor.clearTerminal()
    emit('saved')
  }catch(cause){
    if(!alive)return
    const missing=cause instanceof Error&&cause.name==='EditNotReceived'
    retry.value=missing&&!outdated.value
    if(accessStatus(cause) || (cause instanceof Error && cause.name==='ProjectAccessChanged')){
      lostAccess.value=true
      disabled.value=true
      open.value=false
      title.value=''
      return
    }
    message.value=missing&&outdated.value?'原配乐未保存。请重读项目后核对使用范围。':readerError(cause)
  }finally{
    if(alive){
      terminal.value=['conflict','failed'].includes(editor.state())
      busy.value=false
      dashboardHost.setDirty(false)
    }
  }
}
onBeforeUnmount(()=>{alive=false;editor?.dispose();if(busy.value)dashboardHost.setDirty(false)})
</script>
<template>
 <p v-if="lostAccess" role="alert">配乐保存权限已变化，原记录已保留。请重新打开项目核对。</p>
 <p v-else-if="project.can_write&&project.revision_id===project.head_revision_id&&!drama" class="muted">登记剧本后可按集场添加配乐。</p>
 <section v-else-if="drama&&project.can_write&&project.revision_id===project.head_revision_id" class="score">
  <button class="btn" :aria-expanded="open" :disabled="busy" data-testid="open-score" @click="toggle">{{open?'收起配乐':cues.length?'继续配乐':'开始配乐'}}</button>
  <div v-if="open" class="workspace-score">
   <strong>{{project.manifest.name}} · 配乐</strong>
   <small v-if="!pending">加入本剧只登记名称和使用范围，不会生成音乐或扣费。</small>
   <div class="fields">
    <select data-testid="score-episode" v-model="episode" aria-label="配乐集数" :disabled="busy||pending||disabled" @change="scene=''">
     <option value="">全片</option><option v-for="ep in drama.episodes" :key="ep.key" :value="ep.key">{{ep.title}}</option>
    </select>
    <select v-if="current" data-testid="score-scene" v-model="scene" aria-label="配乐场次" :disabled="busy||pending||disabled">
     <option value="">整集</option><option v-for="sc in current.scenes" :key="sc.key" :value="sc.key">{{sc.title}}</option>
    </select>
   </div>
   <nav v-if="cues.length" aria-label="继续配乐">
    <RouterLink v-for="cue in cues" :key="cue.key" :to="dramaHref({projectId:project.project_id,tab:'music',kind:'music',material:cue.key,query:{}})">{{cue.name}}</RouterLink>
   </nav>
   <div class="fields">
    <input data-testid="score-name" aria-label="新配乐名称" v-model="title" maxlength="120" placeholder="新配乐名称" :disabled="busy||pending||disabled">
    <button data-testid="save-score" class="btn primary" :disabled="busy||disabled||(!pending&&(!valid||!title.trim()))" @click="save">{{terminal?'重读项目':pending?retry?'重试原提交':'查询保存结果':'加入本剧'}}</button>
   </div>
   <small v-if="!valid">当前集场已变化，请核对使用范围。</small>
   <p v-if="message" role="status">{{message}}</p>
  </div>
 </section>
</template>
<style scoped>
.score {margin:12px 0}
.workspace-score {padding:16px;display:grid;gap:12px;background:var(--shell-panel);border:1px solid var(--line);border-radius:12px;margin-top:8px}
.fields,nav {display:flex;flex-wrap:wrap;gap:8px}
select,input {flex:1;min-width:0;max-width:100%;color:inherit;background:var(--panel);font:inherit;border:1px solid var(--line);border-radius:8px;padding:9px}
nav a {color:var(--accent);overflow-wrap:anywhere}
</style>
