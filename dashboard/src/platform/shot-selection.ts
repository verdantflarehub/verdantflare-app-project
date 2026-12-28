import type { DramaShot } from './project-content.ts'
import type { ProjectReader } from './project-reader.ts'
import { currentWork, readProduction, workMedia, type reviewForShot, type WorkPage } from './production-board.ts'
import { callTool } from './mcp.ts'

export function singleChoice(shot: DramaShot, adopted: ReturnType<typeof reviewForShot>) {
  return resolveChoice(shot,adopted.filter(({row,kind}) => isSingle(row,kind)).map(({file}) => file.file_id))
}

function isSingle(row:WorkPage['items'][number],kind:string) {
  return row.target_kind==='shot' && row.stage==='shooting' && kind==='video' && !row.timed_out
}

function resolveChoice(shot:DramaShot,files:string[]) {
  const ids = new Set(files)
  if (shot.selected_result_file_id) ids.add(shot.selected_result_file_id)
  const file = ids.size === 1 ? [...ids][0] : undefined
  const version = file && shot.versions.find(v => v.purpose === 'shot_video' &&
    v.file_refs.some(f => f.purpose === 'video' && f.file_id === file))
  return {file, key:version ? version.key : undefined, conflict:ids.size > 1, unknown:false}
}

// One paged read per wall, scoped to the revision shown. Never index a
// range by its first shot or reuse a decision in another scene.
export async function readShotChoices(reader:ProjectReader,signal:AbortSignal) {
  const project=reader.project, drama=reader.content?.ai_short_drama
  if (!project?.can_write || project.head_revision_id!==project.revision_id || !drama) return
  const {project_id,revision_id}=project
  const rows=await readProduction(cursor=>{
    signal.throwIfAborted()
    return callTool<WorkPage>('project.crew_task_list',{project_id,include_production:true,limit:100,...(cursor?{cursor}:{})},project_id)
  },{project:project_id,revision:revision_id})
  signal.throwIfAborted()
  const groups=new Map<string,string[]>()
  for(const {row,target,file} of currentWork(drama.episodes,rows,project.manifest.files,revision_id)){
    if (!target || !file || !row.selected_event_id || !isSingle(row,workMedia(file.path))) continue
    const key=JSON.stringify([target.episode,target.scene,row.target_key])
    const ids=groups.get(key) || []
    ids.push(file.file_id)
    groups.set(key,ids)
  }
  return (episode:string,scene:string,shot:DramaShot)=>
    resolveChoice(shot,groups.get(JSON.stringify([episode,scene,shot.key])) || [])
}

export async function readSingleChoice(reader:ProjectReader, position:{episode:string;scene:string;shot:string}, signal:AbortSignal) {
  const shot=reader.content?.ai_short_drama?.episodes.find(e=>e.key===position.episode)?.scenes
    .find(s=>s.key===position.scene)?.shots.find(s=>s.key===position.shot)
  if (!shot) return
  try {
    const choices=await readShotChoices(reader,signal)
    return choices?.(position.episode,position.scene,shot)
  } catch {
    return {...singleChoice(shot,[]),unknown:true}
  }
}
