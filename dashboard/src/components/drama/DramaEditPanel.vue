<script setup lang="ts">
import {useProductionWatch} from '../../platform/production-watch'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import {firstFrameRequest,inspectFrame,frameIdentity, savedShotWork, readShotRun, shotFrames, shotIntent, shotAt} from '../../platform/shot-work'
import {manuscriptText} from '../../platform/manuscript'
import ProjectMedia from '../ProjectMedia.vue'
import ShotPlayback from '../ShotPlayback.vue'
import type { RunRef } from '../../platform/project-content'
import { singleChoice, originalShots, rangeKey } from '../../platform/shot-selection'
import { workbench, type ReviewShots } from '../../platform/workbench'
import ShotComparison from './ShotComparison.vue'
import { reviewScope, newDecision, restoreDecision, candidateKey, type Decision } from '../../platform/crew-decision'
import { accessStatus } from '../../platform/client'
import { callTool } from '../../platform/mcp'
import { rangeLabel, readProduction, reviewForShot, type WorkPage, type WorkItem } from '../../platform/production-board'
import { useHost } from '../../platform/host'
import { ProjectReader, readerError } from '../../platform/project-reader'
import { createProjectEditor, hasProjectEditRecovery, verifyEditReadback } from '../../platform/project-edit'
import { allowsRewrite, previewChange, draftOf, checkEditAccess } from '../../platform/drama-rewrite'
import { matchesPendingEdit, textComparison, orderedDramaEdit, type DramaChoice } from '../../platform/drama-edit'

const props = defineProps<{ reader: ProjectReader; choices: DramaChoice[]; shotDetail: boolean; playerOnly?: boolean; playingRange?: string; reviewHost?: HTMLElement; playingTake?: string; playingRun?: RunRef | null }>()
const emit = defineEmits<{ saved: []; tasks:[rows:WorkItem[]] }>()
const { appSDK, dashboardHost } = useHost()
const project = props.reader.project!
const open = ref(false), busy = ref(false), pending = ref(false), terminal = ref(false)
const retryOriginal = ref(false)
const input = ref(''), proposed = ref(''), message = ref('')
const index = ref(props.choices.length === 1 ? 0 : -1)
const selected=computed(()=>props.choices[index.value])
const loadedDocument=ref<{id:string;text:string}>()
const reading=ref(false),documentError=ref('')
let documentEpoch=0
const choice=computed(()=>{
  const row=selected.value
  if(!row?.documentId)return row
  const loaded=loadedDocument.value
  if(loaded?.id===row.documentId)return {...row,original:loaded.text}
})
const comparison = computed(()=>textComparison(choice.value?.original ?? '',proposed.value))
const scope = appSDK.context.get()
const draftKey = computed(() => 'project.dialog.' + JSON.stringify([scope.userId, scope.organizationId, scope.stationId, scope.appId, scope.installationId, project.project_id, project.revision_id, choice.value?.target]))
let editor: ReturnType<typeof createProjectEditor> | undefined
const previewKey=computed(()=>draftKey.value+'.rewrite')
const rewriteAbort=new AbortController()
const rewriting=ref(false),available=ref(false),manual=ref(false),manualText=ref('')
let lookup:AbortController|undefined
const verifying=ref(false)
const canSave=ref(false)
function localDrafts() {
  try { return window.sessionStorage } catch { return undefined }
}
// Preserve the current page's drafts across object changes even if storage
// is denied or full. Do not use this fallback to authorize a remote request.
const localOnly = new Map<string,string|null>()
function writeDraft(key:string, value:string|null) {
  try {
    if (value===null) window.sessionStorage.removeItem(key)
    else window.sessionStorage.setItem(key,value)
    localOnly.delete(key)
  } catch {
    localOnly.set(key,value)
    message.value='草稿仅保留在本页，离开或刷新后将丢失。'
  }
}
function readDraft(key:string) {
  if (localOnly.has(key)) return localOnly.get(key)
  try {return window.sessionStorage.getItem(key)} catch {return null}
}
const canRewrite=computed(()=>!!choice.value && available.value && allowsRewrite(choice.value))
const addingLook=computed(()=>choice.value?.target.kind==='new_look')
const nameField=computed(()=>addingLook.value || choice.value?.target.kind==='state_name')
const manualKey=computed(()=>draftKey.value+'.manual')
function setMode(value:boolean){
  if (busy.value || manual.value===value) return
  proposed.value=''
  manual.value=value
  message.value=''
}
watch(manualText,text=>{
  if (restoring||!choice.value||!manual.value)return
  proposed.value=''
  writeDraft(manualKey.value,text===choice.value.original?null:text)
},{flush:'sync'})
let restoring=false
function rejectProposal(){
  proposed.value=''
  writeDraft(previewKey.value,null)
}
let alive = true
const reviews=ref<ReturnType<typeof reviewForShot>>([])
const originalClips=ref(new Map<string,ReviewShots['current']>())
function originalsFor(row:WorkItem) {
  return (row.shot_keys??[]).map(key=>originalClips.value.get(key)??{key,file:undefined})
}
const activeRanges=ref<WorkItem[]>([])
const adopted=ref<ReturnType<typeof reviewForShot>>([])
const feedback=ref<Record<string,string>>({})
const reviewStatus=ref('')
const decision=ref<Decision>()
const target=props.choices[0]?.target
const key=props.shotDetail && target?.kind==='shot' ? reviewScope(scope,project.project_id,project.revision_id,target) : ''
const shot=computed(()=>key?shotAt(props.reader.content?.ai_short_drama,target):undefined)
const frames=computed(()=>shot.value && target?.kind==='shot'
  ? shotFrames(shot.value,project.manifest.files,workbench(project)[['frame',target.episode,target.scene,target.key].join('/')]?.adopted)
  : [])
const frameKey=key+'.frame'
const selectedFrame=ref(key?readDraft(frameKey)||'':'')
const frame=computed(()=>frames.value.length===1?frames.value[0]:frames.value.find(f=>f.file===selectedFrame.value))
const frameVisible=ref(false)
const statusText=ref(''),checking=ref(false)
const completedRun=ref(false)
const statusRun=computed(()=>props.playingRun===undefined ? shot.value?.run_ref : props.playingRun)
const progress=computed(()=>{
  const text=statusText.value
  if (!completedRun.value || !shot.value) return text
  const choice=singleSelected.value
  if (choice?.unknown || choice?.conflict) return text+'。选用待核对。'
  const id=choice?.file
  const linked=id && shot.value.result_file_ids?.includes(id) && project.manifest.files.some(f=>f.file_id===id)
  if (props.playingTake) return text+(linked && id===props.playingTake?'。此条已选用。':'。此条未选用。')
  return text+(linked?'。本镜头已有选用成片。':'。本镜头尚未登记选用成片。')
})
const workDraftKey=key+'.work'
const work=ref(savedShotWork(key?readDraft(workDraftKey):null))
const workDraft=computed(()=>work.value.text)
function sourceOf(id?:string) {
  return id?frameIdentity(project.manifest.files.find(f=>f.file_id===id)):''
}
// A crew selection is not the shot's general image. Its video draft stays
// bound to the selection event even if the same file is used again.
function videoKey(row:WorkItem) {
  const fixed = sourceOf(row.selected_file?.file_id)
  if (!key || !fixed || !row.selected_event_id || !row.generation || !row.task_id) return ''
  return key+'.firstFrame.'+JSON.stringify([row.task_id,row.generation,row.selected_event_id,fixed])
}
const videoId=ref(''), videoText=ref(''), seconds=ref(''), localVideo=ref(false)
const videoSource=computed(()=>videoId.value && adopted.value.find(({row,kind})=>kind==='image' && videoKey(row)===videoId.value))
watch(videoSource,source=>{
  if(!source)videoId.value=''
})
function storeVideo() {
  if (!videoId.value || !videoSource.value || !active()) return
  const data = {text:videoText.value,seconds:seconds.value}
  writeDraft(videoId.value, data.text || data.seconds ? JSON.stringify(data) : null)
  localVideo.value=localOnly.has(videoId.value)
}
watch([videoText,seconds],storeVideo,{flush:'sync'})
const videoHint=ref('')
// A title can name several shots. Carry the user's instruction only to
// one of the matching selections that were on screen when they asked.
let frameOptions=new Set<string>()
watch([input,manual,open],()=>frameOptions.clear(),{flush:'sync'})
function requestFirstFrame(){
  frameOptions.clear()
  const request=firstFrameRequest(input.value)
  if(!request || !active())return
  if(paused.value || failed.value || loading.value || verifying.value || outdated.value){
    message.value='请等当前镜头的权限和作品核对完成后再试。'
    return
  }
  const images=adopted.value.filter(({row,kind})=>kind==='image' && videoKey(row))
  const matches=images.filter(({row})=>!request.title || row.brief.trim()===request.title)
  if(matches.length!==1){
    frameOptions=new Set(matches.map(({row})=>videoKey(row)))
    message.value=!images.length?'本镜头暂无可用作首帧的已采用图片。要求已保留。':
      matches.length?'匹配到多张图片，请在目标作品旁点「用作视频首帧」。':'没有匹配的已采用图片，请核对作品名或在作品旁选择。'
    return
  }
  return useFirstFrame(matches[0].row,request)
}
async function useFirstFrame(row:WorkItem, request?:ReturnType<typeof firstFrameRequest>) {
  const id=videoKey(row)
  const ready=()=>active() && !paused.value && !loading.value && !busy.value && !pending.value && !failed.value && !outdated.value && !verifying.value
  const matches=()=>adopted.value.some(item=>item.kind==='image' && videoKey(item.row)===id)
  if (!id || !ready() || !matches()) return
  // A new adoption can reuse the very same file between two polls. Recheck
  // the event and editing scope together before reading any stored draft.
  const instruction=input.value
  const mode=manual.value
  const check=open.value ? recheckAccess() : toggle()
  const attempt=lookup
  const [confirmed]=await Promise.all([check,loadReviews()])
  if (!open.value || !ready() || lookup!==attempt || attempt?.signal.aborted ||
      input.value!==instruction || manual.value!==mode) return
  if (!confirmed) {
    message.value='暂时无法核对编辑权限，请稍后重试。'
    return
  }
  const selected=adopted.value.filter(item=>item.kind==='image' && videoKey(item.row) &&
    (request ? !request.title || item.row.brief.trim()===request.title : videoKey(item.row)===id))
  if (selected.length!==1 || videoKey(selected[0].row)!==id) {
    message.value='已采用作品有变化，请重新选择首帧。'
    return
  }
  if(!request && frameOptions.has(id))request=firstFrameRequest(input.value)
  frameOptions.clear()
  message.value=''
  videoHint.value=''
  videoId.value=''
  seconds.value=''
  videoText.value=''
  localVideo.value=localOnly.has(id)
  try {
    const saved=JSON.parse(readDraft(id)||'null')
    if (typeof saved?.text==='string' && saved.text.length<=3000 && typeof saved.seconds==='string' && saved.seconds.length<=12) {
      videoText.value=saved.text
      seconds.value=saved.seconds
    }
  } catch { message.value='未能读取首帧草稿，请核对制作要求。' }
  videoId.value=id
  if(request){
    if(request.text.length>3000){
      videoHint.value='画面要求超过 3000 字，原话留在修改要求中，请精简后再试。'
    }else if((request.text && videoText.value && request.text!==videoText.value) ||
             (request.seconds && seconds.value && request.seconds!==seconds.value)){
      videoHint.value='此图已有不同的草稿，已保留原稿。收起后可核对刚才的要求。'
    }else{
      if(request.text)videoText.value=request.text
      if(request.seconds)seconds.value=request.seconds
      if(!localVideo.value) input.value=''
    }
  }
  await nextTick()
  if (videoSource.value) {
    dialog.value?.querySelector?.<HTMLTextAreaElement>('textarea.video-request')?.focus?.()
    dialog.value?.scrollIntoView?.({block:'nearest'})
  }
}
const workFrame=computed(()=>work.value.source ? frames.value.find(f=>sourceOf(f.file)===work.value.source) : undefined)
const currentSource=computed(()=>sourceOf(frame.value?.file))
const intent=computed(()=>!manual.value&&shot.value?shotIntent(input.value):'edit')
const submitLabel=computed(()=>({frame:'查看当前画面',firstFrame:'填写首帧草稿',status:'查看制作进度',produce:'暂存制作要求',edit:'预览改稿'})[intent.value])
let statusAbort:AbortController|undefined
let terminalRun=false
const frameHint=computed(()=>frame.value?'画面已在作品区展开。':frames.value.length?'请选择本镜头的一张画面。':'本镜头尚无可核对的原图或已选画面。')
const queryPaused=computed(()=>paused.value || outdated.value)
const queryDisabled=computed(()=>intent.value==='frame'?queryPaused.value:intent.value==='status' && (queryPaused.value || checking.value))
function hideFrame(){
  frameVisible.value=false
  if(message.value===frameHint.value)message.value=''
}
function showFrame(){
  if(!active()||!shot.value||queryPaused.value)return
  frameVisible.value=true
  message.value=frameHint.value
}
function chooseFrame(file:string){
  if(!active()||!frames.value.some(f=>f.file===file))return
  selectedFrame.value=file
  showFrame()
  writeDraft(frameKey,file)
}
function stopStatus(){
  statusAbort?.abort()
  terminalRun=false
  checking.value=false
  completedRun.value=false
  statusText.value=''
}
async function checkRun(){
  if(!active()||!open.value||!shot.value||checking.value||paused.value||outdated.value)return
  const run=statusRun.value
  if(!run){
    statusText.value=props.playingRun===null?'暂时无法核对当前条次的原任务。':'本镜头还没有登记制作任务。'
    return
  }
  const op=statusAbort=new AbortController()
  checking.value=true
  terminalRun=false
  if(!statusText.value)statusText.value='正在核对原任务…'
  try{
    const result=await readShotRun(appSDK,project,run,op.signal)
    if(!active()||op.signal.aborted)return
    terminalRun=['已完成','未成功','已取消'].includes(result.status)
    completedRun.value=result.status==='已完成'
    statusText.value=result.service+' · '+result.status
  }catch(error){
    if(!active()||op.signal.aborted)return
    if(error instanceof Error&&error.name==='ProjectAccessChanged'){denyAccess(error.message);return}
    completedRun.value=false
    statusText.value='暂时无法核对原任务，可重新查询。'
  }finally{if(!op.signal.aborted)checking.value=false}
}
const inputStatus=ref('')
let inputCheck:AbortController|undefined
function stopInputCheck(){
  inputCheck?.abort()
  inputCheck=undefined
  inputStatus.value=''
}
async function checkInput(){
  stopInputCheck()
  const file=project.manifest.files.find(f=>f.file_id===workFrame.value?.file)
  if(!active()||queryPaused.value||!target||!file||!workDraft.value)return
  const check=inputCheck=new AbortController()
  inputStatus.value='正在核对画面格式和大小…'
  try{
    const result=await inspectFrame(appSDK,project,target,file,check.signal)
    if(active()&&!check.signal.aborted)inputStatus.value=result
  }catch(error){
    if(!active()||check.signal.aborted)return
    if(error instanceof Error && ['ProjectAccessChanged','ProjectRevisionChanged'].includes(error.name)){
      outdated.value=error.name==='ProjectRevisionChanged'
      denyAccess(error.message)
      return
    }
    inputStatus.value='暂时无法核对画面导入条件。'
  }
}
function storeWork(text:string,source:string){
  work.value={text,source}
  writeDraft(workDraftKey,text?JSON.stringify({format:'shot-work-v1',text,source}):null)
  void checkInput()
}
function retainWork(){
  if(!active()||!shot.value||!input.value.trim())return
  showFrame()
  storeWork(input.value,workDraft.value?work.value.source:currentSource.value)
  if(!localOnly.has(workDraftKey))input.value=''
}
function bindWork(){
  if(!active()||busy.value||!workDraft.value||!currentSource.value)return
  storeWork(workDraft.value,currentSource.value)
}
function resumeWork(){
  if(!active()||busy.value||pending.value||input.value)return
  setMode(false)
  if(workFrame.value)chooseFrame(workFrame.value.file)
  else showFrame()
  input.value=workDraft.value
}
function clearWork(){
  if(active()&&!busy.value)storeWork('','')
}
const failed=ref(false), stale=ref(false), loading=ref(false)
const identity=JSON.stringify(scope)
const active=()=>alive && !stale.value && JSON.stringify(appSDK.context.get())===identity
const accessWarning=ref(''),outdated=ref(false)
function denyAccess(reason:string){
  invalidate()
  accessWarning.value=reason
}
function invalidate(){
  stale.value=true
  stopInputCheck()
  stopStatus()
  frameVisible.value=false
  reviews.value=[]
  activeRanges.value=[]
  adopted.value=[]
  decision.value=undefined
  open.value=false
  lookup?.abort()
  rewriteAbort.abort()
  editor?.dispose()
}
const stopContext=appSDK.context.subscribe(c=>{if(JSON.stringify(c)!==identity)invalidate()})
const stopLifecycle=appSDK.lifecycle.subscribe(event=>{
  if(event==='dispose')invalidate()
})
function feedbackKey(row:Decision|WorkItem){return key+'.feedback.'+candidateKey(row)}
watch(feedback,values=>{
  if(!active())return
  for(const {row} of reviews.value){
    const text=values[candidateKey(row)] || ''
    const storageKey=feedbackKey(row)
    if((readDraft(storageKey)||'')!==text) writeDraft(storageKey,text||null)
  }
},{deep:true,flush:'sync'})
let reviewSequence=0
const paused=useProductionWatch(()=>{
  if (key && !outdated.value) {
    void loadReviews()
    if(open.value && statusRun.value && !terminalRun)void checkRun()
  }
}, offline=>{
  if (!key) return
  stopStatus()
  stopInputCheck()
  hideFrame()
  frameOptions.clear()
  ++reviewSequence
  loading.value=false
  reviews.value=[]
  activeRanges.value=[]
  adopted.value=[]
  failed.value=true
  if (offline) reviewStatus.value='网络已断开，恢复后会重新核对本镜头作品。'
}, Boolean(key))
watch(paused, suspended => {
  recheckAccess()
  if(!suspended && open.value && workFrame.value)void checkInput()
}, {flush:'sync'})
// A resume while a decision is in flight may be the last wake-up for 30s.
// Coalesce those reads, never the decision itself.
let reviewRefreshDue=false
watch(busy, running=>{
  if (!running && reviewRefreshDue) queueMicrotask(()=>{
    if (reviewRefreshDue && active() && !paused.value && !outdated.value) void loadReviews(true)
  })
},{flush:'sync'})
async function loadReviews(preserveMessage=false) {
  const body=props.reader.content?.ai_short_drama
  if (!key || target?.kind!=='shot' || !body || !active() || paused.value || loading.value || outdated.value) return
  if (busy.value) { reviewRefreshDue=true; return }
  reviewRefreshDue=false
  const sequence=++reviewSequence
  const current=()=>active() && !paused.value && sequence===reviewSequence
  loading.value=true
  failed.value=false
  if(!preserveMessage)reviewStatus.value=''
  try {
    const rows=await readProduction(cursor=>{
      if(!current())throw Error()
      return callTool<WorkPage>('project.crew_task_list',{project_id:project.project_id,include_production:true,limit:100,...(cursor?{cursor}:{})},project.project_id)
    },{project:project.project_id,revision:project.revision_id})
    if (!current()) return
    activeRanges.value=rows.filter(r=>r.target_kind==='shot_range' && r.phase==='selected' &&
      r.episode_key===target.episode && r.scene_key===target.scene && r.selection_event_id && r.selected_event_id)
    const next=reviewForShot(body.episodes, rows, target, project.manifest.files,project.revision_id)
    adopted.value=reviewForShot(body.episodes,rows,target,project.manifest.files,project.revision_id,true)
    if(props.playerOnly)emit('tasks',rows)
    else originalClips.value=[...next,...adopted.value].some(item=>item.row.target_kind==='shot_range')
      ? originalShots(body.episodes,project,rows,target.episode,target.scene) : new Map()
    reviews.value=next
    feedback.value=Object.fromEntries(next.map(({row})=>[candidateKey(row),readDraft(feedbackKey(row))||'']))
    const raw=readDraft(key)
    decision.value=undefined
    if(raw!=null){
      try{ decision.value=restoreDecision(raw,project.project_id,project.revision_id) }
      catch {failed.value=true;reviewStatus.value='无法核对原审核记录，请保留当前标签页并检查任务状态。'}
    }
  } catch (error) {
    if (current()) {
      if (accessStatus(error)) {
        denyAccess('当前账号已无审核权限，请重新打开项目。')
        return
      }
      reviews.value=[]
      activeRanges.value=[]
      adopted.value=[]
      failed.value=true
      if (error instanceof Error && error.name==='ProjectRevisionChanged') {
        outdated.value=true
        accessWarning.value=error.message
        canSave.value=false
        if(!pending.value)invalidate()
      } else reviewStatus.value='暂时无法核对本镜头待审任务。'
    }
  } finally {if (sequence===reviewSequence) loading.value=false}
}
const reviewLocked=computed(()=>paused.value || verifying.value || busy.value || pending.value ||
  failed.value || loading.value || outdated.value)
async function reviewAction(submit: () => void) {
  if (!active() || !key || reviewLocked.value) return
  if (!open.value) {
    // The text editor normally checks this on open. A decision made directly
    // under a take must also stop on a pending edit or a changed revision.
    const sequence = reviewSequence
    const allowed = await recheckAccess(true)
    if (!active() || reviewLocked.value || sequence !== reviewSequence || open.value) return
    if (!allowed) {
      reviewStatus.value='暂时无法核对审核权限，请重试。'
      return
    }
  }
  try {
    if (hasProjectEditRecovery(scope,window.localStorage,project.project_id)) {
      reviewStatus.value='项目还有保存结果待确认，请先回到原对象核对。'
      return
    }
  } catch {
    reviewStatus.value='无法核对项目保存记录，本次未提交。'
    return
  }
  submit()
}
function mediaDenied(){
  denyAccess('当前账号无法继续查看审核画面，请重新打开项目。')
}
const unavailableRanges=computed(()=>props.playerOnly ? [] : activeRanges.value.filter(r=>target?.kind==='shot' &&
  r.shot_keys?.includes(target.key) && !adopted.value.some(item=>item.row.task_id===r.task_id)))
function decide(row:WorkItem,action:Decision['action']){
  if (!active() || reviewLocked.value || decision.value || !key ||
      !(action==='restore_shots' ? activeRanges.value.includes(row) && target?.kind==='shot' && row.shot_keys?.includes(target.key)
        : reviews.value.some(item=>item.row===row))) return
  const item=reviews.value.find(item=>item.row===row)
  if (props.playerOnly) {
    const shown=action==='restore_shots' ? adopted.value.find(entry=>entry.row.task_id===row.task_id &&
      entry.row.selection_event_id===row.selection_event_id) : item
    if (!shown || !inPlayer(shown) || shown.file.file_id!==props.playingTake) return
  } else if (item && inPlayer(item) && item.file.file_id!==props.playingTake) return
  let previous:string|undefined
  if (action==='select' && row.target_kind==='shot_range') {
    const selected=activeRanges.value.find(r=>r.shot_keys?.some(k=>row.shot_keys?.includes(k)))
    if (selected && JSON.stringify(selected.shot_keys)===JSON.stringify(row.shot_keys)) {
      previous=selected.selection_event_id
    } else if (selected) {
      reviewStatus.value=rangeLabel(selected)+' 已选用。请先在该段恢复分镜选用。'
      return
    }
  }
  let request:Decision
  try {request=newDecision(project.project_id,project.revision_id,row,action,props.playerOnly?'':feedback.value[candidateKey(row)]||'',previous)}
  catch(error){reviewStatus.value=readerError(error);return}
  try {
    const storage=window.sessionStorage
    if(storage.getItem(key)!==null) throw Error()
    storage.setItem(key,JSON.stringify(request))
    if(storage.getItem(key)!==JSON.stringify(request))throw Error()
  } catch {reviewStatus.value='无法保留审核记录，本次未提交。请检查浏览器存储。';return}
  decision.value=request
  void submitDecision()
}
async function submitDecision(){
  if(!active() || reviewLocked.value || !decision.value)return
  const request=decision.value
  const original=JSON.stringify(request)
  busy.value=true
  reviewStatus.value=''
  try {
    const storage=window.sessionStorage
    if(storage.getItem(key)!==original) {
      reviewStatus.value='审核记录已变化，正在重新核对。'
      reviewRefreshDue=true
      return
    }
    const result=await appSDK.app.request({method:'POST',path:'/api/v1/project/crew_task',body:JSON.parse(original)})
    if(!active())return
    const receipt=result.data as {event_id?:string;phase?:string;generation?:string}
    if(accessStatus(result) || accessStatus(result.data)){
      denyAccess('当前账号已无审核权限，请重新打开项目。')
      return
    }
    const rejected=[400,409].includes(result.status)
    if (!rejected && (result.status!==200 || receipt?.event_id!==request.event_id ||
        receipt.generation!==request.generation || receipt.phase!==({select:'selected',revise:'working',restore_shots:'waiting_human'}[request.action])))throw Error()
    if(storage.getItem(key)!==original) {
      reviewStatus.value='审核记录已变化，正在重新核对。'
      reviewRefreshDue=true
      return
    }
    storage.removeItem(key)
    decision.value=undefined
    reviews.value=reviews.value.filter(({row})=>candidateKey(row)!==candidateKey(request))
    if(rejected){
      failed.value=true
      reviewStatus.value=result.status===409?'项目或候选已变化，请核对当前版本。':'审核请求未通过校验，请重新读取。'
      return
    }
    writeDraft(feedbackKey(request),null)
    reviewStatus.value=request.action==='restore_shots'?'已恢复分镜选用，合拍版仍可审看。':
      request.action==='select'?'已采用原候选。':'已退回原任务继续返修。'
    busy.value=false
    await loadReviews(true)
    if(active()&&!failed.value) {
      if(request.action!=='restore_shots')reviews.value=reviews.value.filter(({row})=>candidateKey(row)!==candidateKey(request))
      if(request.action==='select'&&!adopted.value.some(({row})=>row.task_id===request.task_id&&row.generation===request.generation&&row.selected_event_id===request.submission.candidate_event_id)){
        reviewStatus.value+='尚未从当前修订核对到作品。'
      } else if (props.playerOnly && request.action==='select') reviewStatus.value=''
      else if (props.playerOnly && request.action==='restore_shots') reviewStatus.value='已恢复分镜选用。'
    }
  } catch (error) {
    if (!active()) return
    if (accessStatus(error)) denyAccess('当前账号已无审核权限，请重新打开项目。')
    else reviewStatus.value='回执未确认，请重试原决定。'
  }
  finally {busy.value=false}
}
function restore() {
  message.value = ''
  proposed.value = ''
  restoring=true
  manual.value=false
  try {
    manualText.value = choice.value ? readDraft(manualKey.value) ?? choice.value.original : ''
    input.value = choice.value ? readDraft(draftKey.value) || '' : ''
    const storage=localDrafts()
    if(choice.value && storage && !localOnly.has(previewKey.value)) proposed.value=draftOf(storage,previewKey.value,input.value)?.proposal || ''
  }
  finally {restoring=false}
}
async function readSelected(){
  const epoch=++documentEpoch,id=selected.value?.documentId
  documentError.value=''
  reading.value=false
  if(!id||!open.value||!active()||loadedDocument.value?.id===id)return
  reading.value=true
  try{
    const text=manuscriptText(await props.reader.document(id))
    if(epoch===documentEpoch && active() && open.value && selected.value?.documentId===id)loadedDocument.value={id,text}
  }catch(error){
    if(epoch!==documentEpoch||!active())return
    if(accessStatus(error)){denyAccess('当前账号已无原稿访问权限。');return}
    documentError.value=readerError(error)
  }finally{if(epoch===documentEpoch)reading.value=false}
}
watch([selected,open],()=>void readSelected())
watch(choice, restore, { immediate: true })
watch(input, text => {
  if (!choice.value || restoring) return
  rejectProposal()
  writeDraft(draftKey.value,text || null)
}, { flush: 'sync' })
function recheckAccess(inlineReview=false) {
  lookup?.abort()
  verifying.value=false
  available.value=false
  if ((!open.value && !inlineReview) || !active() || paused.value || outdated.value) return
  const current=lookup=new AbortController()
  verifying.value=true
  return checkEditAccess(appSDK,project.project_id,project.revision_id,current.signal).then(result=>{
    if (active() && !current.signal.aborted && result) {
      available.value=result.available
      return true
    }
  }).catch(error=>{
    if (!active() || current.signal.aborted)return
    if (error?.name==='ProjectAccessChanged')denyAccess(error.message)
    if (error?.name==='ProjectRevisionChanged'){
      outdated.value=true
      accessWarning.value=error.message
      canSave.value=false
      if(!pending.value)invalidate()
    }
  }).finally(()=>{
    if (lookup===current) verifying.value=false
  })
}
function toggle() {
  if (!active()) return
  open.value = !open.value
  if(open.value && statusRun.value && !paused.value)void checkRun()
  const check=recheckAccess()
  if (!open.value){videoId.value='';stopStatus();return}
  try {
    editor ??= createProjectEditor(appSDK, window.localStorage, project.project_id)
    canSave.value = !editor.pending()
    const saved = editor.pending()?.request.changes.set_drama_text
    if (saved) {
      const found = props.choices.findIndex(({target})=>matchesPendingEdit(saved,target))
      if (found >= 0) {
        index.value = found
        pending.value = true
        if(editor.pending()?.request.expected_revision_id!==project.revision_id){
          outdated.value=true
          accessWarning.value='正在核对旧稿保存结果。'
        }
      }
    }
    if (editor.pending() && !pending.value) message.value = '此项目还有一笔保存待确认，请先回到原对象核对。'
  } catch { canSave.value=false; message.value = '无法核对浏览器保存记录，可以在本页预览。' }
  return check
}
const dialog=ref<HTMLElement>()
function openDocument(id:string) {
  if (id) return openChoice(props.choices.findIndex(row=>row.documentId===id))
}
function openNewLook() {
  return openChoice(props.choices.findIndex(row=>row.target.kind==='new_look'), true)
}
async function openChoice(at:number, direct=false){
  if(!active()||at<0)return
  if(!open.value)toggle()
  if(!busy.value&&!pending.value)index.value=at
  else if(index.value!==at)message.value='请先核对当前未完成的操作。'
  await nextTick()
  if(direct && active() && !pending.value && index.value===at) setMode(true)
  dialog.value?.focus?.({preventScroll:true})
  dialog.value?.scrollIntoView?.({block:'nearest'})
}
watch([statusRun,()=>props.playingTake],()=>{
  stopStatus()
  if (open.value && statusRun.value) void checkRun()
})
const hasRangeReview=computed(()=>unavailableRanges.value.length>0 ||
  [...adopted.value,...reviews.value].some(item=>item.row.target_kind==='shot_range'))
const singleSelected=computed(()=>shot.value && {
  ...singleChoice(shot.value,adopted.value), unknown:failed.value || outdated.value || loading.value || unavailableRanges.value.length>0
})
function inPlayer(item:typeof reviews.value[number]) {
  if (props.playingRange) return !!props.reviewHost && item.row.target_kind==='shot_range' &&
    !item.row.timed_out && rangeKey(item.row)===props.playingRange && item.file.file_id===props.playingTake
  return !!props.reviewHost && item.kind==='video' && item.row.stage==='shooting' && item.row.target_kind==='shot' &&
    shot.value?.result_file_ids.includes(item.file.file_id)
}
const separateAdopted=computed(()=>adopted.value.filter(item=>props.playerOnly ? !!props.playingRange && inPlayer(item) : !inPlayer(item)))
const visibleReviews=computed(()=>reviews.value.map(item=>({...item,inline:inPlayer(item)}))
  .filter(item=>item.inline ? item.file.file_id===props.playingTake : !props.playerOnly))
const reviewableTakes=computed(()=>reviews.value.filter(inPlayer).map(item=>item.file.file_id))
defineExpose({openDocument,openNewLook,stale,hasRangeReview,singleSelected,reviewableTakes})
async function preview() {
  if(!active() || !choice.value || !(manual.value?manualText.value:input.value).trim() || busy.value || pending.value)return
  if(intent.value==='frame'){showFrame();return}
  if(intent.value==='firstFrame'){await requestFirstFrame();return}
  if(intent.value==='status'){await checkRun();return}
  if(intent.value==='produce'){retainWork();return}
  const before=choice.value, key=previewKey.value
  busy.value=true
  rewriting.value=true
  message.value=''
  proposed.value=''
  try {
    const next=manual.value?orderedDramaEdit({...before.target,text:manualText.value}).text:
      await previewChange(appSDK,localDrafts(),key,project.project_id,project.revision_id,before,input.value,rewriteAbort.signal,canRewrite.value)
    if (!active() || key!==previewKey.value)return
    if (next===before.original){rejectProposal();throw Error('修改前后内容相同。')}
    if (nameField.value) {
      const owner=props.reader.content?.ai_short_drama?.globals.find(g=>g.key===before.target.key)
      if (owner?.states.some(s=>s.name.trim().toLowerCase()===next.toLowerCase()))
        throw Error('该名称已存在，请换一个名称。')
    }
    proposed.value=next
  } catch (error) {
    if (alive) {
      if (error instanceof Error && error.name==='ProjectAccessChanged'){denyAccess(error.message);return}
      if (error instanceof Error && error.name==='RewriteUnavailable') available.value=false
      message.value=readerError(error)
    }
  }
  finally { if(alive){busy.value=false;rewriting.value=false} }
}
async function save(check: boolean) {
  if (!editor || !open.value || paused.value || verifying.value || busy.value || !choice.value || !active() || (outdated.value&&!check) || (!check && !canSave.value)) return
  busy.value = true
  message.value = ''
  dashboardHost.setDirty(true)
  try {
    if (!check) {
      if (editor.pending() || !proposed.value) throw new Error('请先核对未完成的保存。')
      await editor.begin(project.revision_id, { set_drama_text: { ...choice.value.target, text: proposed.value } })
      pending.value = true
    }
    const result = await (check && (outdated.value||!retryOriginal.value) ? editor.status(outdated.value) : editor.submit())
    retryOriginal.value = false
    if (!alive) return
    if (result.state !== 'committed' || !result.revision) {
      message.value = result.state === 'preparing' ? '正在保存，请稍后查看状态。' : '未能保存，请重新核对原稿。'
      return
    }
    const verify = new ProjectReader(project.project_id, result.revision)
    try {
      await verify.load()
      await verifyEditReadback(editor.pending()!.request, verify.project!, id => verify.document(id), choice.value.documentId)
    } finally { verify.dispose() }
    await editor.clearTerminal()
    if (alive) {
      writeDraft(manualKey.value,null);writeDraft(previewKey.value,null)
      input.value = ''; emit('saved')
    }
  } catch (error) {
    if (alive) {
      if(error instanceof Error && error.name==='ProjectAccessChanged'){
        denyAccess(error.message)
        return
      }
      if (accessStatus(error)) {
        denyAccess('无法继续核对保存结果，恢复访问后请查看原提交。')
        return
      }
      if (outdated.value && check && error instanceof Error && error.name==='EditNotReceived'){
        message.value='原提交未收到，旧稿不会重新发送。请在新稿上核对修改。'
      }else message.value = readerError(error)
      retryOriginal.value = !outdated.value && check && error instanceof Error && error.name === 'EditNotReceived'
    }
  } finally {
    if (alive) {
      terminal.value = ['conflict', 'failed'].includes(editor.state())
      busy.value = false
      dashboardHost.setDirty(false)
    }
  }
}
async function refresh() {
  if (!editor || !terminal.value || busy.value) return
  try { await editor.clearTerminal(); emit('saved') }
  catch (error) { message.value = readerError(error) }
}
onBeforeUnmount(() => {
  alive = false
  stopInputCheck()
  stopStatus()
  stopContext()
  stopLifecycle()
  lookup?.abort()
  rewriteAbort.abort()
  editor?.dispose()
  if (busy.value) dashboardHost.setDirty(false)
})
</script>

<template>
  <p v-if="playerOnly && !playingRange && !singleSelected?.unknown && !singleSelected?.combined && singleSelected?.file===playingTake && !reviewStatus">已选用</p>
  <p v-if="accessWarning" role="status">{{accessWarning}} <button v-if="outdated && !pending" class="btn" data-testid="refresh-project" @click="emit('saved')">读取最新项目</button></p>
  <section v-if="shot && frameVisible && !stale && frames.length" class="shot-review" aria-label="当前镜头作品">
    <header><h3>{{frame?.label||'选择镜头画面'}}</h3><button class="btn" aria-label="收起当前画面" @click="hideFrame">×</button></header>
    <div v-if="frames.length>1" class="frame-picks">
      <button v-for="(item,i) in frames" :key="item.file" :data-testid="'frame-'+i" class="btn" :aria-pressed="item.file===frame?.file" @click="chooseFrame(item.file)">
        <ProjectMedia @denied="mediaDenied" :reader="reader" :file-id="item.file" kind="image" :label="item.label" thumbnail contain/>
        {{item.label}}
      </button>
    </div>
    <ProjectMedia @denied="mediaDenied" v-if="frame" :key="frame.file" :reader="reader" :file-id="frame.file" kind="image" :label="frame.label" contain/>
  </section>
  <section v-for="row in unavailableRanges" :key="row.task_id" class="shot-review">
    <p>{{rangeLabel(row)}} 的镜序或视频版本已变化，暂不能用于新剪辑。</p>
    <button type="button" class="btn" data-testid="restore-shots" :disabled="reviewLocked || !!decision"
      @click="reviewAction(() => decide(row,'restore_shots'))">恢复分镜选用</button>
  </section>
  <section v-for="{row,file,kind} in separateAdopted" :key="row.selected_event_id" class="shot-review" :class="{'range-review':row.target_kind==='shot_range'}">
    <h3 v-if="!playerOnly">{{rangeLabel(row) || '已采用作品'}} · {{row.brief}}</h3>
    <ShotPlayback v-if="!playerOnly && row.target_kind==='shot_range'" :reader="reader" :shots="{current:{key:rangeLabel(row),file:undefined}}"
      :file="file.file_id" :originals="originalsFor(row)" label="已选用合拍版" @denied="mediaDenied"/>
    <div v-if="row.target_kind==='shot_range'" class="review-actions">
      <p>已选用整段，剪辑只放一次。{{row.inputs_changed?'分镜已修改，当前仍保留原合拍版。':''}}</p>
      <button type="button" class="btn" data-testid="restore-shots" :disabled="reviewLocked || !!decision"
        @click="reviewAction(() => decide(row,'restore_shots'))">恢复分镜选用</button>
    </div>
    <ProjectMedia v-else @denied="mediaDenied" :reader="reader" :file-id="file.file_id" :kind="kind" label="当前镜头已采用作品" contain/>
    <button v-if="kind==='image' && videoKey(row)" type="button" class="btn" data-testid="use-first-frame"
      :disabled="busy || loading || pending || failed || verifying || outdated" @click="useFirstFrame(row)">用作视频首帧</button>
  </section>
  <section v-if="key && !stale && (decision || reviewStatus || failed)" class="shot-review" aria-label="审核进度">
    <p v-if="reviewStatus" role="status">{{ reviewStatus }}</p>
    <button v-if="!paused && (failed||reviewStatus && !playerOnly)" class="btn" :disabled="busy || loading || verifying" data-testid="reload-reviews" @click="loadReviews()">重新读取制作任务</button>
    <div v-if="decision" class="review-actions">
      <strong>上次{{decision.action==='restore_shots'?'恢复分镜':decision.action==='select'?'采用':'返修'}}尚未确认</strong>
      <p v-if="decision.submission.note">{{decision.submission.note}}</p>
      <button class="btn" data-testid="retry-decision" :disabled="reviewLocked" @click="reviewAction(submitDecision)">重试原决定</button>
    </div>
  </section>
  <Teleport v-for="{row,file,kind,originals,inline} in visibleReviews" :key="candidateKey(row)" :to="reviewHost" :disabled="!inline">
  <section class="shot-review" :class="{'range-review':row.target_kind==='shot_range'}" :aria-label="'待审 · '+row.brief">
    <h3 v-if="!inline">待审作品 · {{rangeLabel(row) ? rangeLabel(row)+' · '+row.brief : row.brief}}</h3>
    <ShotPlayback v-if="!playerOnly && row.target_kind==='shot_range'" :reader="reader" :shots="{current:{key:rangeLabel(row),file:undefined}}"
      :file="file.file_id" :originals="originalsFor(row)" label="合拍版" @denied="mediaDenied"/>
    <ShotComparison v-else-if="originals.length" :reader="reader" :candidate="file.file_id" :originals="originals"
      @denied="mediaDenied"/>
    <ProjectMedia @denied="mediaDenied" v-else-if="!inline" :reader="reader" :file-id="file.file_id" :kind="kind" label="当前镜头待审作品" contain />
    <div class="review-actions">
      <p v-if="!playerOnly && row.last_revision_note">上次返修 · {{row.last_revision_note}}</p>
      <textarea v-if="!playerOnly" autocomplete="off" spellcheck="false" v-model="feedback[candidateKey(row)]" data-testid="review-note" rows="2" maxlength="3000" :aria-label="row.brief+' · 审核意见'" placeholder="退回时填写返修意见" :disabled="reviewLocked || !!decision" />
      <div class="work-actions">
        <button v-for="action in (playerOnly ? ['select'] as const : ['select','revise'] as const)" :key="action" type="button" :data-testid="'review-'+action" class="btn" :disabled="reviewLocked || !!decision" @click="reviewAction(() => decide(row,action))">{{ action==='select'?(row.target_kind==='shot_range'?'选用合拍版':inline?'选用这条':'采用'):'退回返修' }}</button>
      </div>
    </div>
  </section>
  </Teleport>
  <div v-if="!playerOnly && !stale" class="edit-trigger"><button class="btn" data-testid="toggle-text" :aria-expanded="open" @click="toggle">MCP 对话</button></div>
  <aside v-if="open" ref="dialog" tabindex="-1" aria-label="当前对象对话" class="drama-dialog">
    <header><strong>{{ project.manifest.name }}</strong><button class="btn" aria-label="关闭对话" @click="toggle">×</button></header>
    <section v-if="videoSource" class="shot-work" aria-label="视频首帧草稿">
      <strong>视频首帧 · {{videoSource.row.brief}}</strong>
      <small v-if="videoHint" role="status">{{videoHint}}</small>
      <label>画面要求
        <textarea autocomplete="off" spellcheck="false" class="video-request" data-testid="video-request" v-model="videoText" maxlength="3000" rows="3" placeholder="描述动作、运镜和节奏"/>
      </label>
      <label>期望时长（秒）
        <input type="text" data-testid="video-seconds" inputmode="decimal" v-model="seconds" maxlength="12" placeholder="选填">
      </label>
      <small v-if="seconds && (!/^\d+(\.\d+)?$/.test(seconds) || Number(seconds)<=0)" role="alert">请填写大于零的秒数。</small>
      <small role="status">网页视频制作尚未接入，无法报价。未提交，未扣费。</small>
      <small v-if="localVideo">仅本页保留，刷新后会丢失。</small>
      <small v-else-if="videoText || seconds">草稿已保留在当前标签页。</small>
      <div class="work-actions">
        <button class="btn" data-testid="collapse-video" @click="videoId=''">收起草稿</button>
        <button v-if="videoText || seconds" type="button" class="btn" data-testid="clear-video" @click="videoText='';seconds=''">清除草稿</button>
      </div>
    </section>
    <section v-else-if="shot" class="shot-work" aria-label="本镜头工作">
      <div class="work-actions">
        <button class="btn" data-testid="shot-frame" :disabled="queryPaused" @click="showFrame">查看当前画面</button>
        <button class="btn" data-testid="shot-status" :disabled="checking || queryPaused" @click="checkRun">{{progress?'刷新进度':'查看制作进度'}}</button>
      </div>
      <p v-if="progress" role="status">{{progress}}</p>
      <template v-if="workDraft">
        <strong>制作草稿 · 尚未提交</strong>
        <p>{{workDraft}}</p>
        <small v-if="workFrame">草稿画面 · {{workFrame.label}}</small>
        <small v-else role="status">{{work.source?'原画面已变化，请重新选择。':'草稿暂未指定画面。'}}</small>
        <button v-if="currentSource && currentSource!==work.source" class="btn" data-testid="bind-work" :disabled="busy" @click="bindWork">使用当前画面 · {{frame?.label}}</button>
        <small v-if="inputStatus" role="status">{{inputStatus}}</small>
        <small>网页制作尚未接入。请工作区管理员配置图像和视频服务。草稿不会自动发送。</small>
        <div class="work-actions">
          <button class="btn" :disabled="busy||pending||!!input" data-testid="restore-work" @click="resumeWork">继续修改</button>
          <button class="btn" :disabled="busy" @click="clearWork">清除草稿</button>
        </div>
      </template>
    </section>
    <template v-if="!videoSource">
    <select v-if="choices.length > 1" data-testid="edit-object" v-model="index" aria-label="编辑对象" :disabled="busy || pending">
      <option :value="-1" disabled>选择要修改的内容</option>
      <option v-for="(item, i) in choices" :key="i" :value="i">{{ item.label }}</option>
    </select>
    <strong v-else>{{ selected?.label }}</strong>
    <p v-if="reading" role="status">正在读取所选原稿…</p>
    <p v-if="documentError" role="status">{{documentError}} <button class="btn" @click="readSelected">重新读取</button></p>
    <template v-if="choice">
      <template v-if="!pending">
        <nav class="write-modes" aria-label="改稿方式">
          <button :disabled="busy" :aria-pressed="!manual" data-testid="request-text" @click="setMode(false)">修改要求</button>
          <button :disabled="busy" :aria-pressed="manual" data-testid="direct-text" @click="setMode(true)">直接编辑</button>
        </nav>
        <p v-if="choice.documentId" class="availability">只编辑所选原文。可直接编辑或指定替换，采用后才保存。不会同步改写镜头说明或摘要。</p>
        <p v-else-if="addingLook" class="availability">请输入形象名称，例如「11 岁 · 冬装」。采用后在本人物下新增形象，原有图片和小传保持不变。</p>
        <p v-else-if="!allowsRewrite(choice)" class="availability">只修改当前状态。可直接编辑，或输入「改为：新内容」。</p>
        <p v-else-if="!available"  class="availability" role="status">智能改稿未接入。文字仅在本页处理，采用后才保存到项目。</p>
        <p v-else-if="!manual" class="availability">自由改稿会将所选文字和要求发送至已配置的文本服务。直接编辑和指定替换在本页完成。</p>
        <label v-if="manual">{{nameField?'名称':'正文'}}<textarea autocomplete="off" spellcheck="false" data-testid="manual-draft" v-model="manualText" :rows="nameField?2:choice.documentId?14:8" :disabled="busy" /></label>
        <label v-else>{{shot?'本镜头要求':'修改要求'}}<textarea autocomplete="off" spellcheck="false" data-testid="request-draft" v-model="input" rows="4" :disabled="busy" maxlength="4000" :placeholder="addingLook?'11 岁 · 冬装':nameField?'改为：新名称':canRewrite?'让这段对白更克制，保留最后一句。':'把「原话」改为「新台词」，或输入“追加：新台词”'" /></label>
        <button v-if="!proposed" class="btn" :disabled="busy || !!decision || queryDisabled || !(manual?manualText:input).trim()" data-testid="preview-text" @click="preview">{{rewriting?'正在核对…':submitLabel}}</button>
        <section v-if="proposed">
          <p v-if="paused" role="status">连接已暂停，恢复后可继续保存。</p>
          <p v-else-if="verifying" role="status">正在核对编辑权限…</p>
          <p v-else-if="!canSave" role="status">无法确认上次保存，请核对原保存记录后再采用。</p>
          <small v-if="comparison.shortened">首处修改附近 · 采用会保存整篇修改</small>
          <div class="text-diff">
            <small>原文</small><p>{{ comparison.before || '尚未填写' }}</p>
            <small>改后</small><p>{{ comparison.after }}</p>
          </div>
          <details v-if="comparison.shortened" class="complete-text">
            <summary>核对完整原文和改稿</summary>
            <small>原文</small><p>{{ choice.original || '尚未填写' }}</p>
            <small>改后</small><p>{{ proposed }}</p>
          </details>
          <button class="btn primary" :disabled="busy || paused || verifying || !!decision || !canSave" data-testid="adopt-text" @click="save(false)">采用到当前对象</button>
          <button class="btn" :disabled="busy" data-testid="reject-text" @click="rejectProposal">退回修改</button>
        </section>
      </template>
      <button v-else-if="terminal" class="btn" @click="refresh">重新读取当前稿</button>
      <button v-else class="btn" :disabled="busy || paused || verifying" @click="save(true)">{{ busy ? '正在核对…' : retryOriginal ? '重试原保存' : '查看保存状态' }}</button>
    </template>
    <p v-if="message" role="status">{{ message }}</p>
    </template>
  </aside>
</template>

<style scoped>
.shot-work {border-bottom:1px solid var(--line);padding-bottom:12px;display:grid;gap:9px;min-width:0}
.shot-work p {font-size:13px;margin:0;line-height:1.65}
.work-actions,.frame-picks {display:flex;gap:8px;flex-wrap:wrap}
.work-actions .btn {font-size:13px;min-height:34px}
.frame-picks {margin-block:10px}
.frame-picks .btn {width:140px;display:grid;gap:6px;white-space:normal;overflow-wrap:anywhere}
.frame-picks .btn[aria-pressed=true] {border-color:var(--accent)}

.text-diff,.complete-text {font-size:14px;margin-block:10px 14px}
.text-diff p {padding:8px 12px;background:var(--subtle);border-radius:8px}
.text-diff p:last-child {border-inline-start:3px solid var(--accent)}
.complete-text summary {cursor:pointer;color:var(--accent);padding-block:6px}
.complete-text p {max-height:32vh;overflow:auto}
.drama-dialog > * {min-width:0}
.write-modes {display:flex;gap:4px;background:var(--panel);padding:4px;border-radius:10px}
.write-modes button {flex:1;cursor:pointer;border:0;color:var(--muted);background:none;padding:8px 10px;border-radius:7px}
.write-modes button[aria-pressed=true] {color:var(--ink);background:var(--shell-panel);box-shadow:0 1px 3px #0001}
.availability {font-size:13px;line-height:1.6;color:var(--muted)}
.shot-review { max-width:660px; margin:0 auto 18px }
.shot-review.range-review { max-width:none; display:grid; grid-template-columns:minmax(0,1fr) minmax(280px,25%); gap:14px 22px; align-items:start }
.range-review h3 { grid-column:1/-1; margin:0; overflow-wrap:anywhere }
.range-review .review-actions { margin:0; padding:16px; background:var(--panel); border:1px solid var(--line); border-radius:12px }
@media(max-width:850px){.shot-review.range-review{grid-template-columns:minmax(0,1fr)}}
.review-actions { display:grid; gap:10px; margin-top:12px; border-bottom:1px solid var(--line); padding-bottom:12px; overflow-wrap:anywhere }
.edit-trigger { display:flex; justify-content:flex-end; margin-bottom:10px }
.drama-dialog { position:sticky; top:12px; float:right; width:min(350px,34%); margin:0 0 18px 22px; padding:18px; background:var(--panel); color:var(--ink); border:1px solid var(--line); border-radius:14px; display:grid; gap:16px; max-height:calc(100vh - 80px); overflow:auto; overflow-wrap:anywhere }
header { display:flex; align-items:center; justify-content:space-between; gap:12px }
label { display:grid; gap:8px }
textarea,select,.shot-work input { color:inherit; background:var(--bg); font:inherit; line-height:1.65; padding:10px; border:1px solid var(--line); border-radius:8px; width:100%; min-width:0 }
p { white-space:pre-wrap; line-height:1.8; margin:6px 0 14px }
small { color:var(--muted) }
</style>
