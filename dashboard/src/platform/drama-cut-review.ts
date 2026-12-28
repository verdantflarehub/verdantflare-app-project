import type { DramaDeliverable, ProjectFile } from './project-content.ts'

export interface SavedCut {
  key: string
  title: string
  episode: string | null
  film: string
  timeline?: string
}

// A cut and its timeline are siblings on one delivery. Never pair by title,
// episode, file order or whichever shots are currently selected.
export function savedCut(d: DramaDeliverable, files: Map<string, ProjectFile>): SavedCut | undefined {
  const members = d.file_ids.map(id => files.get(id))
  const film = members.find(f => f?.role === 'deliverable' && f.path === 'deliverables/edit/' + d.key + '/film.mp4')
  if (!film?.content_ref?.version_id) return
  const timeline = members.find(f => f?.role === 'document' && f.path === 'Production/Edits/' + d.key + '/timeline.json')
  return { key: d.key, title: d.title, episode: d.episode_key, film: film.file_id,
    timeline: timeline?.content_ref?.version_id ? timeline.file_id : undefined }
}

interface Entry {
  timeline_in_frame: number
  source: {episode_key: string; scene_key: string; shot_key: string; source_in_frame: number; source_out_frame: number}
  shot_keys?: string[]
  selection_event_id?: string
}

const key = (v: unknown): v is string => typeof v === 'string' && /^[a-zA-Z0-9_-]{1,64}$/.test(v)
function invalid(): never { throw Error('本版时间线与候审片不符，暂不能按镜定位。') }

export function cutChapters(cut: SavedCut, text: string, duration: number) {
  const data = JSON.parse(text)
  if (data?.edit_id !== cut.key || data.fps !== 24 || !Array.isArray(data.items) ||
      data.items.length < 2 || data.items.length > 12 || !Number.isFinite(duration)) invalid()
  let cursor = 0
  const used = new Set<string>()
  const chapters = (data.items as Entry[]).map(item => {
    const source = item?.source
    if (!source || item.timeline_in_frame !== cursor) invalid()
    const {episode_key: ep, scene_key: scene, shot_key: shot, source_in_frame: start, source_out_frame: end} = source
    if (!key(ep) || !key(scene) || !key(shot) || (cut.episode && ep !== cut.episode) ||
        !Number.isInteger(start) || !Number.isInteger(end) || start < 0 || end > 384 || end <= start || end-start > 360) invalid()
    const keys = item.shot_keys === undefined ? [shot] : item.shot_keys
    if (!Array.isArray(keys) || keys[0] !== shot ||
        (item.shot_keys !== undefined && (keys.length < 2 || !key(item.selection_event_id)))) invalid()
    for (const member of keys) {
      const path = [ep, scene, member].join('/')
      if (!key(member) || used.has(path)) invalid()
      used.add(path)
    }
    const at = cursor
    cursor += end-start
    return { at, end: cursor, location: ep + ' · ' + scene,
      label: keys.length === 1 ? shot : shot + '–' + keys.at(-1) + ' 合拍' }
  })
  if (cursor > 2880 || cursor !== data.target_frames || Math.round(duration*24) !== cursor) invalid()
  return chapters
}
