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
  const splice = data.replace_shot === undefined ? undefined : orderedSplice(data.replace_shot)
  let matched = false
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
    let replaced: {shot:string; start:number; end:number} | undefined
    if (splice && item.selection_event_id === splice.selection_event_id) {
      if (matched || keys.length < 2 || !keys.includes(data.shot_key) || splice.in_frame < at ||
          splice.out_frame > cursor || (splice.in_frame === at && splice.out_frame === cursor)) invalid()
      matched = true
      replaced = {shot:data.shot_key, start:splice.in_frame, end:splice.out_frame}
    }
    return { at, end: cursor, replaced, episode:ep, scene, keys, selection:keys.length>1 ? item.selection_event_id : undefined, location: ep + ' · ' + scene,
      label: keys.length === 1 ? shot : shot + '–' + keys.at(-1) + ' 合拍' }
  })
  if ((splice && !matched) || cursor > 2880 || cursor !== data.target_frames || Math.round(duration*24) !== cursor) invalid()
  return chapters
}

export type CutChapter = ReturnType<typeof cutChapters>[number]
export type ShotSplice = {
  edit_id:string; selection_event_id:string; task_id:string; candidate_event_id:string
  file_id:string; version_id:string; in_frame:number; out_frame:number
}
export function orderedSplice(op: ShotSplice): ShotSplice {
  const {edit_id, selection_event_id, task_id, candidate_event_id, file_id, version_id, in_frame, out_frame} = op || {}
  if (!op || Object.keys(op).length!==8 ||
      ![edit_id,selection_event_id,task_id,candidate_event_id,file_id,version_id].every(id =>
        typeof id==='string' && /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(id)) ||
      !Number.isInteger(in_frame) || !Number.isInteger(out_frame) || in_frame<0 || out_frame<=in_frame ||
      out_frame>2880 || out_frame-in_frame>360) throw Error('请核对原剪辑、补拍片和替换区间。')
  return {edit_id, selection_event_id, task_id, candidate_event_id, file_id, version_id, in_frame, out_frame}
}

// Coordinates are absolute frames in the stored render. Never infer a cut
// from the script length of the individual shots.
export function splicePreview(part: CutChapter, start:number, end:number, available:number, total:number) {
  if (![start,end,available,total].every(Number.isInteger) || start<part.at || end>part.end || start>=end ||
      (start===part.at && end===part.end) || end-start>available || total<part.end) return []
  return [
    {replacement:false, from:Math.max(0,start-48), to:start},
    {replacement:true, from:0, to:end-start},
    {replacement:false, from:end, to:Math.min(total,end+48)},
  ].filter(x=>x.to>x.from)
}
