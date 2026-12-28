import type { DramaEpisode,DramaDeliverable,ProjectFile,RunRef } from './project-content.ts'

import { savedCut, type SavedCut } from './drama-cut-review.ts'
import { stagePreview } from './drama-presentation.ts'

export interface WorkItem {
  production_revision_id?:string
  last_revision_note?:string
  last_revision_at?:string
  stage?:string
  specialists?:string[]
  updated_at?:string
  progress?:string
  episode_key?:string
  scene_key?:string
  task_id: string
  generation: string
  shot_keys?:string[]
  selection_event_id?:string
  inputs_changed?:boolean
  selected_event_id?:string
  selected_file?:{file_id:string;version_id:string}
  candidate_event_id?: string
  candidate_file?: {file_id:string;version_id:string}
  input_revision_id: string
  phase: string
  kind: string
  brief: string
  input_count: number
  input_files?: {file_id:string;version_id:string}[]
  timed_out?: boolean
  wait_overdue?: boolean
  waiting_run?: RunRef
  target_kind?: string
  target_key?: string
  opinion?: { note: string; generation?: string }
}
export type WorkPage = { project_id?:string;head_revision_id?:string; items: WorkItem[]; next_cursor?: string }
export async function readProduction(fetch: (cursor: string) => Promise<WorkPage>, expected?: {project:string;revision:string}) {
  let scoped:boolean|undefined
  let cursor = ''
  const seen = new Set<string>(), tasks = new Map<string,WorkItem>()
  do {
    const page = await fetch(cursor)
    const bound=page.project_id!==undefined || page.head_revision_id!==undefined
    if (expected && (scoped!==undefined && bound!==scoped || bound && (page.project_id!==expected.project || page.head_revision_id!==expected.revision))) {
      throw Object.assign(Error('项目已更新，请重新打开最新项目。'),{name:'ProjectRevisionChanged'})
    }
    scoped=bound
    if (!Array.isArray(page.items) || page.items.length > 100) throw Error('任务列表格式不正确。')
    for (const item of page.items) {
      if (!item.task_id || tasks.has(item.task_id) || !['crew','craft'].includes(item.kind) || !Number.isInteger(item.input_count)||item.input_count<0||item.input_count>128||(!bound && item.input_files!==undefined)) throw Error('任务列表有重复或缺少制作信息。')
      // Old count-only responses do not identify the project or revision.
      // They cannot authorize an asset preview or an actionable decision.
      if (expected && !bound && (item.production_revision_id || item.candidate_event_id ||
          item.candidate_file || item.selected_event_id || item.selected_file))
        throw Error('缺少制作任务所属项目或修订。')
      if (item.waiting_run && (!bound || item.phase!=='waiting_external' || !item.generation ||
          !['video','image','speech','music'].includes(item.waiting_run.service_id) ||
          typeof item.waiting_run.run_id!=='string' || !item.waiting_run.run_id.trim())) {
        throw Error('等待任务缺少对应项目、修订或服务。')
      }
      tasks.set(item.task_id,item)
    }
    cursor = page.next_cursor ?? ''
    if (typeof cursor !== 'string' || cursor && (seen.has(cursor) || !page.items.length)) throw Error('任务分页未继续。')
    seen.add(cursor)
  } while (cursor)
  // Concurrent decisions can straddle pagination without a manifest change.
  const covered=new Set<string>()
  for (const row of tasks.values()) {
    if (row.target_kind!=='shot_range' || row.phase!=='selected') continue
    if (!Array.isArray(row.shot_keys)) throw Error('请重新读取合拍范围。')
    for (const shot of row.shot_keys) {
      const key=JSON.stringify([row.episode_key,row.scene_key,shot])
      if (covered.has(key)) throw Error('合拍选用已变化，请重新核对。')
      covered.add(key)
    }
  }
  return Array.from(tasks.values())
}
export function rangeLabel(row:WorkItem) {
  const keys=row.shot_keys
  return row.target_kind==='shot_range' && keys?.length ? keys[0]+'–'+keys.at(-1)+' 合拍' : ''
}
export function workTarget(episodes: DramaEpisode[], task: WorkItem) {
  const found = []
  for (const ep of episodes) for (const scene of ep.scenes) {
    if (task.episode_key && task.episode_key!==ep.key || task.scene_key && task.scene_key!==scene.key)continue
    const view=task.stage==='storyboard'?'boards':task.stage==='quality'?'quality':undefined
    const base = {episode:ep.key, scene:scene.key, tab:'production',view}
    if (task.target_kind === 'scene' && task.target_key === scene.key) found.push({...base, label:ep.title+' · '+scene.title})
    if (task.target_kind==='shot_range') {
      const keys=task.shot_keys
      if (task.kind!=='crew' || task.stage!=='shooting' || !task.episode_key || !task.scene_key ||
          !Array.isArray(keys) || keys.length<2 || keys[0]!==task.target_key || new Set(keys).size!==keys.length) continue
      const start=scene.shots.findIndex(s=>s.key===keys[0])
      const members=new Set(keys)
      if (start<0 || !keys.every((key,i)=>key && scene.shots[start+i]?.key===key) ||
          scene.shots.filter(s=>members.has(s.key)).length!==keys.length) continue
      found.push({...base, shot:keys[0], label:ep.title+' · '+scene.title+' · '+rangeLabel(task)})
    }
    if (task.target_kind === 'shot') for (const shot of scene.shots) {
      if (shot.key === task.target_key) found.push({...base, shot:shot.key, label:ep.title+' · '+scene.title+' · '+shot.title})
    }
  }
  return found.length === 1 ? found[0] : undefined
}
export function importedOutputs(deliveries:DramaDeliverable[],files:ProjectFile[]){
  const byId=new Map(files.map(file=>[file.file_id,file]))
  const kinds=new Map<string,string>(),films=new Set<string>(),edits=new Set<string>()
  const cuts:SavedCut[]=[]
  for(const d of deliveries){
    const cut=savedCut(d,byId)
    if(cut){
      cuts.push(cut)
      if(cut.episode)edits.add(cut.episode)
      continue
    }
    if(!d.key.startsWith('upload_')||d.file_ids.length!==1)continue
    const file=byId.get(d.file_ids[0])
    if(file?.role!=='deliverable')continue
    const [folder,kind,commit,filename,...rest]=file.path.split('/')
    if(folder!=='deliverables'||!['master','edit','project','other'].includes(kind)||!commit||
      d.key!=='upload_'+commit.replaceAll('-','')||!filename||rest.length)continue
    kinds.set(d.key,kind)
    if(!d.episode_key)continue
    if(kind==='master')films.add(d.episode_key)
    if(kind==='edit'||kind==='project')edits.add(d.episode_key)
  }
  return {kinds,films,edits,cuts,path:(id:string)=>byId.get(id)?.path}
}
export function episodeProgress(ep: DramaEpisode,imports?:ReturnType<typeof importedOutputs>,work?:ReturnType<typeof currentWork>) {
  const used=new Set<string>()
  for (const {row,file,target} of work??[]) {
    if (!file || !row.selected_event_id || !target || target.episode!==ep.key || !('shot' in target) || workMedia(file.path)!=='video') continue
    for (const key of row.target_kind==='shot_range'?row.shot_keys??[]:[target.shot]) used.add(target.scene+'/'+key)
  }
  const selected=ep.scenes.reduce((count,s)=>count+s.shots.filter(sh=>sh.selected_result_file_id || used.has(s.key+'/'+sh.key)).length,0)
  const shots = ep.scenes.flatMap(s=>s.shots)
  return { scenes:ep.scenes.length, total:shots.length, selected,
    frames:shots.filter(sh=>!!sh.image_file_id || !!imports && stagePreview(sh,'boards',imports.path).tier==='ready').length, edit:!!ep.edit_file_id||!!imports?.edits.has(ep.key), film:!!ep.output_file_id||!!imports?.films.has(ep.key) }
}

type ReviewFile = Pick<ProjectFile, 'file_id'|'path'> & {content_ref:{version_id:string}}

export function currentWork(episodes: DramaEpisode[], rows:WorkItem[], files:ReviewFile[], revision:string) {
  const byID = new Map(files.map(file=>[file.file_id,file]))
  return rows.flatMap(row=>{
    const range = row.target_kind==='shot_range'
    const shotJob = row.kind==='crew' && (row.target_kind==='shot' || range)
    const bound = shotJob ? row.production_revision_id : row.input_revision_id
    if (!revision || bound!==revision) return []
    const target=workTarget(episodes,row)
    if (row.input_revision_id!==revision && (!row.episode_key || !row.scene_key || !row.input_count || !target)) return []
    const selection=shotJob && row.phase==='selected'
    const binding=selection?row.selected_file:row.candidate_file
    const file=(selection||row.candidate_event_id) && binding ? byID.get(binding.file_id) : undefined
    if(range && (!target || !row.input_count || (file && workMedia(file.path)!=='video') ||
        (selection && !row.selection_event_id) || (!selection && row.inputs_changed)))return []
    if(selection && (!target || !row.selected_event_id || row.candidate_event_id || !row.generation || !file ||
      file.content_ref.version_id!==row.selected_file?.version_id))return []
    if(!selection&&(row.selected_event_id||row.selected_file))return []
    if (row.candidate_event_id && (!shotJob || !target || !file || !row.generation || row.timed_out ||
      !['working','waiting_human'].includes(row.phase) || file.content_ref.version_id!==row.candidate_file?.version_id)) return []
    const refs=row.input_files
    const inputs=Array.isArray(refs) && refs.length===row.input_count ? refs.flatMap(ref=>{
      const input=byID.get(ref?.file_id)
      return input && ref.version_id && input.content_ref.version_id===ref.version_id ? [input] : []
    }) : []
    if ((range || row.input_revision_id!==revision) && inputs.length!==row.input_count && !(range && selection && row.inputs_changed)) return []
    return [{row,target,file,inputs:inputs.length===row.input_count ? inputs : []}]
  })
}

export function reviewForShot(episodes:DramaEpisode[], rows:WorkItem[], current:{episode:string;scene:string;key:string}, files:ReviewFile[], revision:string, adopted=false) {
  return currentWork(episodes,rows,files,revision).flatMap(({row,target,file,inputs})=>{
    if (!(adopted?row.selected_event_id:row.candidate_event_id) || !file ||
        (row.target_kind==='shot_range' ? !row.shot_keys?.includes(current.key) : row.target_key!==current.key) || target?.episode!==current.episode || target.scene!==current.scene) return []
    const kind=workMedia(file.path)
    const originals = kind === 'image'
      ? [...new Set(inputs.filter(input => input.file_id !== file.file_id && workMedia(input.path) === 'image').map(input => input.file_id))]
      : []
    return [{row,file,originals,kind:kind as 'video'|'image'|'audio'|'file'}]
  })
}

export const stageNames: Record<string,string> = {
  script:'剧本开发', preparation:'拍摄备料', storyboard:'分镜设计', shooting:'拍摄',
  quality:'质检与选用', editing:'剪辑', delivery:'成片交付'
}
const specialistNames: Record<string,string> = {
  story:'剧本',character:'人物',costume:'造型',props:'道具',set:'场景',lighting:'灯光',
  camera:'摄影',acting:'表演',movement:'动作',dialogue:'对白',continuity:'场记',
  storyboard:'分镜',shot:'拍摄',sound:'声音',editing:'剪辑',style:'美术',review:'审片',
  director:'总导演',music:'配乐'
}
export function productionMatrix(items: WorkItem[]) {
  const roles = new Set<string>()
  const cells = new Map<string, WorkItem[]>()
  const counts = new Map<string,number>()
  const seen=new Set<string>()
  for (const item of items) {
    if (seen.has(item.task_id) || !item.stage || !Object.hasOwn(stageNames,item.stage)) continue
    seen.add(item.task_id)
    counts.set(item.stage,(counts.get(item.stage)||0)+1)
    const titles=new Set((item.specialists||[]).filter(k=>Object.hasOwn(specialistNames,k)).map(k=>specialistNames[k]))
    if (!titles.size) titles.add('待分工')
    for (const role of titles) {
      roles.add(role)
      const key=item.stage+'/'+role
      if(!cells.has(key))cells.set(key,[])
      cells.get(key)!.push(item)
    }
  }
  return {roles:[...roles],count:seen.size,counts,cells}
}

export function workMedia(path:string) {
  if (/\.(mp4|mov|webm)$/i.test(path)) return 'video'
  if (/\.(png|jpe?g|webp)$/i.test(path)) return 'image'
  if (/\.(mp3|wav|m4a)$/i.test(path)) return 'audio'
  return 'file'
}
export function workLabel(item: WorkItem){
  const roles = new Set((item.specialists??[]).filter(k=>Object.hasOwn(specialistNames,k)).map(k=>specialistNames[k]))
  const stage = item.stage && Object.hasOwn(stageNames,item.stage) ? stageNames[item.stage] : ''
  roles.delete(stage)
  return [stage,...roles].filter(Boolean).join(' · ') || (item.kind==='craft'?'工艺咨询':'制作任务')
}
