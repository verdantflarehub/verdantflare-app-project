import type { DramaEpisode, ProjectFile } from './project-content.ts'
import { currentWork, workMedia, type WorkItem } from './production-board.ts'

// Never infer a final take from a preview, a matching filename or a bare shot number.
export function editingSources(episodes: DramaEpisode[], files: ProjectFile[], tasks: WorkItem[], revision: string) {
  const byId = new Map(files.map(file => [file.file_id, file]))
  const adopted = new Map<string, Set<string>>()
  for (const { row, target, file } of currentWork(episodes, tasks, files, revision)) {
    if (!file || !target || !('shot' in target) || !row.selected_event_id || row.timed_out || workMedia(file.path) !== 'video') continue
    const key = [target.episode, target.scene, target.shot].join('/')
    const ids = adopted.get(key) ?? new Set<string>()
    ids.add(file.file_id)
    adopted.set(key, ids)
  }
  return episodes.map(episode => {
    const scenes = episode.scenes.map(scene => {
      const shots = scene.shots.map(shot => {
        const key = [episode.key, scene.key, shot.key].join('/')
        const selected = shot.selected_result_file_id
        const ids = adopted.get(key) ?? new Set<string>()
        if (selected) ids.add(selected)
        const id = ids.size === 1 ? [...ids][0] : undefined
        const file = id && byId.get(id)
        const version = shot.versions.find(v => v.purpose === 'shot_video' &&
          v.file_refs.some(r => r.purpose === 'video' && r.file_id === id))
        const ref = version?.file_refs.find(r => r.purpose === 'video')
        const states = [shot.review?.state, version?.review.state]
        const issue = states.includes('rejected') ? '已退回' :
          states.includes('in_review') ? '审核中' :
          ids.size > 1 ? '有不同选用记录，请核对本镜' :
          !id ? '尚未选用' :
          !file || !file.content_ref?.version_id || workMedia(file.path) !== 'video' ||
          (selected && !shot.result_file_ids.includes(selected)) ||
          (ref && (ref.content_ref.version_id !== file.content_ref.version_id ||
            ref.content_ref.artifact_id !== file.content_ref.artifact_id ||
            ref.content_ref.store_id !== file.content_ref.store_id)) ? '原件或版本不符' : ''
        const label = version?.label || (selected ? '第 ' + (shot.result_file_ids.indexOf(selected) + 1) + ' 条' : '岗位已采用')
        return { key, scene, shot, label, issue, file: !issue && file ? file : undefined }
      })
      return { scene, shots }
    })
    return { episode, scenes, clips: scenes.flatMap(s => s.shots).filter(s => s.file) }
  })
}

export function editNeighbours(group: ReturnType<typeof editingSources>[number], scene: string, shot: string) {
  const items = group.scenes.find(s => s.scene.key === scene)?.shots
  const index = items?.findIndex(s => s.shot.key === shot) ?? -1
  if (!items || index < 0) return
  const clip = (i: number) => ({ key: items[i].shot.key, file: items[i].file })
  return {
    current: clip(index),
    previous: index ? clip(index - 1) : undefined,
    next: index + 1 < items.length ? clip(index + 1) : undefined,
  }
}
