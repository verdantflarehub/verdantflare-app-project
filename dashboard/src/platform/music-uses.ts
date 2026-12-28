import { deliveryState } from './creative-delivery.ts'
import { dramaHref, isDramaKey } from './drama-route.ts'
import { collectProjects } from './project-management.ts'
import { ProjectReader, isProjectID, type MusicUse, type ProjectFile, type ProjectItem } from './project-reader.ts'
import { scoreSongs } from './project-source.ts'
import { selectedAudio, workbench } from './workbench.ts'
import { callTool } from './mcp.ts'
import type { RouteLocationRaw } from 'vue-router'

export type Destination = { key: string; label: string; to: RouteLocationRaw }
type Location = { item: ProjectItem; use: MusicUse | { kind: 'mv'; object: string; revision_id: string } }

function destination({ item, use }: Location): Destination {
  const id = item.project_id
  const key = [id, use.kind, 'key' in use ? use.key : ''].join('/')
  if (use.kind === 'score') {
    if (item.category !== 'ai_short_drama' || !isDramaKey(use.key)) throw Error()
    const to = dramaHref({ projectId: id, tab: 'music', kind: 'music', material: use.key, query: {} })
    return { key, label: [item.name, ...(use.episodes || []), use.name].join(' · '), to }
  }
  if (item.category !== 'creative_video') throw Error()
  const query = { category: item.category, project: id }
  const link = (label: string, tab: string, position = {}) => ({
    key, label, to: { path: '/projects', query: { ...query, tab, ...position } },
  })
  switch (use.kind) {
    case 'mv': return link('MV · ' + item.name, 'desk')
    case 'brief': return link(item.name + ' · 拍摄用曲', 'cast')
    case 'edit': return link(item.name + ' · 剪辑方案 ' + use.number, 'edit', { edit: use.key })
    case 'package': return link([item.name, '导出 ' + use.number, deliveryState(use.state)].join(' · '),
      'delivery', { variant: use.variant_key, package: use.key })
  }
}

function identity(file: Pick<ProjectFile, 'file_id' | 'content_ref'>) {
  const ref = file.content_ref
  return [file.file_id, ref.store_id, ref.artifact_id, ref.version_id].join('/')
}

// Keep only links for files still present in this music project. Read each
// pinned music revision once, never the consumer's screenplay or edit list.
export async function musicDestinations(reader: ProjectReader, active: () => boolean, signal: AbortSignal) {
  const project = reader.project!
  const links = new Map<string, Destination[]>()
  const files = new Set(project.manifest.files.map(identity))
  const revisions = new Map<string, Location[]>()
  let incomplete = false
  function add(item: ProjectItem, use: Location['use']) {
    if (!isProjectID(use.revision_id)) throw Error()
    const rows = revisions.get(use.revision_id) || []
    rows.push({ item, use })
    revisions.set(use.revision_id, rows)
  }
  for (const category of ['creative_video', 'ai_short_drama'] as const) {
    const items = await collectProjects(category,
      args => callTool('project.list', { ...args, include_music_uses_of: project.project_id }), active)
    for (const item of items) {
      const src = item.source_work
      if (category === 'creative_video' && item.production_format === 'mv' && src?.project_id === project.project_id)
        add(item, { kind: 'mv', object: src.object, revision_id: src.revision_id })
      if (!item.music_uses) incomplete = true
      for (const use of item.music_uses || []) add(item, use)
    }
  }
  for (const [revision, rows] of revisions) {
    if (!active()) throw Error()
    const history = revision === project.revision_id ? undefined : new ProjectReader(project.project_id, revision)
    const dispose = () => history?.dispose()
    signal.addEventListener('abort', dispose, { once: true })
    try {
      await history?.load()
      const source = history || reader
      const original = source.project!
      if (!active() || original.manifest.category !== 'music') throw Error()
      const board = workbench(original)
      const songs = new Map(scoreSongs(original, source.content).map(s => [s.key, s.file]))
      const manifest = new Map(original.manifest.files.map(f => [f.file_id, f]))
      for (const row of rows) {
        const use = row.use
        let file: ProjectFile | undefined
        if (use.kind === 'mv') file = selectedAudio(original, board[use.object])
        else if (use.kind === 'score') file = manifest.get(songs.get(use.song_key) || '')
        else {
          file = manifest.get(use.file_id)
          if (!file || identity(file) !== identity(use)) {
            incomplete = true
            continue
          }
        }
        if (!file) {
          incomplete = true
          continue
        }
        if (!files.has(identity(file))) continue
        const list = links.get(file.file_id) || []
        list.push(destination(row))
        links.set(file.file_id, list)
      }
    } finally {
      signal.removeEventListener('abort', dispose)
      dispose()
    }
  }
  return { links, incomplete }
}
