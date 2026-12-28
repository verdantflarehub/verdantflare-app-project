<script setup lang="ts">
import { computed, ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useHost } from '../../platform/host'
import { ProjectReader } from '../../platform/project-reader'
import { uploadAccessDenied,deliveryUploader,outputKinds,verifyOutput,type SavedUpload,type OutputKind } from '../../platform/delivery-import'
const props=defineProps<{reader:ProjectReader;editing?:boolean;initialEpisode?:string;master?:boolean}>()
const emit=defineEmits<{saved:[];pending:[]}>()
const {appSDK,dashboardHost}=useHost()
const project=props.reader.project!
const episodes=props.reader.content!.ai_short_drama!.episodes
const kind=ref<OutputKind>(props.editing?'edit':'master'),episode=ref(props.initialEpisode||''),file=ref<HTMLInputElement>()
const revoked=ref(false)
const busy=ref(false),message=ref(''),draft=ref<SavedUpload>(),ready=ref(false)
const elsewhere=computed(()=>props.master && draft.value && (draft.value.kind!=='master'||draft.value.episode_key!==props.initialEpisode))
let client:ReturnType<typeof deliveryUploader>|undefined,alive=true,verification:ProjectReader|undefined
watch(()=>props.initialEpisode,value=>{
 if(!busy.value&&!draft.value)episode.value=value||''
})
function restore(){
 try {
  draft.value=client?.pending()
  if(draft.value){emit('pending');kind.value=draft.value.kind;episode.value=draft.value.episode_key||''}
  else if(props.editing){episode.value=props.initialEpisode||'';if(!['edit','project'].includes(kind.value))kind.value='edit'}
  ready.value=!!client
 }catch{ready.value=false;message.value='无法读取上传记录，请保留原文件并重新打开成果页。'}
}
onMounted(()=>{
 try{client=deliveryUploader(appSDK,window.localStorage,project.project_id);restore()}
 catch{message.value='浏览器无法保留上传记录，请检查本地存储。'}
})
function forget(){
 if(revoked.value||!draft.value||busy.value)return
 try{client?.clear(draft.value);restore();message.value='已清除本页恢复记录，项目中的成果不受影响。'}
 catch{message.value='原操作已变化，请刷新核对。'}
}
async function run(selected?:File){
 if(elsewhere.value || (props.master && (!props.initialEpisode || episode.value!==props.initialEpisode || kind.value!=='master')))return
 if(selected && kind.value==='master' && !draft.value && !/\.(mp4|webm|mov|mxf|m4v|avi|mkv|ogv)$/i.test(selected.name) && !selected.type.startsWith('video/')){
  message.value=props.master?'请选择本集成片视频。':'请选择视频文件，其他文件请按对应用途上传。'
  return
 }
 if(!alive||revoked.value||busy.value||!ready.value||!client||!project.can_write||project.head_revision_id!==project.revision_id)return
 if(!selected&&!draft.value?.content_ref&&!draft.value?.artifact_id)return
 busy.value=true;dashboardHost.setDirty(true)
 try{
  message.value='正在核对原件…'
  const record=selected?await client.transfer(selected,project.revision_id,kind.value,episode.value):client.resume(draft.value!,project.revision_id)
  if(!alive)return
  message.value='正在登记项目成果…'
  const revision=await client.register(record)
  if(!alive)return
  verification=new ProjectReader(project.project_id,revision)
  await verification.load()
  if(!alive)return
  if(!verification.project||!verification.content)throw Error('尚未读到项目成果，请继续核对。')
  verifyOutput(record,verification.project,verification.content)
  client.clear(record)
  message.value='已登记为项目成果。'
  emit('saved')
 }catch(e){
  if(alive && uploadAccessDenied(e)){
   revoked.value=true
   ready.value=false
   draft.value=undefined
   client?.dispose()
   message.value='当前会话或上传权限已变化。原记录已保留，请重新打开项目。'
  }else if(alive)message.value=e instanceof Error&&/^[\u4e00-\u9fa5]/.test(e.message)?e.message:'上传未确认，请保留原文件并重试。'
 }finally{
  verification?.dispose();verification=undefined
  if(alive){busy.value=false;dashboardHost.setDirty(false);if(!revoked.value)restore()}
 }
}
function onFile(){
 const input=file.value, chosen=input?.files?.[0]
 if(!input||!chosen)return
 input.value=''
 void run(chosen)
}
onBeforeUnmount(()=>{
 alive=false;verification?.dispose();client?.dispose()
 if(busy.value)dashboardHost.setDirty(false)
})
</script>
<template>
<section class="import-output" aria-label="上传项目成果" :aria-busy="busy">
 <p v-if="elsewhere" role="status">另有上传待核对，请回到成果与交付清单继续。</p>
 <template v-else>
 <div v-if="!revoked && (!master || draft)" class="summary"><strong>{{draft?.filename||(editing?'导入剪辑表或后期工程':'上传本地成果')}}</strong>
  <small>{{(draft?.content_ref||draft?.artifact_id)?'原件已上传，继续核对项目登记。':draft?'请重新选择同一份本地原件。':'按用途归档，保留同名原件。单个文件最多 64 MiB。'}}</small>
 </div>
 <div v-if="!revoked" class="controls">
  <select v-if="episodes.length && !master" aria-label="成果所属范围" v-model="episode" :disabled="busy||!!draft">
   <option value="">全剧</option><option v-for="e in episodes" :key="e.key" :value="e.key">{{e.title}}</option>
  </select>
  <select v-if="!master" aria-label="成果用途" v-model="kind" :disabled="busy||!!draft">
   <option v-for="(label,key) in (editing && !draft ? {edit:outputKinds.edit,project:outputKinds.project} : outputKinds)" :key="key" :value="key">{{label}}</option>
  </select>
  <input ref="file" hidden type="file" :accept="master?'video/*,.mov,.mxf':undefined" @change="onFile">
  <button v-if="(draft?.content_ref||draft?.artifact_id)" data-testid="resume-delivery" class="btn primary" :disabled="busy||!ready" @click="run()">继续核对</button>
  <button v-else class="btn primary" :disabled="busy||!ready" @click="file?.click()">
   <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 16V3m-5 5 5-5 5 5M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4"/></svg>
   {{draft?'重选原件':master?'上传成片':'选择文件上传'}}
  </button>
  <button v-if="draft" class="btn" :disabled="busy" @click="forget">清除本地记录</button>
 </div>
 </template>
 <p v-if="message" role="status">{{message}}</p>
</section>
</template>
<style scoped>
.import-output,.controls{display:flex;align-items:center;flex-wrap:wrap;gap:10px}
.import-output{padding:16px 18px;border:1px solid var(--line);border-radius:14px;background:var(--panel);margin-bottom:20px}
.summary{display:grid;gap:6px;margin-right:auto;overflow-wrap:anywhere;min-width:0}
small,p{color:var(--muted);font-size:13px;line-height:1.5}
p{flex-basis:100%;margin:0}
select{max-width:min(240px,100%);background:var(--bg);color:var(--ink);border:1px solid var(--line);border-radius:8px;padding:8px 12px;font:inherit}
.btn,select{min-height:38px}
svg{width:17px;height:17px;fill:none;stroke:currentColor;stroke-width:1.7;stroke-linejoin:round;stroke-linecap:round}
</style>
