import { editingSources } from './drama-editing.ts'
import { workbench, type ReviewShots } from './workbench.ts'
import type { DramaShot, DramaEpisode, ProjectOpen } from './project-content.ts'
import type { ProjectReader } from './project-reader.ts'
import { rangeLabel, type WorkItem, currentWork, readProduction, workMedia, type reviewForShot, type WorkPage } from './production-board.ts'
import { callTool } from './mcp.ts'

export function singleChoice(shot: DramaShot, adopted: ReturnType<typeof reviewForShot>) {
  const files=adopted.filter(({row,kind}) => isSingle(row,kind)).map(({file}) => file.file_id)
  return {...resolveChoice(shot,files),combined:adopted.some(({row})=>row.target_kind==='shot_range')}
}

function isSingle(row:WorkPage['items'][number],kind:string) {
  return row.target_kind==='shot' && row.stage==='shooting' && kind==='video' && !row.timed_out
}

function resolveChoice(shot:DramaShot,files:string[]) {
  const ids = new Set(files)
  if (shot.selected_result_file_id) ids.add(shot.selected_result_file_id)
  const file = ids.size === 1 ? [...ids][0] : undefined
  const version = file && shot.versions?.find(v => v.purpose === 'shot_video' &&
    v.file_refs.some(f => f.purpose === 'video' && f.file_id === file))
  return {file, key:version ? version.key : undefined, conflict:ids.size > 1, unknown:false}
}

// Range previews belong to every member, but never become single-shot choices.
type RangePreview = {file:string; selected:boolean; changed?:boolean} | 'unverified'
const positionKey=(episode:string,scene:string,shot:string)=>JSON.stringify([episode,scene,shot])

export async function readShotTasks(reader:ProjectReader,signal:AbortSignal) {
  const project=reader.project, drama=reader.content?.ai_short_drama
  if (!project?.can_write || project.head_revision_id!==project.revision_id || !drama) return
  const {project_id,revision_id}=project
  const rows=await readProduction(cursor=>{
    signal.throwIfAborted()
    return callTool<WorkPage>('project.crew_task_list',{project_id,include_production:true,limit:100,...(cursor?{cursor}:{})},project_id)
  },{project:project_id,revision:revision_id})
  signal.throwIfAborted()
  return rows
}

// Selection changes the decision event, never the identity of the underlying take.
export function rangeKey(row:WorkItem) {
  const file=row.selected_file ?? row.candidate_file
  return 'range:'+JSON.stringify([row.episode_key,row.scene_key,row.shot_keys,row.task_id,row.generation,
    row.selected_event_id ?? row.candidate_event_id,file?.file_id,file?.version_id])
}

export type RangeTake={key:string; row:WorkItem; file:string; selected:boolean; label:string}
export function rangeVideos(episodes:DramaEpisode[],project:ProjectOpen,rows:WorkItem[]) {
  const byShot=new Map<string,RangeTake[]>()
  const ranges=rows.filter(row=>row.target_kind==='shot_range' && !row.timed_out)
  for(const {row,file,target} of currentWork(episodes,ranges,project.manifest.files,project.revision_id)){
    if(!target || !file?.content_ref.version_id)continue
    const selected=!!row.selected_event_id
    const take={key:rangeKey(row),row,file:file.file_id,selected,label:rangeLabel(row)}
    for(const shot of row.shot_keys??[]){
      const key=['shot',target.episode,target.scene,shot].join('/')
      const group=byShot.get(key) ?? []
      if(selected) group.unshift(take)
      else group.push(take)
      byShot.set(key,group)
    }
  }
  return byShot
}

export function originalShots(episodes:DramaEpisode[],project:ProjectOpen,rows:WorkItem[],episode:string,scene:string) {
  const originals=new Map<string,ReviewShots['current']>()
  const group=editingSources(episodes.filter(e=>e.key===episode),project.manifest.files,
    rows.filter(r=>r.target_kind==='shot'),project.revision_id)[0]
  const board=workbench(project)
  for (const clip of group?.scenes.find(s=>s.scene.key===scene)?.shots??[]) {
    const key=clip.shot.key, manual=board['shot/'+clip.key]?.selected
    const file=manual ? project.manifest.files.find(f=>manual.human && f.file_id===manual.value &&
      f.content_ref.version_id===manual.file_version && workMedia(f.path)==='video') : clip.file
    originals.set(key,{key,file})
  }
  return originals
}

export async function readShotChoices(reader:ProjectReader,signal:AbortSignal) {
  const project=reader.project, drama=reader.content?.ai_short_drama
  if (!project || !drama) return
  const {revision_id}=project
  const rows=await readShotTasks(reader,signal)
  if(!rows)return
  const groups=new Map<string,string[]>()
  const selected=new Map<string,RangePreview>()
  const candidates=new Map<string,RangePreview|null>()
  // A broken binding must not silently reveal a previous single-shot decision.
  for(const row of rows) {
    if(row.target_kind!=='shot_range' || row.phase!=='selected' || row.production_revision_id!==revision_id || !row.episode_key || !row.scene_key) continue
    for(const shot of row.shot_keys??[]) selected.set(positionKey(row.episode_key,row.scene_key,shot),'unverified')
  }
  for(const {row,target,file} of currentWork(drama.episodes,rows,project.manifest.files,revision_id)){
    if (!target || !('shot' in target) || !file || row.timed_out) continue
    if (row.target_kind==='shot_range') {
      for (const shot of row.shot_keys??[]) {
        const key=positionKey(target.episode,target.scene,shot)
        if(row.selected_event_id) selected.set(key,{file:file.file_id,selected:true,changed:row.inputs_changed})
        else if(row.candidate_event_id) candidates.set(key,candidates.has(key)?null:{file:file.file_id,selected:false})
      }
      continue
    }
    if (!row.selected_event_id || !isSingle(row,workMedia(file.path))) continue
    const key=positionKey(target.episode,target.scene,target.shot)
    const ids=groups.get(key) || []
    ids.push(file.file_id)
    groups.set(key,ids)
  }
  return (episode:string,scene:string,shot:DramaShot)=>{
    const key=positionKey(episode,scene,shot.key)
    const single=resolveChoice(shot,groups.get(key) || [])
    const range=selected.get(key) ?? (!single.file && !single.conflict ? candidates.get(key) : undefined)
    return {single,range}
  }
}

export async function readSingleChoice(reader:ProjectReader, position:{episode:string;scene:string;shot:string}, signal:AbortSignal) {
  const shot=reader.content?.ai_short_drama?.episodes.find(e=>e.key===position.episode)?.scenes
    .find(s=>s.key===position.scene)?.shots.find(s=>s.key===position.shot)
  if (!shot) return
  try {
    const choices=await readShotChoices(reader,signal)
    const result=choices?.(position.episode,position.scene,shot)
    if (!result) return
    const {single,range}=result
    return {...single,combined:!!range && range!=='unverified' && range.selected,unknown:range==='unverified'}
  } catch {
    return {...singleChoice(shot,[]),unknown:true}
  }
}
