import type { ProjectContent, ProjectOpen } from './project-content.ts'
import { rangeVideos } from './shot-selection.ts'
import { framePin } from './shot-work.ts'
import { originalLabel, personalVideos } from './shot-video.ts'
import { workbench } from './workbench.ts'

export type ShotSample = { file: string; label: string }

// These clips can be watched. They do not grant a production decision or a cut source.
export function shotSamples(project: ProjectOpen, content: ProjectContent | null) {
  const result = new Map<string, ShotSample[]>()
  const board = workbench(project)
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const episodes = content?.ai_short_drama?.episodes ?? []
  const ranges = Object.keys(board).some(key => key.startsWith('range/')) ? rangeVideos(episodes, project, []) : undefined
  const takes = new Map((content?.creative_video?.takes ?? []).map(t => [t.key, t]))
  function collect(key: string, frame: string | null | undefined, registered: string[]) {
    if (!board[key]?.generation && !board[key]?.imported_take && !ranges?.has(key)) return
    const own = personalVideos(project, key, board, files)
    const pin = board[key.replace(/^[^/]+/, 'frame')]?.adopted
    const clips: ShotSample[] = []
    const seen = new Set(registered.map(id => files.get(id)?.content_ref?.version_id))
    function add(file: string, label: string) {
      const version = files.get(file)?.content_ref?.version_id
      if (!version || seen.has(version)) return
      seen.add(version)
      clips.push({ file, label })
    }
    if (frame && pin?.human && pin.value === frame) {
      for (const id of own.current) add(id, '本镜样片')
    }
    for (const sample of ranges?.get(key) ?? []) add(sample.file, sample.label)
    own.originals.forEach((id, i) => add(id, originalLabel(i)))
    if (frame && pin?.human && pin.value === frame && own.previous && own.previousLabel)
      add(own.previous, own.previousLabel)
    if (clips.length) result.set(key, clips)
  }
  for (const shot of content?.creative_video?.shots ?? []) {
    collect('shot/' + shot.key, shot.storyboard_file_id,
      (shot.take_keys ?? []).flatMap(k => takes.get(k)?.file_id || []))
  }
  for (const item of content?.video?.storyboards ?? [])
    collect('board/' + item.key, item.image_file_id, item.result_file_ids ?? [])
  for (const ep of episodes) for (const scene of ep.scenes) for (const shot of scene.shots) {
    const suffix = [ep.key, scene.key, shot.key].join('/')
    const registered = [...(shot.result_file_ids ?? []), ...(shot.versions ?? []).filter(v => v.purpose === 'shot_video')
      .flatMap(v => v.file_refs.map(f => f.file_id))]
    collect('shot/' + suffix, framePin(shot, board['frame/' + suffix]?.adopted, files), registered)
  }
  return result
}
