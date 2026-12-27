import type { ContentRef, CreativeMusicSource, CreativeVideoContent, ProjectOpen } from './project-content.ts'
import { defaultCreativeDirection } from './project-content.ts'
import { creativeDraft } from './creative-save.ts'
import { mediaKind, originalFiles, workbench } from './workbench.ts'

export type FrameRate = { num: number; den: number }
export type CutClip = { file: string; take: string; start: number; end: number; frames: number }
export const rates: FrameRate[] = [24, 25, 30, 48, 50, 60]
  .map((num) => ({ num, den: 1 }))
  .concat([24000, 30000, 60000].map((num) => ({ num, den: 1001 })))
export function framesAt(seconds: number, fps: FrameRate) {
  return Math.round((seconds * fps.num) / fps.den)
}
export function secondsAt(frame: number, fps: FrameRate) {
  return (frame * fps.den) / fps.num
}
export function validClip(c: CutClip) {
  return (
    [c.start, c.end, c.frames].every(Number.isSafeInteger) &&
    0 <= c.start &&
    c.start < c.end &&
    c.end <= c.frames
  )
}
type Shot = Pick<CreativeVideoContent['shots'][number], 'key' | 'take_keys' | 'planned_frames'>
type Take = Pick<CreativeVideoContent['takes'][number], 'key' | 'file_id' | 'shot_key' | 'status'> & {
  run_ref?: unknown
}
type Item = {
  take_key: string
  source_in_frame: number
  source_out_frame: number
  timeline_in_frame: number
  media_ref: { file_id: string; basis_revision_id: string; content_ref: ContentRef }
}
type Edit = { key: string; fps: FrameRate; items: Item[] }
type Film = { shots: Shot[]; takes: Take[]; sequences: { key: string; shot_keys: string[] }[]; edits: Edit[] }
export type CutSource = Pick<CutClip, 'file' | 'take'>

// A formal shot decision supersedes workbench choices. Never give a rejected
// take a second identity just because the same file is still in the project.
export function cutSources(project: ProjectOpen, film?: Pick<Film, 'takes'>): CutSource[] {
  const data = workbench(project)
  const board = Object.values(data)
  const originals = originalFiles(data)
  return project.manifest.files.flatMap((f) => {
    if (mediaKind(f.path) !== 'video') return []
    const file = f.file_id
    const takes = film?.takes.filter((t) => t.file_id === file) || []
    if (takes.length) return takes.filter((t) => t.status === 'selected').map((t) => ({ file, take: t.key }))
    const version = f.content_ref.version_id
    const selected = board.some(
      (r) => r.selected?.human && r.selected.value === file && r.selected.file_version === version,
    )
    const original =
      originals.has(file + '/' + version) &&
      f.role === 'reference' &&
      f.path.startsWith('workbench/reference/') &&
      !board.some((r) => r.generation?.candidate_inputs?.[version] !== undefined)
    return selected || original ? [{ file, take: '' }] : []
  })
}
function nextKey(items: { key: string }[], prefix: string) {
  let n = items.length + 1
  const keys = new Set(items.map((i) => i.key))
  while (keys.has(prefix + n)) n++
  return prefix + n
}
export function cutDocument(
  project: ProjectOpen,
  original: Record<string, unknown> | undefined,
  clips: CutClip[],
  fps: FrameRate,
  music: CreativeMusicSource | null,
) {
  if (
    project.manifest.category !== 'creative_video' ||
    !project.can_write ||
    project.production_phase ||
    project.revision_id !== project.head_revision_id
  )
    throw Error('请打开可编辑的当前修订。')
  const form = project.manifest.extensions?.['studio.production_format']
  if (!original && project.manifest.domain_documents.some((d) => d.document_type === 'project-content'))
    throw Error('请重新读取原片资料。')
  if (!original && form === 'mv' && !music) throw Error('请先在工作台导入本片音频或关联歌曲。')
  if (
    !clips.length ||
    clips.length > 10000 ||
    !clips.every(validClip) ||
    !rates.some((r) => r.num === fps.num && r.den === fps.den)
  )
    throw Error('请核对剪辑帧率和每段入点、出点。')
  const direction = defaultCreativeDirection(form)
  const doc = original
    ? structuredClone(original)
    : creativeDraft(
        direction,
        project.manifest.name.slice(0, 256),
        { client: '', audience: '', action: '', message: '' },
        music,
      )
  const film = doc.creative_video as Film
  const sources = cutSources(project, film)
  const added = new Map<string, string>()
  let cursor = 0
  const items = clips.map((c) => {
    if (!sources.some((s) => s.file === c.file && s.take === c.take))
      throw Error('请先核对原片版本或选用条次。')
    const file = project.manifest.files.find((f) => f.file_id === c.file)!
    let take = c.take || added.get(c.file)
    if (!take) {
      const shot = nextKey(film.shots, 'source-')
      take = nextKey(film.takes, 'take-')
      added.set(c.file, take)
      film.shots.push({ key: shot, planned_frames: c.frames, take_keys: [take] })
      film.takes.push({ key: take, shot_key: shot, file_id: c.file, run_ref: null, status: 'selected' })
    }
    const timeline_in_frame = cursor
    cursor += c.end - c.start
    if (!Number.isSafeInteger(cursor)) throw Error('剪辑总时长超出范围。')
    return {
      take_key: take,
      media_ref: {
        basis_revision_id: project.revision_id,
        file_id: file.file_id,
        content_ref: file.content_ref,
      },
      timeline_in_frame,
      source_in_frame: c.start,
      source_out_frame: c.end,
    }
  })
  if (added.size)
    film.sequences.push({
      key: nextKey(film.sequences, 'originals-'),
      shot_keys: film.shots.slice(-added.size).map((s) => s.key),
    })
  const edit = {
    key: nextKey(film.edits, 'cut-'),
    fps: { ...fps },
    items,
    state: 'rough',
    parent_key: null,
    project_file_id: null,
    music_source: null,
  }
  film.edits.push(edit)
  return { doc, edit }
}

// Replays must use the original edit's take, even if another take won later.
export function replayCut(project: ProjectOpen, film: Film, key: string) {
  const edit = film.edits.find((e) => e.key === key)
  if (
    !edit ||
    !edit.items.length ||
    ![edit.fps.num, edit.fps.den].every((n) => Number.isSafeInteger(n) && n > 0)
  )
    throw Error('剪辑版本或帧率不可用。')
  let cursor = 0
  const clips = edit.items.map((i) => {
    if (i.timeline_in_frame !== cursor) throw Error('剪辑时间轴有空隙或重叠，请核对剪点。')
    cursor += i.source_out_frame - i.source_in_frame
    if (!Number.isSafeInteger(cursor)) throw Error('剪辑时间轴超出范围。')
    const t = film.takes.find((t) => t.key === i.take_key)
    const f = project.manifest.files.find((f) => f.file_id === t?.file_id)
    const ref = i.media_ref.content_ref
    if (
      !f ||
      f.file_id !== i.media_ref.file_id ||
      f.content_ref.store_id !== ref.store_id ||
      f.content_ref.artifact_id !== ref.artifact_id ||
      f.content_ref.version_id !== ref.version_id
    )
      throw Error('无法核对该版原片，请查看原修订。')
    return {
      file: f.file_id,
      take: i.take_key,
      start: i.source_in_frame,
      end: i.source_out_frame,
      frames: i.source_out_frame,
    }
  })
  if (!clips.every(validClip)) throw Error('原剪辑区间不可用。')
  return { clips, fps: edit.fps, offsets: edit.items.map((i) => secondsAt(i.timeline_in_frame, edit.fps)) }
}

// Same identity as creativeMusicRightKey in Project. A new mix needs its own evidence.
export async function musicRightKey(music: CreativeMusicSource) {
  const parts =
    music.kind === 'project_file'
      ? [
          music.kind,
          music.project_id,
          music.revision_id,
          '',
          '',
          music.file_id,
          music.content_ref.store_id,
          music.content_ref.artifact_id,
          music.content_ref.version_id,
        ]
      : [music.kind, '', '', music.asset_id, music.asset_version_id, music.file_id, '', '', '']
  const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(parts.join('|')))
  return [...new Uint8Array(hash)].map((value) => value.toString(16).padStart(2, '0')).join('')
}

export async function checkReplayMusic(project: ProjectOpen, music: CreativeMusicSource, rights: unknown) {
  if (music.kind !== 'project_file') throw Error('此版配乐缺少可核对的固定文件。')
  const identity = await musicRightKey(music)
  const allowed = musicCleared(project, identity, rights, true)
  if (!allowed) throw Error('这版配乐缺少有效的 Studio 内部使用许可。仍可单看原片。')
  return music
}

export function fixedReplayAudio(
  owner: ProjectOpen,
  source: Extract<CreativeMusicSource, { kind: 'project_file' }>,
  origin: ProjectOpen,
) {
  const file = origin.manifest.files.find((f) => f.file_id === source.file_id)
  const ref = source.content_ref
  if (
    origin.project_id !== source.project_id ||
    origin.revision_id !== source.revision_id ||
    (origin.project_id !== owner.project_id && origin.manifest.category !== 'music') ||
    !file ||
    file.content_ref.store_id !== ref.store_id ||
    file.content_ref.artifact_id !== ref.artifact_id ||
    file.content_ref.version_id !== ref.version_id
  )
    throw Error('配乐与此版剪辑记录的原件不一致。')
  return file.file_id
}

export function musicCleared(project: ProjectOpen, identity: string, rights: unknown, internal = false) {
  const today = new Date().toISOString().slice(0, 10)
  return (
    !!identity &&
    Array.isArray(rights) &&
    rights.some((r) => {
      if (r?.subject_kind !== 'music' || r.subject_key !== identity || r.status !== 'cleared') return false
      const expiry = r.expires_on
      if (expiry != null && expiry !== '') {
        const time = Date.parse(expiry)
        if (!Number.isFinite(time) || new Date(time).toISOString().slice(0, 10) !== expiry || expiry < today)
          return false
      }
      return (
        project.manifest.files.some((f) => f.file_id === r.evidence_file_id) &&
        Array.isArray(r.uses) &&
        r.uses.includes('music_sync') &&
        Array.isArray(r.channels) &&
        r.channels.length > 0 &&
        (!internal || r.channels.includes('studio')) &&
        Array.isArray(r.territories) &&
        r.territories.length > 0 &&
        (!internal || r.territories.includes('internal'))
      )
    })
  )
}
