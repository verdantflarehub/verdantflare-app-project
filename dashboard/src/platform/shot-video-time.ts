import type { ProjectFile, ProjectOpen } from './project-content.ts'
import type { AppSDK } from './types.ts'

type Bounds = [number, number]
export type FilmResult = { latest?: string; extra?: { run: string; artifact: string } }
export type FilmSource = {
  ids: string[]
  key?: string
  fallback?: string
  imported?: boolean
  ranges?: {file:string;label:string}[]
  run?: string
  // Includes rejected and reference files. A task receipt must not reintroduce them.
  excluded?: string[]
}

function bounds(value: unknown): Bounds | undefined {
  if (Array.isArray(value) && value.length === 2 && value.every(t => Number.isSafeInteger(t) && t > 0)
    && value[0] <= value[1]) return [value[0], value[1]]
}

// The newest lower bound must be strictly later than every other upper bound.
// Missing producer evidence, ties and overlapping intervals preserve the fallback.
export function newest(times: Map<string, Bounds | undefined>) {
  let winner = '', start = 0
  for (const [id, time] of times) {
    if (!time) return
    if (time[0] > start) { start = time[0]; winner = id }
  }
  for (const [id, time] of times) if (id !== winner && time && time[1] >= start) return
  return times.size > 1 ? winner : undefined
}

export async function resolveFilms(sdk: AppSDK, project: ProjectOpen, files: Map<string, ProjectFile>,
  source: FilmSource, signal: AbortSignal): Promise<FilmResult> {
  const access = { project_id: project.project_id, project_revision_id: project.revision_id }
  const unique = new Map<string, ProjectFile>()
  for (const id of source.ids) {
    const file = files.get(id)
    if (!file?.content_ref?.version_id) return {}
    if (!unique.has(file.content_ref.version_id)) unique.set(file.content_ref.version_id, file)
  }
  const result: FilmResult = {}
  const times = new Map<string, Bounds | undefined>()
  const run = source.run
  if (run && !signal.aborted) {
    try {
      const r = await sdk.capabilities.call('artifact.read', { mode:'metadata', project_video_run_id:run, ...access },
        { signal }) as Record<string, unknown>
      if (r?.status === 'hit' && r.mime === 'video/mp4' && typeof r.artifact_id === 'string'
        && /^vfa1_[0-9a-f-]{36}$/.test(r.artifact_id) && typeof r.size === 'number' && Number.isSafeInteger(r.size)
        && r.size > 0 && r.size <= 128*1024*1024 && typeof r.sha256 === 'string' && /^[a-f0-9]{64}$/.test(r.sha256)) {
        const version = r.artifact_id.slice(5)
        const same = unique.get(version)
        if (same) times.set(same.file_id, bounds(r.video_window))
        else if (!source.excluded?.includes(version)) {
          result.extra = { run, artifact:r.artifact_id }
          times.set('run', bounds(r.video_window))
        }
      }
    } catch { /* A pending or inaccessible task must not hide an existing take. */ }
  }
  if (signal.aborted || source.imported || unique.size + Number(!!result.extra) < 2 || (result.extra && !times.get('run'))) return result
  const queue = [...unique.values()].filter(f => !times.get(f.file_id))
  async function readNext() {
    while (!signal.aborted && queue.length) {
      const file = queue.shift()!
      const ref = file.content_ref
      times.set(file.file_id, undefined)
      try {
        const r = await sdk.capabilities.call('artifact.read', { mode:'metadata', content_ref:{...ref}, access },
          { signal }) as Record<string, unknown>
        const v = r?.version as Record<string, unknown> | undefined
        if (r?.mode === 'metadata' && v?.mime === 'video/mp4' && v.store_id === ref.store_id
          && v.artifact_id === ref.artifact_id && v.version_id === ref.version_id)
          times.set(file.file_id, bounds(r.video_window))
      } catch { /* No time evidence for this version. */ }
      if (!times.get(file.file_id)) return
    }
  }
  await Promise.all([readNext(), readNext()])
  if (!signal.aborted) result.latest = newest(times)
  return result
}
