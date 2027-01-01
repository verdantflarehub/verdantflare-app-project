import { originalLabel, personalVideos } from './shot-video.ts'
import type { ProjectContent, ProjectOpen } from './project-content.ts'
import { shotDisplayFiles } from './drama-presentation.ts'
import { framePin, shotAt } from './shot-work.ts'
import { mediaKind, type WorkObject, type Workbench } from './workbench.ts'

export type ShotOption = { file: string; version?: string; movie?: string; label: string; selected: boolean }

// Keep the production version distinct from its file: several edits may reuse one frame.
export function shotPreviewOptions(
  project: ProjectOpen, content: ProjectContent | null, current: WorkObject, board: Workbench, reviewFile?: string,
) {
  const pos = current.position
  if (project.manifest.category !== 'ai_short_drama' || !pos?.shot) return
  const shot = shotAt(content?.ai_short_drama, {
    kind: 'shot', episode: pos.episode, scene: pos.scene, key: pos.shot,
  })
  const items = new Map<string, ShotOption>()
  if (!shot) return items
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const included = new Set<string>()
  for (const v of shot.versions || []) {
    const selected = !!shot.selected_versions?.some(s => s.version_key === v.key &&
      s.purpose === v.purpose && (s.segment_key ?? null) === (v.segment_key ?? null))
    for (const r of shotDisplayFiles(v)) {
      const file = files.get(r.file_id), fixed = r.content_ref
      if (!file || !fixed?.version_id || file.content_ref.version_id !== fixed.version_id ||
          file.content_ref.artifact_id !== fixed.artifact_id || file.content_ref.store_id !== fixed.store_id ||
          !['image', 'video'].includes(mediaKind(file.path))) continue
      const label = [v.label, selected ? '项目选用' : reviewFile === file.file_id ? '本次用片' : '未选用', v.file_refs.length > 1 && file.path.split('/').pop()]
        .filter(Boolean).join(' · ')
      items.set('version:' + [v.key, file.file_id, fixed.version_id].join(':'), {
        file: file.file_id, version: v.key, label, selected,
        movie: v.purpose === 'shot_video' && r.purpose === 'video' && v.review?.state !== 'rejected' ? v.label : undefined,
      })
      included.add(file.file_id)
    }
  }
  function original(id: string | null | undefined, label: string) {
    if (!id || included.has(id)) return
    const file = files.get(id)
    if (!file || mediaKind(file.path) === 'file') return
    items.set(id, { file: id, label: label + ' · ' + file.path.split('/').pop(), selected: false })
    included.add(id)
  }
  const pin=framePin(shot,board[['frame',pos.episode,pos.scene,pos.shot].join('/')]?.adopted,files)
  if (pin) {
    items.set(pin,{file:pin,label:'本镜选用 · '+files.get(pin)!.path.split('/').pop(),selected:true})
    included.add(pin)
  } else if (pin===undefined) original(shot.image_file_id, '镜头原图')
  original(reviewFile, '本次用片')
  for (const id of shot.result_file_ids) original(id, id === shot.selected_result_file_id ? '整镜选用' : '镜头条次')
  for (const id of shot.reference_file_ids) original(id, '本镜参考')
  const row = board[current.key]
  const personal=personalVideos(project,current.key,board,files)
  for (const id of personal.history) original(id, '本镜候选')
  for (const [index,id] of personal.originals.entries()) {
    if (!included.has(id)) items.set(id,{file:id,label:originalLabel(index),selected:false})
    included.add(id)
  }
  for (const [key, label] of [['selected', '工作台选用'], ['candidate', '本镜候选'], ['reference', '本镜参考']]) {
    const field = row?.[key]
    if (field?.file_version && (key !== 'selected' || field.human) &&
        files.get(field.value)?.content_ref.version_id === field.file_version) original(field.value, label)
  }
  return items
}
