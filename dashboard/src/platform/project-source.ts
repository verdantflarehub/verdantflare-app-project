import { selectedAudio, workbench } from './workbench.ts'
import type { DramaCharacterSource, ProjectContent, ProjectOpen } from './project-content.ts'
import { musicVersionRoute, type MusicSource, type MusicGroup } from './music-production.ts'

export interface ProjectSource {
  key: string; name: string; purpose: string; category: 'character' | 'music'; sourceItem?: string
  project_id: string; revision_id: string; preview_file_id: string | null; item: string
  sourceReferenceFileIds?: string[]
  musicInput?: MusicSource; ownerGroup?: MusicGroup; ownerVersion?: string
}

export interface CharacterCandidateReference {
  file_id: string
  label: string
  group: string
  approved: boolean
}

const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const imageExt = /\.(png|jpe?g|webp|gif)$/i

/** Use explicit, fixed relations only; never derive a source from a name or Markdown. */
export function projectSources(content: ProjectContent | null): ProjectSource[] {
  const castSources: ProjectSource[] = (content?.video?.cast || []).flatMap(cast => cast.project_id && cast.revision_id ? [{
    key: 'project:cast:' + cast.key, name: cast.name, purpose: cast.role === 'lead' ? '本片主角' : '本片配角',
    category: 'character' as const, project_id: cast.project_id, revision_id: cast.revision_id,
    preview_file_id: cast.portrait_file_id, item: cast.key,
  }] : [])
  const characterSources: ProjectSource[] = (content?.ai_short_drama?.globals || []).flatMap(g => g.kind === 'character' && g.character_source ? [{
    key: 'project:character:' + g.key, name: g.name, purpose: '短剧人物', category: 'character' as const,
    project_id: g.character_source.project_id, revision_id: g.character_source.revision_id,
    preview_file_id: null, sourceReferenceFileIds: g.character_source.reference_file_ids, item: g.key,
  }] : [])
  const musicSources: ProjectSource[] = (content?.ai_short_drama?.globals || []).flatMap(g => g.kind === 'music' && g.music_source ? [{
    key: 'project:music:' + g.key, name: g.name, purpose: '短剧配乐', category: 'music',
    project_id: g.music_source.project_id, revision_id: g.music_source.revision_id,
    sourceItem: g.music_source.song_key, preview_file_id: null, item: g.key,
  }] : [])
  // MV 演员：music.mvs[].cast[].character_source；撤权或不可读沿 ProjectSourceDetail 显示「来源不可访问」。
  const roleLabel = { lead: '主演', support: '配角', cameo: '客串' } as const
  const mvCastSources: ProjectSource[] = (content?.music?.mvs || []).flatMap(mv => (mv.cast || []).flatMap(member => member.character_source ? [{
    key: `project:mvcast:${mv.key}:${member.key}`, name: member.name, purpose: `MV 演员 · ${roleLabel[member.role]} · ${mv.title}`,
    category: 'character' as const, project_id: member.character_source.project_id, revision_id: member.character_source.revision_id,
    preview_file_id: null, sourceReferenceFileIds: member.character_source.reference_file_ids, item: mv.key, ownerGroup: 'mvs' as const,
  }] : []))
  const productionSources: ProjectSource[] = []
  const music = content?.music
  if (music) for (const [group, entries] of [['voice', music.voice.models], ['songs', music.songs], ['mvs', music.mvs]] as const) {
    for (const entry of entries) for (const version of entry.production?.versions || []) version.sources.forEach((source, index) => productionSources.push({
      key: `project:production:${group}:${entry.key}:${version.key}:${index}`, name: entry.title, purpose: `${version.label} · ${source.kind === 'song' ? '音乐来源' : source.kind === 'model' ? '人声模型来源' : '干声来源'}`,
      category: 'music', project_id: source.project_id, revision_id: source.revision_id, preview_file_id: null, item: entry.key,
      sourceItem: source.item_key, musicInput: source, ownerGroup: group, ownerVersion: version.key,
    }))
  }
  return [...castSources, ...characterSources, ...mvCastSources, ...musicSources, ...productionSources]
}

export function projectSourceRoute(owner: ProjectOpen, source: ProjectSource, query: Record<string, unknown>, fromDramaPath?: string) {
  const target = { path: '/projects', query: {
    ...query, category: source.category, project: source.project_id, revision: source.revision_id, tab: source.category === 'music' ? 'songs' : 'setting',
    item: source.sourceItem, reference: undefined, candidate: undefined, file: undefined, fixed: undefined, run: undefined,
    material: undefined, scene: undefined, shot: undefined, episode: undefined, continuity: undefined,
    deliverable: undefined, state: undefined, version: undefined, compare: undefined, package: undefined, lighting: undefined,
    from: owner.project_id, fromRevision: owner.revision_id, fromName: owner.manifest.name,
    fromItem: undefined, fromReference: source.key, fromCategory: owner.manifest.category,
    ...(fromDramaPath ? { fromDrama: fromDramaPath } : {}),
  } }
  if (source.musicInput) Object.assign(target.query, musicVersionRoute(query, source.musicInput).query)
  return target
}

export function dramaCharacterSourceRoute(source: DramaCharacterSource, fromDramaPath?: string, dramaRevision?: string) {
  let fromDrama = dramaCharacterReturnRoute(fromDramaPath)
  if (fromDrama && dramaRevision && uuidPattern.test(dramaRevision)) {
    const origin = new URL(fromDrama, 'https://studio.invalid')
    origin.searchParams.set('revision', dramaRevision)
    fromDrama = origin.pathname + origin.search
  }
  return {
    path: '/projects',
    query: {
      category: 'character',
      project: source.project_id,
      revision: source.revision_id,
      tab: 'setting',
      ...(fromDrama ? { fromDrama } : {}),
    },
  }
}

/** Validate a safe return address back to a short-drama character detail (preserving fixed revision, character key, and filters). */
export function dramaCharacterReturnRoute(value: unknown): string | undefined {
  if (typeof value !== 'string' || value.length > 4096 || /[\\\r\n]/.test(value)) return
  if (!value.startsWith('/ai_short_drama/') && !value.startsWith('/projects?')) return
  const url = new URL(value, 'https://studio.invalid')
  if (url.origin !== 'https://studio.invalid' || url.hash) return
  let duplicate = false
  url.searchParams.forEach((_v, k) => { if (url.searchParams.getAll(k).length !== 1) duplicate = true })
  if (duplicate) return
  if (url.pathname.startsWith('/ai_short_drama/')) {
    const parts = url.pathname.split('/').filter(Boolean)
    if (parts.length < 2 || !uuidPattern.test(parts[1])) return
    const rev = url.searchParams.get('revision')
    if (rev !== null && !uuidPattern.test(rev)) return
    url.searchParams.delete('fromDrama')
    return url.pathname + url.search
  }
  if (url.pathname === '/projects' && url.searchParams.get('category') === 'ai_short_drama' && uuidPattern.test(url.searchParams.get('project') || '')) {
    const rev = url.searchParams.get('revision')
    if (rev !== null && !uuidPattern.test(rev)) return
    url.searchParams.delete('fromDrama')
    return url.pathname + url.search
  }
}

export function sourceReturnCategory(value: string): 'video' | 'ai_short_drama' | 'music' {
  return value === 'ai_short_drama' || value === 'music' ? value : 'video'
}

export type ScoreSong = { key: string; title: string; object?: string; file?: string }

// The key belongs to one immutable revision. Keep an existing catalogue
// entry authoritative; an unrelated workbench row must never shadow it.
export function scoreSongs(project: ProjectOpen, content: ProjectContent | null): ScoreSong[] {
  if (project.manifest.category !== 'music') return []
  const board = workbench(project)
  const songs: ScoreSong[] = []
  const registered = new Set<string>()
  for (const entry of content?.music?.songs || []) {
    if (registered.has(entry.key)) throw Error('固定修订中的曲目编号重复。')
    registered.add(entry.key)
    const file = selectedAudio(project, board['song/' + entry.key])
    const selected = entry.production?.selected_version_key
    const version = selected && entry.production?.versions.find(v => v.key === selected && v.review.state !== 'rejected')
    const output = version ? version.file_refs.find(f => f.purpose === 'output') : undefined
    songs.push({ key: entry.key, title: entry.title, file: file?.file_id ?? output?.file_id })
  }
  const objects = new Map<string, string | null>()
  for (const object of Object.keys(board)) {
    const key = object === 'main' ? object
      : object.startsWith('draft/') && uuidPattern.test(object.slice(6)) ? object.slice(6)
      : /^song\/[a-zA-Z0-9_-]+$/.test(object) ? object.slice(5) : ''
    if (key && !registered.has(key)) objects.set(key, objects.has(key) ? null : object)
  }
  for (const [key, object] of objects) {
    if (!object) continue
    const row = board[object]
    const file = selectedAudio(project, row)
    if (!file) continue
    const title = row.title?.value.trim() || (object === 'main' ? project.manifest.name : file.path.split('/').pop()!)
    songs.push({ key, title, object, file: file.file_id })
  }
  return songs
}

export function fixedMusicSource(project: ProjectOpen, content: ProjectContent | null, songKey: string) {
  if (!scoreSongs(project, content).some(s => s.key === songKey)) throw Error('来源固定修订没有这首歌曲。')
  return { project_id: project.project_id, revision_id: project.revision_id, song_key: songKey }
}

/** Files in a fixed character revision covered by server-persisted reference_reviews with matching ContentRef and valid basis_file_id. */
export function approvedCharacterReferenceIds(project: ProjectOpen, content: ProjectContent | null): Set<string> {
  const approved = new Set<string>()
  if (project.manifest.category !== 'character' || !content?.character?.reference_reviews?.length) return approved
  const byID = new Map(project.manifest.files.map(f => [f.file_id, f]))
  for (const rev of content.character.reference_reviews) {
    if (!byID.has(rev.basis_file_id)) continue
    for (const entry of rev.files) {
      const actual = byID.get(entry.file_id)
      if (!actual) continue
      const c = actual.content_ref, e = entry.content_ref
      if (c.store_id === e.store_id && c.artifact_id === e.artifact_id && c.version_id === e.version_id) {
        approved.add(entry.file_id)
      }
    }
  }
  return approved
}

/** Displayable image reference candidates from a fixed character revision, tagged with real approval status. */
export function characterCandidateReferences(project: ProjectOpen, content: ProjectContent | null): CharacterCandidateReference[] {
  if (project.manifest.category !== 'character') return []
  const approved = approvedCharacterReferenceIds(project, content)
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const out: CharacterCandidateReference[] = []
  const seen = new Set<string>()
  const add = (id: string | null | undefined, label: string, group: string) => {
    if (!id || seen.has(id)) return
    const file = files.get(id)
    if (!file || !imageExt.test(file.path)) return
    seen.add(id)
    out.push({ file_id: id, label, group, approved: approved.has(id) })
  }
  const ch = content?.character
  if (ch) {
    add(ch.portrait_file_id, '半身照', '基础定妆')
    add(ch.sheet_file_id, '角色设定图', '基础定妆')
    for (const g of ch.reference_groups || []) {
      for (const img of g.images) add(img.file_id, `${img.key} · ${img.label}`, g.title)
    }
    for (const ext of ch.extensions || []) {
      add(ext.image_file_id, `${ext.title} · 主图`, '扩展')
      for (const id of ext.result_file_ids) {
        const metaLabel = ext.result_meta?.[id]?.label
        add(id, metaLabel ? `${ext.title} · ${metaLabel}` : `${ext.title} · 结果图`, '扩展')
      }
    }
  }
  for (const f of project.manifest.files) {
    if (!seen.has(f.file_id) && imageExt.test(f.path)) {
      add(f.file_id, f.path.split('/').pop() || f.path, '项目图片')
    }
  }
  return out
}

export function fixedCharacterSource(project: ProjectOpen, _content: ProjectContent | null, referenceFileIds: string[]): DramaCharacterSource {
  if (project.manifest.category !== 'character') throw Error('来源不是角色设计项目。')
  if (!referenceFileIds.length || referenceFileIds.length > 64 || new Set(referenceFileIds).size !== referenceFileIds.length) {
    throw Error('请选择至少一张不重复的参考图。')
  }
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  for (const id of referenceFileIds) {
    const file = files.get(id)
    if (!file) throw Error('所选参考图不在该固定修订中。')
    if (!imageExt.test(file.path)) throw Error('所选文件不是图片参考，无法用于角色关联。')
  }
  return { project_id: project.project_id, revision_id: project.revision_id, reference_file_ids: [...referenceFileIds] }
}
