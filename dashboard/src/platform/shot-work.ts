import type {DramaShot,ProjectFile,ProjectOpen,RunRef} from './project-content.ts'
import {isLiteralEdit, type DramaBody, type DramaTarget} from './drama-edit.ts'
import type {AppSDK} from './types.ts'
import {accessStatus} from './client.ts'
import { mediaKind, type WorkField } from './workbench.ts'
import {runStates,serviceLabel} from './production-runs.ts'

export function shotAt(body:DramaBody|undefined,target:DramaTarget|undefined){
  if(!body||target?.kind!=='shot')return
  const episodes=body.episodes.filter(e=>e.key===target.episode)
  const scenes=episodes.length===1?episodes[0].scenes.filter(s=>s.key===target.scene):[]
  const shots=scenes.length===1?scenes[0].shots.filter(s=>s.key===target.key):[]
  if(shots.length===1)return shots[0]
}

export type ShotFrame={file:string;label:string}
// An explicit per-shot choice survives the arrival of other versions. A
// broken pin must not quietly fall back to an unselected file.
export function framePin(shot:DramaShot, field:WorkField|undefined, files:Map<string,ProjectFile>) {
  if (!field?.human) return
  const file=files.get(field.value)
  if (!file || !field.file_version || field.value!==shot.image_file_id ||
      field.file_version!==file.content_ref.version_id || mediaKind(file.path)!=='image' ||
      shot.selected_versions?.some(s=>s.purpose==='storyboard'||s.purpose==='keyframe')) return null
  return file.file_id
}

export function shotFrames(shot:DramaShot,files:ProjectFile[]|Map<string,ProjectFile>,adopted?:WorkField):ShotFrame[]{
  const byID=Array.isArray(files)?new Map(files.map(f=>[f.file_id,f])):files
  const pin=framePin(shot,adopted,byID)
  if (pin!==undefined) return pin ? [{file:pin,label:'本镜选用'}] : []
  const valid=(f?:ProjectFile)=>f&&mediaKind(f.path)==='image'
  for(const purpose of ['keyframe','image','storyboard']){
    if(purpose==='image'){
      if(shot.image_file_id)return valid(byID.get(shot.image_file_id))?[{file:shot.image_file_id,label:'镜头原图'}]:[]
      continue
    }
    const selected=shot.selected_versions?.filter(s=>s.purpose===purpose)
    if(!selected?.length)continue
    const found=new Map<string,ShotFrame>()
    for(const selection of selected){
      const versions=shot.versions.filter(v=>v.key===selection.version_key&&v.purpose===purpose&&
        (v.segment_key??null)===(selection.segment_key??null))
      if(versions.length!==1)return []
      const v=versions[0]
      const refs=v.file_refs.filter(r=>r.purpose==='image'||r.purpose===purpose)
      const images=refs.length?refs:v.file_refs.filter(r=>r.purpose==='preview')
      if(!images.length)return []
      for(const [index,r] of images.entries()){
        const f=byID.get(r.file_id)
        if(!f||!valid(f)||!r.content_ref.version_id||f.content_ref.version_id!==r.content_ref.version_id||
          f.content_ref.store_id!==r.content_ref.store_id||f.content_ref.artifact_id!==r.content_ref.artifact_id)return []
        const part=v.segment_key?shot.segments.find(s=>s.key===v.segment_key):undefined
        const label=[part?.label||'',purpose==='keyframe'?'关键帧':'分镜',v.label,
          images.length>1?'画面 '+(index+1):''].filter(Boolean).join(' · ')
        found.set(r.file_id,{file:r.file_id,label})
      }
    }
    return [...found.values()]
  }
  return []
}

function requestText(text:string) {
  return text.trim().replace(/^(?:请|麻烦)?\s*(?:帮我|给我)?\s*/,'').replace(/[。？?！!]+$/,'')
}

// Only an explicit total duration belongs in the seconds field. Timing
// inside a direction ("停留 2 秒再推近") stays part of the direction.
export function firstFrameRequest(text:string) {
  const match=requestText(text).match(/^(?:用|使用|把|将)?\s*(.{0,128}?)\s*(?:用作|作为|当作|设为|作|做)(?:视频的?)?首帧(?:\s*[,，。；;：:\s]\s*([\s\S]*))?$/u)
  if(!match)return
  const raw=match[1].trim()
  const title=/^(?:这张|当前|已采用的?|这张已采用的?)(?:图|图片|画面)?$/.test(raw)?'':raw.replace(/^(?:「(.+)」|“(.+)”|"(.+)")$/u,'$1$2$3')
  let direction=(match[2]??'').trim()
  const duration=direction.match(/(?:^|[,，。；;]\s*)(?:总时长|时长)\s*(?:为|[:：])?\s*(\d+(?:\.\d+)?)\s*秒$/)
  const seconds=duration && duration[1].length<=12 && Number(duration[1])>0?duration[1]:''
  if(seconds)direction=direction.slice(0,duration!.index).trim()
  return {title,text:direction,seconds}
}

export function shotIntent(text:string){
  const query=requestText(text)
  if(isLiteralEdit(query) && !/^(?:把|将)\s*[「“"][^」”"\n]+[」”"]\s*(?:用作|作为|当作|设为|作|做)(?:视频的?)?首帧/u.test(query))return 'edit'
  if(firstFrameRequest(text))return 'firstFrame'
  if(/^(?:查看|看看|看一下|看|显示|打开)(?:一下)?(?:本镜头?|当前镜头|这个镜头|这镜头?)?的?(?:目前|现在|当前)?(?:已?采用|选用|选中)?的?(?:这张)?(?:图|图像|画面|图片|原图|关键帧|分镜图)$/.test(query))return 'frame'
  if(/^(?:(?:本镜头|这个镜头|当前镜头))?(?:现在|目前)?(?:做|进行|制作)?到哪(?:一)?步了?$/.test(query))return 'status'
  if(/^(查看|看看|看一下|查询|刷新|显示)(一下)?(当前|本镜头的?|这个镜头的?)?(任务|制作|生成|工作)?(进度|状态)$/.test(query))return 'status'
  if(/调亮|压暗|提亮|出图|出一张|做视频|生成.{0,8}(画面|图片|图像|视频|关键帧)|重拍|重新渲染|改图|修图|重画选区|首帧|图生视频/.test(query))return 'produce'
  return 'edit'
}

async function inspectProject(request:ReturnType<AppSDK['app']['request']>){
  const denied=()=>Object.assign(Error('项目权限已变化，请重新打开。'),{name:'ProjectAccessChanged'})
  const response=await request.catch(error=>{
    if(accessStatus(error))throw denied()
    throw error
  })
  if(accessStatus(response)||accessStatus(response.data))throw denied()
  return response
}

export async function readShotRun(sdk:AppSDK,project:ProjectOpen,run:RunRef,signal:AbortSignal){
  const refs=project.manifest.run_refs??[]
  const indexes=refs.flatMap((r,i)=>r.run_id===run.run_id&&r.service_id===run.service_id?[i]:[])
  if(indexes.length!==1||!run.run_id||!run.service_id)throw Error('无法唯一核对本镜头的任务。')
  const index=indexes[0],offset=Math.floor(index/6)*6
  const {project_id,revision_id}=project
  const response=await inspectProject(sdk.app.request({method:'POST',path:'/api/v1/project/run_status',body:{project_id,revision_id,offset}},{signal}))
  if(signal.aborted)throw Error()
  if(response.status!==200)throw Error()
  const status=runStates(response.data,project_id,revision_id,offset,refs)[index-offset]
  return {service:serviceLabel(run.service_id),status}
}

// Store a single local draft and its fixed input together. Browsing a
// different segment must never substitute that frame for an existing draft.
export function frameIdentity(file:ProjectFile|undefined){
  const ref=file?.content_ref
  if(!file || !ref?.store_id || !ref.artifact_id || !ref.version_id)return ''
  return JSON.stringify([file.file_id,ref.store_id,ref.artifact_id,ref.version_id])
}
export function savedShotWork(raw:string|null|undefined){
  if(raw){
    try {
      const value=JSON.parse(raw)
      if(value?.format==='shot-work-v1' && typeof value.text==='string' && typeof value.source==='string')
        return {text:value.text,source:value.source}
    } catch { /* Older text-only drafts remain editable. */ }
  }
  return {text:raw??'',source:''}
}

const importMessages={
  single:'画面格式和大小符合导入条件。',
  chunked:'画面较大，导入时需要分段。',
  unsupported:'当前服务不支持这张画面的格式。',
  too_large:'画面超过当前服务的大小上限。',
  unknown:'暂时无法核对画面导入条件。'
}
export async function inspectFrame(sdk:AppSDK,project:ProjectOpen,target:DramaTarget,file:ProjectFile,signal:AbortSignal){
  if(target.kind!=='shot'||!frameIdentity(file)||signal.aborted)return importMessages.unknown
  const body={project_id:project.project_id,revision_id:project.revision_id,episode:target.episode,scene:target.scene,shot:target.key,file_id:file.file_id,version_id:file.content_ref.version_id}
  const response=await inspectProject(sdk.app.request({method:'POST',path:'/api/v1/project/shot_input',body},{signal}))
  if(signal.aborted)return importMessages.unknown
  if(response.status===409)throw Object.assign(Error('项目已更新，请重新打开。'),{name:'ProjectRevisionChanged'})
  const data=response.data as {target?:Record<string,unknown>,input_state?:string}
  if(response.status!==200||!data?.target||Object.entries(body).some(([key,value])=>data.target?.[key]!==value))return importMessages.unknown
  const state=data.input_state
  return typeof state==='string'&&Object.hasOwn(importMessages,state)?importMessages[state as keyof typeof importMessages]:importMessages.unknown
}
