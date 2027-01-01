import type { DramaEpisode, ProjectFile } from './project-content.ts'
import { currentWork, rangeLabel, workMedia, type WorkItem } from './production-board.ts'

export const unselectedTake = '尚未选用'

// Never infer a final take from a preview, a matching filename or a bare shot number.
export function editingSources(episodes: DramaEpisode[], files: ProjectFile[], tasks: WorkItem[], revision: string) {
  const byId = new Map(files.map(file => [file.file_id, file]))
  const ranges = new Map<string,{keys:string[],file:ProjectFile,label:string}>()
  const reserved=new Set<string>()
  for (const task of tasks) {
    if (task.target_kind!=='shot_range' || task.phase!=='selected' || !task.selection_event_id ||
        !task.selected_event_id || task.production_revision_id!==revision || !task.shot_keys?.includes(task.target_key??'')) continue
    for (const k of task.shot_keys) reserved.add([task.episode_key,task.scene_key,k].join('/'))
  }
  const adopted = new Map<string, Set<string>>()
  for (const { row, target, file } of currentWork(episodes, tasks, files, revision)) {
    if (!file || !target || !('shot' in target) || !row.selected_event_id || row.timed_out || workMedia(file.path) !== 'video') continue
    const key = [target.episode, target.scene, target.shot].join('/')
    if (row.target_kind==='shot_range' && row.shot_keys) {
      const original=byId.get(file.file_id)
      if (!original) continue
      for (const k of row.shot_keys) {
        const member=[target.episode,target.scene,k].join('/')
        ranges.set(member,{keys:row.shot_keys,file:original,label:rangeLabel(row)+(row.inputs_changed?' · 分镜已修改':'')})
      }
      continue
    }
    if (row.stage && row.stage !== 'shooting') continue
    const ids = adopted.get(key) ?? new Set<string>()
    ids.add(file.file_id)
    adopted.set(key, ids)
  }
  return episodes.map(episode => {
    const scenes = episode.scenes.map(scene => {
      const shots = scene.shots.map(shot => {
        const key = [episode.key, scene.key, shot.key].join('/')
        const range=ranges.get(key)
        if (range) {
          const last=scene.shots.find(s=>s.key===range.keys.at(-1))
          return {key,scene,shot,keys:range.keys,label:range.label,title:shot.title+' → '+last?.title,issue:'',file:range.file}
        }
        if (reserved.has(key)) return {key,scene,shot,keys:[shot.key],title:shot.title,label:'合拍',issue:'合拍范围或版本已变化，请回原镜核对',file:undefined}
        const selected = shot.selected_result_file_id
        const ids = adopted.get(key) ?? new Set<string>()
        if (selected) ids.add(selected)
        const id = ids.size === 1 ? [...ids][0] : undefined
        const file = id && byId.get(id)
        const version = shot.versions?.find(v => v.purpose === 'shot_video' &&
          v.file_refs.some(r => r.purpose === 'video' && r.file_id === id))
        const ref = version?.file_refs.find(r => r.purpose === 'video')
        const states = [shot.review?.state, version?.review?.state]
        const issue = states.includes('rejected') ? '已退回' :
          states.includes('in_review') ? '审核中' :
          ids.size > 1 ? '有不同选用记录，请核对本镜' :
          !id ? unselectedTake :
          !file || !file.content_ref?.version_id || workMedia(file.path) !== 'video' ||
          ((selected || shot.result_file_ids.length) && !shot.result_file_ids.includes(id)) ||
          (ref && (ref.content_ref.version_id !== file.content_ref.version_id ||
            ref.content_ref.artifact_id !== file.content_ref.artifact_id ||
            ref.content_ref.store_id !== file.content_ref.store_id)) ? '原件或版本不符' : ''
        const label = version?.label || (selected ? '第 ' + (shot.result_file_ids.indexOf(selected) + 1) + ' 条' : '岗位已采用')
        return { key, scene, shot, keys:[shot.key], title:shot.title, label, issue, file: !issue && file ? file : undefined }
      }).filter(c=>c.shot.key===c.keys[0])
      return { scene, shots }
    })
    return { episode, scenes, clips: scenes.flatMap(s => s.shots).filter(s => s.file) }
  })
}

export function editNeighbours(group: ReturnType<typeof editingSources>[number], scene: string, shot: string) {
  const items = group.scenes.find(s => s.scene.key === scene)?.shots
  const index = items?.findIndex(s => s.keys.includes(shot)) ?? -1
  if (!items || index < 0) return
  const clip = (i: number) => {
    const {shot, keys, file, issue} = items[i]
    return {key: shot.key, file, keys, issue}
  }
  return {
    current: clip(index),
    previous: index ? clip(index - 1) : undefined,
    next: index + 1 < items.length ? clip(index + 1) : undefined,
  }
}

export function replacementOptions(episodes:DramaEpisode[], files:ProjectFile[], tasks:WorkItem[], revision:string,
    part:import('./drama-cut-review.ts').CutChapter) {
  if (!part.selection || part.keys.length<2) return []
  const rows = currentWork(episodes,tasks,files,revision).filter(({row,target,file}) =>
    target?.episode===part.episode && target.scene===part.scene && row.stage==='shooting' &&
    row.phase==='selected' && row.selected_event_id && !row.timed_out && file && /\.mp4$/i.test(file.path))
  const range = rows.find(({row})=>row.target_kind==='shot_range' && row.selection_event_id===part.selection &&
    row.shot_keys?.length===part.keys.length && row.shot_keys.every((k,i)=>k===part.keys[i]))
  if (!range) return []
  return rows.flatMap(({row,file}) => {
    if (row.target_kind!=='shot' || row.inputs_changed || !row.target_key || !part.keys.includes(row.target_key) ||
        !row.selected_event_id || !file || file.file_id===range.file?.file_id) return []
    return [{label:row.target_key+' · '+row.brief, task_id:row.task_id, candidate_event_id:row.selected_event_id,
      file_id:file.file_id, version_id:file.content_ref.version_id}]
  })
}
