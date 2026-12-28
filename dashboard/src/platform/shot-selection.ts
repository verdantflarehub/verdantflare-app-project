import type { DramaShot } from './project-content.ts'
import type { ProjectReader } from './project-reader.ts'
import { readProduction, reviewForShot, type WorkPage } from './production-board.ts'
import { callTool } from './mcp.ts'

export function singleChoice(shot: DramaShot, adopted: ReturnType<typeof reviewForShot>) {
  const ids = new Set(adopted.filter(({row,kind}) => row.target_kind === 'shot' &&
    row.stage === 'shooting' && kind === 'video' && !row.timed_out).map(({file}) => file.file_id))
  if (shot.selected_result_file_id) ids.add(shot.selected_result_file_id)
  const file = ids.size === 1 ? [...ids][0] : undefined
  const version = file && shot.versions.find(v => v.purpose === 'shot_video' &&
    v.file_refs.some(f => f.purpose === 'video' && f.file_id === file))
  return {file, key:version ? version.key : undefined, conflict:ids.size > 1, unknown:false}
}

// Fixed-version and task views have no live review panel. Only read decisions
// at the current head. A failed lookup must not turn into a negative decision.
export async function readSingleChoice(reader:ProjectReader, position:{episode:string;scene:string;shot:string}, signal:AbortSignal) {
  const project = reader.project, drama = reader.content?.ai_short_drama
  if (!project?.can_write || project.head_revision_id !== project.revision_id || !drama) return
  const { project_id, revision_id } = project
  const shot = drama.episodes.find(e=>e.key===position.episode)?.scenes.find(s=>s.key===position.scene)?.shots.find(s=>s.key===position.shot)
  if (!shot) return
  try {
    const rows = await readProduction(cursor=>{
      signal.throwIfAborted()
      return callTool<WorkPage>('project.crew_task_list',{project_id,include_production:true,limit:100,...(cursor?{cursor}:{})},project_id)
    },{project:project_id,revision:revision_id})
    const adopted = reviewForShot(drama.episodes,rows,{...position,key:position.shot},project.manifest.files,revision_id,true)
    return singleChoice(shot,adopted)
  } catch {
    return {...singleChoice(shot,[]),unknown:true}
  }
}
