import { inputVersions, type WorkField } from './workbench.ts'
import type { ProjectFile } from './project-content.ts'

type Track = Record<string, WorkField>
export type MusicRange = { start: number; end: number }
export type PlayingRange = MusicRange & { file: string; duration: number }

function bounded({ start, end }: MusicRange) {
  return Number.isFinite(start) && Number.isFinite(end) && start >= 0 && end - start >= 0.1 - 1e-9 && end - start <= 60
}

export function rangeProblem(source?: ProjectFile, playing?: PlayingRange) {
  if (!source) return '请先选用本曲的音频版本。'
  if (!playing) return '请等选用版加载完成。'
  if (source.file_id !== playing.file) return '请切回 A · 已选版，核对要修改的区间。'
  if (!bounded(playing) || !Number.isFinite(playing.duration) || playing.end > playing.duration)
    return '请在本曲内圈选 0.1 至 60 秒，不会自动截短。'
  if (!playing.start && playing.end === playing.duration) return '请在试听区圈选要修改的片段，不能使用整曲。'
  return ''
}

export function rangeText(range: MusicRange) {
  return range.start + ' – ' + range.end + ' 秒'
}

export function rangeValue(source: ProjectFile, playing: PlayingRange, row: Track, editing: boolean) {
  if (rangeProblem(source, playing) || (!editing && !row.revision_request?.value.trim())) return
  return JSON.stringify({
    start: playing.start,
    end: playing.end,
    file: source.file_id,
    version: source.content_ref.version_id,
    basis: inputVersions('music', row),
    // The new request and range share the commit ID only when submitted together.
    request: editing ? null : row.revision_request.version,
  })
}

function parse(value: string) {
  try {
    const r = JSON.parse(value)
    if (r && bounded(r)) return { start: Number(r.start), end: Number(r.end), file: r.file, version: r.version, basis: r.basis, request: r.request }
  } catch { /* Previous revisions can contain free text. */ }
}

export function rangeLabel(value: string) {
  const r = parse(value)
  return r ? rangeText(r) : '请重新核对选段'
}

export function savedRange(row: Track, source?: ProjectFile): MusicRange | undefined {
  const field = row.redraw_range, request = row.revision_request
  if (!source || !field?.human || !request?.human || !request.value.trim()) return
  const r = parse(field.value)
  if (!r || r.file !== source.file_id || r.version !== source.content_ref.version_id ||
    r.basis !== inputVersions('music', row) ||
    (r.request === null ? field.version : r.request) !== request.version) return
  return { start: r.start, end: r.end }
}
