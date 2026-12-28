<script setup lang="ts">
import {onMounted,computed,ref,watch,onBeforeUnmount} from 'vue'
import {useHost} from '../platform/host'
import {readSingleChoice} from '../platform/shot-selection'
import {takeForRun,runProvider,serviceLabel,runPageItems,runShots,runKey} from '../platform/production-runs'
import type {ProjectReader} from '../platform/project-reader'
import type {ProjectOpen,RunRef,ProjectContent} from '../platform/project-content'
import type {RouteLocationRaw} from 'vue-router'
import { nativeRunTarget } from '../platform/route-links'
const props=defineProps<{project:ProjectOpen;drama?:ProjectContent['ai_short_drama'];selected?:RunRef;reader?:ProjectReader;version?:string;invalid?:boolean;to:(run:RunRef,version?:string)=>RouteLocationRaw}>()
const {appSDK}=useHost()
const shots = computed(() => runShots(props.drama,props.project.project_id))
type Take = Awaited<ReturnType<typeof takeForRun>>
const takes = ref(new Map<string,Take>())
const take = (run:RunRef) => takes.value.get(runKey(run))
const indexed = computed(()=>props.reader?.project?.manifest.files.some(f=>f.path?.startsWith('Candidates/video/')))
function links(run:RunRef) {
  // Don't display a shot-level selection while the task's own record is loading.
  if (indexed.value && run.service_id==='video' && !takes.value.has(runKey(run))) return []
  const item = take(run)
  if (item) return [item]
  if (item === null || props.version) return []
  return shots.value.get(runKey(run)) || []
}
const selectionHint=ref('')
const selectedShots = computed(() => props.selected ? links(props.selected) : [])
const denied = ref(false), offline = ref(typeof navigator !== 'undefined' && navigator.onLine === false)
let hidden = false, disposed = false
function visible() {
  return !props.invalid && !disposed && !hidden && !denied.value && !offline.value &&
    (typeof document === 'undefined' || document.visibilityState !== 'hidden')
}
const refs=computed(()=>props.project.manifest.run_refs||[])
const offset=ref(0),busy=ref(false),error=ref(false),results=ref<ReturnType<typeof runPageItems>>([])
const states=computed(()=>results.value.map(item=>item.label))
const page=computed(()=>refs.value.slice(offset.value,offset.value+6))
const selectedIndex=computed(()=>refs.value.findIndex(r=>r.run_id===props.selected?.run_id&&r.service_id===props.selected?.service_id))
const videoOrder = computed(() => props.selected?.service_id==='video' && props.selected.run_id.startsWith('video_order_'))
const nativeRun = computed(() => {
  const run=props.selected
  if (!run) return
  const task=results.value[selectedIndex.value-offset.value]?.task
  if (videoOrder.value && !task) return null
  return nativeRunTarget(run.service_id, task || run.run_id)
})
const verified = computed(() => selectedIndex.value >= 0 && !!states.value[selectedIndex.value-offset.value])
const serviceVerified = computed(() => verified.value && states.value[selectedIndex.value-offset.value] !== '暂不可核实')
const opening = ref(false), openError = ref(false)
let navigation:AbortController|undefined
function cancelNavigation(){
  navigation?.abort()
  opening.value=false
  openError.value=false
}
async function openRun() {
  const target = nativeRun.value
  if (!visible() || !target || !serviceVerified.value || opening.value) return
  const op = new AbortController()
  navigation=op
  opening.value=true
  openError.value=false
  try {
    await appSDK.capabilities.call('navigation.openApp',{appId:target.appId,path:target.path},{signal:op.signal})
  } catch {
    if (!op.signal.aborted) openError.value=true
  } finally {
    if (!op.signal.aborted) opening.value=false
  }
}
let controller:AbortController|undefined
async function readTakes(signal:AbortSignal) {
  const reader=props.reader
  if (!reader?.content?.ai_short_drama || (!indexed.value && !props.version)) return
  const targets=props.selected ? [props.selected] : page.value
  const version=props.selected ? props.version : undefined
  await Promise.all(targets.map(async run=>{
    if(run.service_id!=='video')return
    const id=runKey(run)
    try {
      const result=await takeForRun(reader,run,version,signal)
      if (result && props.selected && !signal.aborted) {
        const choice=await readSingleChoice(reader,result.position,signal)
        if (signal.aborted) return
        if (choice?.key) result.selected=choice.key===result.key
        selectionHint.value=choice?.conflict?'有不同选用记录':choice?.unknown?'选用待核对':
          choice?.combined && result.selected?'原分镜 · 恢复后使用':''
      }
      if (!signal.aborted) takes.value.set(id,result)
    } catch {
      if (!signal.aborted) takes.value.set(id,null)
    }
  }))
}
async function refresh(){
  controller?.abort()
  if (!visible()) { busy.value=false; return }
  const op=new AbortController()
  controller=op
  error.value=false
  if(!refs.value.length){busy.value=false;return}
  const {project_id,revision_id}=props.project
  busy.value=true
  try{
    const response=await appSDK.app.request({method:'POST',path:'/api/v1/project/run_status',body:{project_id,revision_id,offset:offset.value}},{signal:op.signal})
    if(op.signal.aborted)return
    if (response.status === 401 || response.status === 403) {
      denied.value=true
      pause()
      return
    }
    if(response.status!==200)throw Error()
    const previousTask=nativeRun.value?.path
    results.value=runPageItems(response.data,project_id,revision_id,offset.value,refs.value)
    if (!serviceVerified.value || nativeRun.value?.path!==previousTask) cancelNavigation()
    await readTakes(op.signal)
  }catch{if(!op.signal.aborted){error.value=true;results.value=[];cancelNavigation()}}
  finally{if(!op.signal.aborted)busy.value=false}
}
function load(index:number){offset.value=index;takes.value.clear();results.value=[];void refresh()}
watch([() => props.project.project_id, () => props.project.revision_id, selectedIndex, () => props.invalid, () => props.version, () => props.reader], ([id,revision,index], previous) => {
  cancelNavigation()
  const backToList = previous?.[0] === id && previous[1] === revision && index === -1
  load(backToList ? offset.value : Math.floor(Math.max(0,index)/6)*6)
},{immediate:true})
let timer:ReturnType<typeof setInterval>|undefined
function pause() {
  cancelNavigation()
  controller?.abort()
  busy.value=false
  takes.value.clear()
  results.value=[]
}
function resume() {
  if (visible() && !busy.value) void refresh()
}
function network() {
  offline.value=typeof navigator !== 'undefined' && navigator.onLine === false
  if (visible()) resume()
  else pause()
}
const actor = JSON.stringify(appSDK.context.get())
const stopContext = appSDK.context.subscribe(next => {
  if (JSON.stringify(next) !== actor) {
    denied.value=true
    pause()
  }
})
const stop=appSDK.lifecycle.subscribe(event=>{
  if(event==='dispose') disposed=true
  if(event==='hidden'||event==='dispose'){hidden=true;pause()}
  if(event==='active'){hidden=false;resume()}
})
onMounted(()=>{
  if (typeof window === 'undefined' || typeof document === 'undefined') return
  window.addEventListener?.('online',network)
  window.addEventListener?.('offline',network)
  document.addEventListener?.('visibilitychange',network)
  timer=setInterval(()=>{
    if(error.value || states.value.some((s,i)=>s==='排队中'||s==='进行中'||
      (s==='暂不可核实' && ['image','video','music','speech'].includes(runProvider(page.value[i]?.service_id))))) resume()
  },30000)
})
onBeforeUnmount(()=>{
  disposed=true
  if(timer!==undefined)clearInterval(timer)
  if (typeof window !== 'undefined' && typeof document !== 'undefined') {
    window.removeEventListener?.('online',network)
    window.removeEventListener?.('offline',network)
    document.removeEventListener?.('visibilitychange',network)
  }
  stop()
  stopContext()
  pause()
})
</script>
<template>
<p v-if="denied" role="alert">当前账号无法继续查看这些任务，请重新打开项目。</p>
<p v-else-if="invalid" class="empty">当前修订无法定位这项任务，请从制作进度重新选择。</p>
<section class="runs" :aria-busy="busy" v-else-if="refs.length">
 <header><h3>制作进度</h3><span>{{ refs.length }} 项关联任务</span><button class="btn" data-testid="refresh-runs" :disabled="busy || offline" @click="refresh">刷新状态</button></header>
 <p role="status" v-if="offline">连接中断，恢复后将核对本页任务。</p>
 <p role="status" v-else-if="error">暂时无法核对任务状态，请刷新后重试。</p>
 <div class="rows">
   <template v-for="(r,i) in page" :key="r.service_id+':'+r.run_id">
     <component v-if="!selected||i+offset===selectedIndex" :is="selected?'div':'RouterLink'" :to="selected?undefined:to(r,take(r)?.key)" class="line">
       <span class="summary">
         <span>{{serviceLabel(r.service_id)}}<template v-if="!links(r).length"> · {{offset+i+1}}</template></span>
         <template v-if="links(r).length">
           <strong>{{links(r)[0].title}}</strong>
           <span>{{links(r)[0].location}}<template v-if="links(r).length>1"> · 共 {{links(r).length}} 个镜头</template></span>
         </template>
       </span>
       <small :class="{done:states[i]==='已完成',running:states[i]==='进行中'}">{{states[i] || (busy?'核对中…':'暂不可核实')}}</small>
     </component>
   </template>
 </div>
 <ul v-if="selectedShots.length" class="linked">
   <li v-for="(shot,i) in selectedShots" :key="i">
     <RouterLink v-if="shot.href && verified" :to="shot.href">{{shot.location}} · {{shot.title}}</RouterLink>
     <span v-else>{{shot.location}} · {{shot.title}}</span>
     <small>{{ selected && take(selected) ? selectionHint || (shot.selected ? '此版已选用' : '此版未选用') : (shot.selected?'镜头已选用成果':'镜头未选用成果') }}</small>
   </li>
 </ul>
 <footer v-if="selected && verified">
   <span v-if="openError" role="alert">无法打开原任务，请确认服务可用且有访问权限。</span>
   <span v-if="(nativeRun || videoOrder) && !serviceVerified" role="status">暂时无法核对原任务，请刷新状态后重试。</span>
   <button v-else-if="nativeRun" type="button" class="btn" data-testid="open-native-run" :disabled="opening" @click="openRun">{{ opening ? '正在打开原任务…' : '打开原任务' }}</button>
   <span v-else>当前服务未提供原任务入口。</span>
 </footer>
 <footer v-if="!selected&&refs.length>6">
  <button class="btn" :disabled="!offset" @click="load(offset-6)">上一页</button>
  {{offset+1}}–{{offset+page.length}} / {{refs.length}}
  <button class="btn" data-testid="next-runs" :disabled="offset+page.length>=refs.length" @click="load(offset+6)">下一页</button>
 </footer>
</section>
</template>
<style scoped>
.runs{padding:18px 22px;background:var(--shell-panel);border-radius:12px;margin-block:16px}
header,footer,.line{display:flex;align-items:center;gap:12px;flex-wrap:wrap}
h3{margin:0 auto 0 0;font-size:16px}
header span,small,footer{color:var(--muted);font-size:13px;font-variant-numeric:tabular-nums}
.rows{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,max(260px,calc((100% - 20px) / 3))),1fr));gap:10px;margin-top:16px}
.line{padding:14px;border-radius:8px;background:var(--panel);color:inherit;text-decoration:none;justify-content:space-between}
.summary{display:grid;gap:4px;min-width:0;flex:1;overflow-wrap:anywhere}
.summary strong{font-weight:600;line-height:1.45}
.summary strong+span{font-size:13px;color:var(--muted)}
.linked{list-style:none;padding:0;margin:12px 0 0;max-height:340px;overflow:auto}
.linked li{display:flex;justify-content:space-between;align-items:baseline;gap:16px;padding:10px 0;border-bottom:1px solid var(--line);overflow-wrap:anywhere}
a.line:hover{background:var(--selected)}
.linked a{color:var(--accent);line-height:1.6}
.linked a:hover{text-decoration:underline}
small{white-space:nowrap}.done{color:var(--accent)}.running{color:var(--amber)}
footer{justify-content:flex-end;margin-top:14px}
</style>
