import { parseImageContent, type ImageContent } from './image-content.ts'
import { coverPosition, type CoverPosition } from './cover-position.ts'
import { parseMusicProduction, type MusicProduction, type MusicGroup } from './music-production.ts'
export type Category = 'script' | 'image' | 'character' | 'music' | 'video' | 'ai_short_drama' | 'creative_video'
export interface ContentRef { store_id: string; artifact_id: string; version_id: string }
export type SourceWork = { project_id:string; revision_id:string; object:string }
export type MusicUse =
  | { kind: 'score'; revision_id: string; key: string; song_key: string; name: string; episodes?: string[] }
  | ({ revision_id: string; file_id: string; content_ref: ContentRef } & (
      | { kind: 'brief' }
      | { kind: 'edit'; key: string; number: number }
      | { kind: 'package'; key: string; number: number; variant_key: string; state: string }
    ))
export interface ProjectItem { music_uses?: MusicUse[]; source_work?:SourceWork; production_format?: string; project_id: string; head_revision_id: string; name: string; category: string; updated_at?: string; can_write?: boolean; can_delete?: boolean; lifecycle_version?: number }
export interface ProjectFile { file_id: string; path: string; role?: string; content_ref: ContentRef }
export interface ProjectOpen {
  latest_video_run_id?: string
  production_phase?: string
  access_sources?: {kind:'ownership'|'direct'|'group'; role:'owner'|'editor'|'reader'; name?:string}[]
  project_id: string; revision_id: string; head_revision_id?: string; parent_revision_id?: string; created_at?: string; can_write?: boolean; can_delete?: boolean; lifecycle_version?: number
  manifest: { extensions?:Record<string,unknown>; project_id?: string; name: string; category: string; entry_document_id?: string; selections?: { purpose: string; file_ids: string[] }[]; files: ProjectFile[]; domain_documents: { document_type: string; file_id: string }[]; run_refs?: RunRef[]; asset_refs?: AssetRef[] }
}
export interface RunRef { service_id: string; run_id: string }
export interface AssetRef { target?:string; asset_id: string; asset_version_id: string; purpose: string }
export interface CharacterReferenceGroup { key: string; title: string; images: { key: string; label: string; file_id: string }[] }
export interface Field { label: string; value: string | null }
export interface ResultMeta { label?: string; prompt?: string }
export interface Detail {
  result_meta?: Record<string, ResultMeta>
  production?: MusicProduction
  key: string; title: string; overview: string | null; fields: Field[]; image_file_id: string | null
  reference_file_ids: string[]; result_file_ids: string[]; file_ids: string[]
  prompt: string | null; lyrics: string | null; duration_seconds: number | null
  /** MV 演员（仅 `music.mvs[]`）；中央契约 `castMember`。 */
  cast?: CastMember[]
}
export interface CastMember { key: string; name: string; role: 'lead' | 'support' | 'cameo'; character_source: DramaCharacterSource | null }
export interface Cast {
  key: string; name: string; role: 'lead' | 'support'; portrait_file_id: string | null
  project_id: string | null; revision_id: string | null
}
export interface DramaReview { state: 'unreviewed' | 'in_review' | 'approved' | 'rejected'; record_file_id: string | null }
export interface DefinitionRef { file_id: string; anchor?: string }
export interface DramaState { key: string; name: string; definition_refs: DefinitionRef[]; marks: { key: string; kind: string; part: string; side: string; description: string; reference_refs: DefinitionRef[] }[] }
export interface DramaSegment { key: string; order: number; label: string }
export interface DramaVersion {
  key: string; label: string; basis_revision_id: string; parent_version_key: string | null; change_note: string
  file_refs: { file_id: string; content_ref: ContentRef; purpose: string }[]; generation_record_file_ids: string[]; review: DramaReview
  state_key?: string; purpose?: string; segment_key?: string | null
  spatial_record_file_id?: string | null; lighting_record_file_id?: string | null; change_record_file_id?: string | null; composition_file_id?: string | null
}
export interface DramaSelection { purpose: string; version_key: string; state_key?: string; segment_key?: string | null }
export interface DramaSetupCast {
  character_key: string
  wardrobe_key: string | null
  wardrobe_state_key: string | null
  stand_in: string | null
  mark_note: string | null
}
export interface DramaLocationSetup {
  key: string
  label: string
  state_key: string
  scene_refs: { episode_key: string; scene_key: string }[]
  cast: DramaSetupCast[]
  camera_keys: string[]
  primary_camera_key: string | null
  set_package_id: string | null
  poster_file_id: string | null
  review: DramaReview
}
export interface DramaCharacterSource { project_id: string; revision_id: string; reference_file_ids: string[] }
export interface CharacterReferenceReviewFile { file_id: string; content_ref: ContentRef; sha256: string }
export interface CharacterReferenceReview { key: string; approved_by: string; approved_at: string; basis_file_id: string; files: CharacterReferenceReviewFile[] }
export interface CharacterImportSourceFile { source_file_id: string; source_sha256: string; target_file_id: string; target_content_ref: ContentRef }
export interface CharacterImportSource { key: string; source_project_id: string; source_revision_id: string; source_character_key: string; imported_at: string; imported_by: string; files: CharacterImportSourceFile[] }
export interface DramaGlobal {
  music_source?: { project_id: string; revision_id: string; song_key: string } | null
  character_source?: DramaCharacterSource | null
  key: string; kind: 'script' | 'character' | 'wardrobe' | 'prop' | 'location' | 'sound' | 'music'; name: string
  states: DramaState[]; versions: DramaVersion[]; selected_versions: DramaSelection[]; setups: DramaLocationSetup[]
  description: string | null; file_ids: string[]; reference_file_ids: string[]; review: DramaReview
  asset_id: string | null; asset_version_id: string | null
  definition_refs: DefinitionRef[]; definition_review: DramaReview; input_global_keys: string[]; generation_record_file_ids: string[]
}
export interface DramaUsage { human?: true; replaces_global_key?: string; state_key: string | null; version_key: string | null; segment: DramaSegment | null; setup_key: string | null; camera_key: string | null; key: string; global_key: string; target: { episode_key: string; scene_key?: string; shot_key?: string }; description: string | null }
export interface DramaDeliverable { versions: DramaVersion[]; selected_version_key: string | null; delivery_record_file_ids: string[]; key: string; title: string; episode_key: string | null; description: string | null; file_ids: string[]; review: DramaReview }
export interface WorldRegistration {
  commit_id: string; source_project_id: string; source_revision_id: string; file_ids: string[]
  name: string; asset_type: string; subjects: string[]; relation: 'produced_in' | 'curated_in'
  asset_id?: string; expected_asset_version_id?: string; review_file_id?: string; depends_on?: AssetRef[]
}
export interface WorldResult {
  asset_id: string; asset_version_id: string; manifest_ref: ContentRef
  manifest: {
    schema_version: 1; kind: 'asset-version'; asset_id: string; name: string; asset_type: string; subjects: string[]
    files: (ProjectFile & { role: string })[]; depends_on: AssetRef[]
    source: { project_id: string; project_revision_id: string; relation: 'produced_in' | 'curated_in'; review_file_id?: string }
    extensions?: Record<string, unknown>
  }
}
export type WorldRegistrationStatus =
  | { request_sha256: string; state: 'preparing' }
  | { request_sha256: string; state: 'committed'; result: WorldResult }
  | { request_sha256: string; state: 'conflict'; error_code: 'REVISION_CONFLICT'; current_asset_version_id: string }
  | { request_sha256: string; state: 'failed'; error_code: 'INVALID_ARGUMENT' | 'NOT_FOUND' | 'PERMISSION_DENIED' | 'CONTENT_NOT_READY' }
export interface DramaWorldCandidate {
  key: string; name: string; source: { kind: 'global' | 'deliverable'; key: string }; description: string | null
  publication_record_file_id: string | null; review: DramaReview; registration_request: WorldRegistration | null; registration_status: WorldRegistrationStatus | null
}
export interface DramaShot {
  segments: DramaSegment[]; versions: DramaVersion[]; selected_versions: DramaSelection[]
  key: string; title: string; overview: string | null; script_anchor: string | null; duration_seconds: number | null
  image_file_id: string | null; reference_file_ids: string[]; result_file_ids: string[]; selected_result_file_id: string | null
  continuity_keys: string[]; run_ref: RunRef | null; review: DramaReview
  definition_refs: DefinitionRef[]; generation_record_file_ids: string[]
}
export interface DramaScene { key: string; title: string; overview: string | null; definition_refs: DefinitionRef[]; shots: DramaShot[] }
export interface DramaEpisode { key: string; title: string; overview: string | null; script_key: string | null; script_file_id: string | null; output_file_id: string | null; edit_file_id: string | null; scenes: DramaScene[] }
export interface DramaContinuity { key: string; name: string; kind: 'character' | 'wardrobe' | 'location' | 'prop' | 'voice' | 'general'; description: string | null; reference_file_ids: string[]; definition_refs: DefinitionRef[]; global_keys: string[]; asset_id: string | null; asset_version_id: string | null }
export type CreativeMusicSource =
  | { kind: 'project_file'; project_id: string; revision_id: string; file_id: string; content_ref: ContentRef; selection_purpose?: string }
  | { kind: 'world_asset'; asset_id: string; asset_version_id: string; file_id: string }
export const creativeDirections = {
  promo: '宣传片', advertisement: '广告', brand_film: '品牌片', music_video: '音乐驱动视频',
  dance: '舞蹈', talk: '解说口播',
} as const
export type CreativeDirection = keyof typeof creativeDirections
export function defaultCreativeDirection(form: unknown): CreativeDirection {
  if (form === 'mv') return 'music_video'
  if (form === 'ad') return 'advertisement'
  if (form === 'dance' || form === 'talk') return form
  return 'promo'
}
export function briefLabels(form: unknown) {
  switch (form) {
    case 'dance': return { goal: '动作与节拍要求', action: '期望观众反应' }
    case 'talk': return { goal: '讲述目标', action: '期望观众反应' }
    case 'mv': return { goal: '画面与节奏要求', action: '期望观众反应' }
    default: return { goal: '传播目标', action: '期望行动' }
  }
}
export interface CreativeVideoContent {
  direction: CreativeDirection
  brief: { key: string; file_id: string | null; goal: string; client: string | null; audience: string | null; message: string | null; action: string | null }
  music_source: CreativeMusicSource | null
  rights: { key: string; subject_kind: string; subject_key: string; status: string; evidence_file_id: string | null }[]
  concepts: { key: string; file_id: string | null; status: string }[]; selected_concept_key: string | null
  sequences: { key: string; label: string | null; shot_keys: string[] }[]
  shots: { key: string; planned_frames: number; script_file_id: string | null; storyboard_file_id: string | null; take_keys: string[] }[]
  takes: { key: string; shot_key: string; file_id: string | null; status: string }[]
  edits: { key: string; parent_key: string | null; project_file_id: string | null; music_source: CreativeMusicSource | null; state: string | null; items: { take_key: string; timeline_in_frame: number; source_in_frame: number; source_out_frame: number }[] }[]
  delivery_variants: { key: string; edit_key: string | null; channel: string; territory: string; width: number; height: number; target_frames: number; language: string }[]
  reviews: { key: string; target_kind: string; target_key: string; kind: string; state: string; record_file_id: string | null }[]
  packages: { key: string; variant_key: string; edit_key: string; media_file_id: string; state: string; review_keys: string[] }[]
}
export interface ProjectContent {
  schema_version: 1; kind: 'project-content'; category: Category; overview: string | null; cover_file_id: string | null
  cover_position?: CoverPosition; cover_placeholder?: boolean
  image?: ImageContent
  character?: { name: string | null; portrait_file_id: string | null; portrait_prompt: string | null; sheet_file_id: string | null; sheet_prompt: string | null; fields: Field[]; extensions: Detail[]; reference_groups?: CharacterReferenceGroup[]; reference_reviews?: CharacterReferenceReview[]; import_sources?: CharacterImportSource[] }
  music?: { artist: string | null; name: string | null; voice: { name: string | null; description: string | null; recordings: Detail[]; models: Detail[] }; songs: Detail[]; mvs: Detail[] }
  video?: { duration_seconds: number | null; aspect: string | null; output_file_id: string | null; outputs?: Detail[]; storyboards: Detail[]; cast: Cast[] }
  ai_short_drama?: { script_file_id: string | null; aspect: string | null; globals: DramaGlobal[]; usages: DramaUsage[]; deliverables: DramaDeliverable[]; world_candidates: DramaWorldCandidate[]; continuity: DramaContinuity[]; episodes: DramaEpisode[] }
  creative_video?: CreativeVideoContent
}

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

/** Empty business views keep creation controls reachable; they are never persisted as a document. */
export function projectContentView(project: ProjectOpen | null, content: ProjectContent | null): ProjectContent | null {
  if (content || !project) return content
  const category = project.manifest.category
  if (!['image', 'character', 'music', 'video', 'ai_short_drama'].includes(category)) return null
  return parseProjectContent(JSON.stringify({ schema_version: 1, kind: 'project-content', category, [category]: category === 'ai_short_drama' ? { episodes: [] } : {} }), project)
}

/** Reads the central project-content document; never infers content from MD or filenames. */
export function parseProjectContent(raw: string, project: ProjectOpen): ProjectContent {
  const invalid = (): never => { throw new Error('项目业务内容格式不正确，暂时无法展示。') }
  const object = (value: unknown): Record<string, unknown> => value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : invalid()
  const text = (value: unknown): string | null => value == null ? null : typeof value === 'string' ? value : invalid()
  const required = (value: unknown): string => text(value)?.trim() ? text(value)! : invalid()
  const number = (value: unknown): number | null => value == null ? null : typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : invalid()
  const array = <T>(value: unknown, parse: (item: unknown) => T): T[] => value == null ? [] : Array.isArray(value) && value.length <= 1000 ? value.map(parse) : invalid()
  const files = new Set(project.manifest.files.map(f => f.file_id))
  const reference = (value: unknown): string | null => {
    const id = text(value)
    if (id !== null && (!uuid.test(id) || !files.has(id))) throw new Error('业务内容引用的文件不在当前项目修订中。')
    return id
  }
  const references = (value: unknown) => array(value, item => reference(item) || invalid())
  const fields = (value: unknown): Field[] => array(value, item => { const f = object(item); return { label: required(f.label), value: text(f.value) } })
  const unique = <T extends { key: string }>(items: T[]): T[] => new Set(items.map(i => i.key)).size === items.length ? items : invalid()
  // castList：≤ 100，元素 castMember（additionalProperties: false），同一单元内 key 唯一；character_source 复用 characterSource。
  const castMembers = (value: unknown): CastMember[] => {
    if (!Array.isArray(value) || value.length > 100) invalid()
    return unique((value as unknown[]).map(item => {
      const c = recordObject(item, ['key', 'name', 'role', 'character_source'])
      const k = required(c.key)
      if (!/^[a-zA-Z0-9_-]+$/.test(k) || k.length > 128) invalid()
      if (c.role !== 'lead' && c.role !== 'support' && c.role !== 'cameo') invalid()
      let source: DramaCharacterSource | null = null
      if (c.character_source != null) {
        const s = recordObject(c.character_source, ['project_id', 'revision_id', 'reference_file_ids'])
        if (!Array.isArray(s.reference_file_ids) || s.reference_file_ids.length < 1 || s.reference_file_ids.length > 64) invalid()
        source = { project_id: recordID(s.project_id), revision_id: recordID(s.revision_id), reference_file_ids: distinct((s.reference_file_ids as unknown[]).map(id => recordID(id))) }
      }
      return { key: k, name: required(c.name), role: c.role as CastMember['role'], character_source: source }
    }))
  }
  const details = (value: unknown, musicGroup?: MusicGroup, characterExtension = false): Detail[] => unique(array(value, item => {
    const d = object(item), key = required(d.key)
    if (!/^[a-zA-Z0-9_-]+$/.test(key)) invalid()
    const resultFiles = references(d.result_file_ids)
    const resultMeta: Record<string, ResultMeta> = {}
    if (characterExtension && d.result_meta != null) {
      const meta = object(d.result_meta)
      for (const id of resultFiles) {
        if (meta[id] == null) continue
        const entry = object(meta[id]), label = text(entry.label), prompt = text(entry.prompt)
        if (label !== null && [...label].length > 40) invalid()
        resultMeta[id] = { ...(label != null ? { label } : {}), ...(prompt != null ? { prompt } : {}) }
      }
    }
    return { key, title: required(d.title), overview: text(d.overview), fields: fields(d.fields), image_file_id: reference(d.image_file_id), reference_file_ids: references(d.reference_file_ids), result_file_ids: resultFiles, ...(characterExtension ? { result_meta: resultMeta } : {}), file_ids: references(d.file_ids), prompt: text(d.prompt), lyrics: text(d.lyrics), duration_seconds: number(d.duration_seconds), ...(musicGroup && d.production !== undefined ? { production: parseMusicProduction(d.production, project, musicGroup) } : {}), ...(musicGroup === 'mvs' && d.cast != null ? { cast: castMembers(d.cast) } : {}) }
  }))
  let json: unknown
  try { json = JSON.parse(raw) } catch { return invalid() }
  const d = object(json)
  if (d.schema_version !== 1 || d.kind !== 'project-content' || !['image', 'character', 'music', 'video', 'ai_short_drama', 'creative_video'].includes(String(d.category)) || d.category !== project.manifest.category) invalid()
  const category = d.category as Category
  if (['image', 'character', 'music', 'video', 'ai_short_drama', 'creative_video'].some(key => key !== category && d[key] != null)) invalid()
  const result: ProjectContent = { schema_version: 1, kind: 'project-content', category, overview: text(d.overview), cover_file_id: reference(d.cover_file_id) }
  if (d.cover_position != null) result.cover_position = coverPosition(d.cover_position)
  if (d.cover_placeholder !== undefined && typeof d.cover_placeholder !== 'boolean') invalid()
  result.cover_placeholder = d.cover_placeholder === true
  if (result.cover_placeholder && result.cover_file_id) invalid()
  const body = object(d[category])
  if (category === 'image') result.image = parseImageContent(body, project)
  const referenceGroups = (value: unknown): CharacterReferenceGroup[] => unique(array(value, item => {
    const group = object(item), key = required(group.key)
    if (!/^[a-zA-Z0-9_-]+$/.test(key)) invalid()
    if (!Array.isArray(group.images) || group.images.length > 32) invalid()
    return { key, title: required(group.title), images: unique(array(group.images, item => {
      const image = object(item), key = required(image.key)
      if (!/^[a-zA-Z0-9_-]+$/.test(key)) invalid()
      return { key, label: required(image.label), file_id: reference(image.file_id) || invalid() }
    })) }
  }))
  if (body.reference_groups !== undefined && !Array.isArray(body.reference_groups)) invalid()
  const parseReferenceReviews = (value: unknown): CharacterReferenceReview[] => {
    if (value === undefined) return []
    if (!Array.isArray(value) || value.length > 1000) invalid()
    return unique((value as unknown[]).map(item => {
      const r = recordObject(item, ['key', 'approved_by', 'approved_at', 'basis_file_id', 'files'])
      const k = required(r.key)
      if (!/^[a-zA-Z0-9_-]+$/.test(k)) invalid()
      if (typeof r.approved_at !== 'string' || !Number.isFinite(Date.parse(r.approved_at))) invalid()
      if (!Array.isArray(r.files) || r.files.length < 1 || r.files.length > 64) invalid()
      const entries = (r.files as unknown[]).map(entry => {
        const f = recordObject(entry, ['file_id', 'content_ref', 'sha256'])
        if (typeof f.sha256 !== 'string' || !/^[0-9a-f]{64}$/.test(f.sha256)) invalid()
        return { file_id: recordID(f.file_id), content_ref: recordContentRef(f.content_ref), sha256: f.sha256 as string }
      })
      distinct(entries.map(e => e.file_id))
      return { key: k, approved_by: recordID(r.approved_by), approved_at: r.approved_at as string, basis_file_id: reference(r.basis_file_id) || invalid(), files: entries }
    }))
  }
  const parseImportSources = (value: unknown): CharacterImportSource[] => {
    if (value === undefined) return []
    if (!Array.isArray(value) || value.length > 1000) invalid()
    return unique((value as unknown[]).map(item => {
      const r = recordObject(item, ['key', 'source_project_id', 'source_revision_id', 'source_character_key', 'imported_at', 'imported_by', 'files'])
      const k = required(r.key), srcCharKey = required(r.source_character_key)
      if (!/^[a-zA-Z0-9_-]+$/.test(k) || !/^[a-zA-Z0-9_-]+$/.test(srcCharKey)) invalid()
      if (typeof r.imported_at !== 'string' || !Number.isFinite(Date.parse(r.imported_at))) invalid()
      if (!Array.isArray(r.files) || r.files.length < 1 || r.files.length > 64) invalid()
      const entries = (r.files as unknown[]).map(entry => {
        const f = recordObject(entry, ['source_file_id', 'source_sha256', 'target_file_id', 'target_content_ref'])
        if (typeof f.source_sha256 !== 'string' || !/^[0-9a-f]{64}$/.test(f.source_sha256)) invalid()
        const target_file_id = reference(f.target_file_id) || invalid()
        const target_content_ref = recordContentRef(f.target_content_ref)
        const actual = project.manifest.files.find(mf => mf.file_id === target_file_id)!.content_ref
        if (actual.store_id !== target_content_ref.store_id || actual.artifact_id !== target_content_ref.artifact_id || actual.version_id !== target_content_ref.version_id) invalid()
        return { source_file_id: recordID(f.source_file_id), source_sha256: f.source_sha256 as string, target_file_id, target_content_ref }
      })
      return {
        key: k,
        source_project_id: recordID(r.source_project_id),
        source_revision_id: recordID(r.source_revision_id),
        source_character_key: srcCharKey,
        imported_at: r.imported_at as string,
        imported_by: recordID(r.imported_by),
        files: entries,
      }
    }))
  }
  if (category === 'character') result.character = {
    name: text(body.name), portrait_file_id: reference(body.portrait_file_id), portrait_prompt: text(body.portrait_prompt),
    sheet_file_id: reference(body.sheet_file_id), sheet_prompt: text(body.sheet_prompt),
    fields: fields(body.fields), extensions: details(body.extensions, undefined, true),
    reference_groups: referenceGroups(body.reference_groups),
    reference_reviews: parseReferenceReviews(body.reference_reviews),
    import_sources: parseImportSources(body.import_sources),
  }
  if (category === 'music') {
    const voice = body.voice == null ? {} : object(body.voice)
    result.music = { artist: text(body.artist), name: text(body.name), voice: { name: text(voice.name), description: text(voice.description), recordings: details(voice.recordings), models: details(voice.models, 'voice') }, songs: details(body.songs, 'songs'), mvs: details(body.mvs, 'mvs') }
  }
  if (category === 'video') result.video = {
    duration_seconds: number(body.duration_seconds), aspect: text(body.aspect), output_file_id: reference(body.output_file_id), outputs: details(body.outputs), storyboards: details(body.storyboards),
    cast: unique(array(body.cast, item => {
      const c = object(item), projectID = text(c.project_id), revisionID = text(c.revision_id)
      if (c.role !== 'lead' && c.role !== 'support') invalid()
      if ((projectID === null) !== (revisionID === null) || (projectID && (!uuid.test(projectID) || !uuid.test(revisionID!)))) invalid()
      return { key: required(c.key), name: required(c.name), role: c.role as Cast['role'], portrait_file_id: reference(c.portrait_file_id), project_id: projectID, revision_id: revisionID }
    }))
  }
  if (category === 'creative_video') {
    const b = object(body.brief)
    const keys = (value: unknown) => array(value, item => required(item))
    const musicSourceOf = (value: unknown): CreativeMusicSource | null => {
      const source = value == null ? null : object(value)
      if (!source) return null
      if (source.kind === 'project_file') {
      const ids = [source.project_id, source.revision_id, source.file_id]
      const r = object(source.content_ref)
      if (!ids.every(x => typeof x === 'string' && uuid.test(x)) || ![r.store_id, r.artifact_id, r.version_id].every(x => typeof x === 'string' && uuid.test(x))) invalid()
      if (source.selection_purpose !== undefined && (typeof source.selection_purpose !== 'string' || !source.selection_purpose.trim() || source.selection_purpose.length > 256)) invalid()
      return { kind: 'project_file', project_id: ids[0] as string, revision_id: ids[1] as string, file_id: ids[2] as string, content_ref: { store_id: r.store_id as string, artifact_id: r.artifact_id as string, version_id: r.version_id as string }, ...(source.selection_purpose ? { selection_purpose: source.selection_purpose as string } : {}) }
      }
      if (source.kind === 'world_asset') {
      if (![source.asset_id, source.asset_version_id, source.file_id].every(x => typeof x === 'string' && uuid.test(x))) invalid()
      return { kind: 'world_asset', asset_id: source.asset_id as string, asset_version_id: source.asset_version_id as string, file_id: source.file_id as string }
      }
      return invalid()
    }
    if (typeof body.direction !== 'string' || !Object.hasOwn(creativeDirections, body.direction)) invalid()
    result.creative_video = {
      direction: body.direction as CreativeVideoContent['direction'],
      brief: { key: required(b.key), file_id: reference(b.file_id), goal: required(b.goal), client: text(b.client), audience: text(b.audience), message: text(b.message), action: text(b.action) },
      music_source: musicSourceOf(body.music_source),
      rights: array(body.rights, item => { const v = object(item); return { key: required(v.key), subject_kind: required(v.subject_kind), subject_key: required(v.subject_key), status: required(v.status), evidence_file_id: reference(v.evidence_file_id) } }),
      concepts: array(body.concepts, item => { const v = object(item); return { key: required(v.key), file_id: reference(v.file_id), status: required(v.status) } }),
      selected_concept_key: text(body.selected_concept_key),
      sequences: array(body.sequences, item => { const v = object(item); return { key: required(v.key), label: text(v.label), shot_keys: keys(v.shot_keys) } }),
      shots: array(body.shots, item => { const v = object(item); return { key: required(v.key), planned_frames: number(v.planned_frames) || 0, script_file_id: reference(v.script_file_id), storyboard_file_id: reference(v.storyboard_file_id), take_keys: keys(v.take_keys) } }),
      takes: array(body.takes, item => { const v = object(item); return { key: required(v.key), shot_key: required(v.shot_key), file_id: reference(v.file_id), status: required(v.status) } }),
      edits: array(body.edits, item => { const v = object(item); return { key: required(v.key), parent_key: text(v.parent_key), project_file_id: reference(v.project_file_id), music_source: musicSourceOf(v.music_source), state: text(v.state), items: array(v.items, entry => { const e = object(entry); return { take_key: required(e.take_key), timeline_in_frame: number(e.timeline_in_frame) || 0, source_in_frame: number(e.source_in_frame) || 0, source_out_frame: number(e.source_out_frame) || 0 } }) } }),
      delivery_variants: array(body.delivery_variants, item => { const v = object(item); return { key: required(v.key), edit_key: text(v.edit_key), channel: required(v.channel), territory: required(v.territory), width: number(v.width) || 0, height: number(v.height) || 0, target_frames: number(v.target_frames) || 0, language: required(v.language) } }),
      reviews: array(body.reviews, item => { const v = object(item); return { key: required(v.key), target_kind: required(v.target_kind), target_key: required(v.target_key), kind: required(v.kind), state: required(v.state), record_file_id: reference(v.record_file_id) } }),
      packages: array(body.packages, item => { const v = object(item); return { key: required(v.key), variant_key: required(v.variant_key), edit_key: required(v.edit_key), media_file_id: reference(v.media_file_id) || invalid(), state: required(v.state), review_keys: keys(v.review_keys) } }),
    }
  }
  if (category === 'ai_short_drama') {
    const key = (value: unknown) => { const k = required(value); if (!/^[a-zA-Z0-9_-]+$/.test(k)) invalid(); return k }
    const keys = (value: unknown) => unique(array(value, item => ({ key: key(item) }))).map(item => item.key)
    // New collections are optional, but explicit null is not an empty collection.
    const collection = <T>(value: unknown, parse: (item: unknown) => T, limit = 1000): T[] => value === undefined ? [] : Array.isArray(value) && value.length <= limit ? value.map(parse) : invalid()
    const definitions = (value: unknown): DefinitionRef[] => collection(value, item => {
      const d = object(item), file_id = reference(d.file_id) || invalid()
      return d.anchor === undefined ? { file_id } : { file_id, anchor: required(d.anchor) }
    })
    const reviewOf = (value: unknown): DramaReview => {
      if (value === undefined) return { state: 'unreviewed', record_file_id: null }
      const r = object(value)
      if (!['unreviewed', 'in_review', 'approved', 'rejected'].includes(String(r.state))) invalid()
      const record = reference(r.record_file_id)
      if (r.state === 'approved' && !record) invalid()
      return { state: r.state as DramaReview['state'], record_file_id: record }
    }
    const assetOf = (value: Record<string, unknown>) => {
      const asset_id = text(value.asset_id), asset_version_id = text(value.asset_version_id)
      if ((asset_id === null) !== (asset_version_id === null)) invalid()
      if (asset_id && (!uuid.test(asset_id) || !uuid.test(asset_version_id!) || !project.manifest.asset_refs?.some(a => a.asset_id === asset_id && a.asset_version_id === asset_version_id))) invalid()
      return { asset_id, asset_version_id }
    }
    const optionalKey = (v: unknown) => v == null ? null : key(v)
    const segmentOf = (value: unknown): DramaSegment => {
      const r = recordObject(value, ['key', 'order', 'label'])
      if (!Number.isInteger(r.order) || Number(r.order) < 1) invalid()
      return { key: key(r.key), order: Number(r.order), label: required(r.label) }
    }
    const statesOf = (value: unknown): DramaState[] => unique(collection(value, item => {
      const r = recordObject(item, ['key', 'name', 'definition_refs', 'marks'])
      if (!Array.isArray(r.definition_refs) || !Array.isArray(r.marks)) invalid()
      return { key: key(r.key), name: required(r.name), definition_refs: definitions(r.definition_refs), marks: unique(collection(r.marks, item => {
        const m = recordObject(item, ['key', 'kind', 'part', 'side', 'description', 'reference_refs'])
        return { key: key(m.key), kind: required(m.kind), part: required(m.part), side: required(m.side), description: required(m.description), reference_refs: definitions(m.reference_refs) }
      })) }
    }))
    const versionsOf = (value: unknown, kind: 'global' | 'shot' | 'deliverable'): DramaVersion[] => {
      const common = ['key', 'label', 'basis_revision_id', 'parent_version_key', 'change_note', 'file_refs', 'generation_record_file_ids', 'review']
      const extra = kind === 'global' ? ['state_key', 'spatial_record_file_id', 'lighting_record_file_id'] : kind === 'shot' ? ['purpose', 'segment_key', 'change_record_file_id', 'spatial_record_file_id', 'lighting_record_file_id'] : ['change_record_file_id', 'composition_file_id']
      const values = unique(collection(value, item => {
        const v = recordObject(item, [...common, ...extra])
        if (!Array.isArray(v.file_refs) || !v.file_refs.length || !Array.isArray(v.generation_record_file_ids) || v.review === undefined) invalid()
        const files = collection(v.file_refs, item => {
          const f = recordObject(item, ['file_id', 'content_ref', 'purpose']), file_id = reference(f.file_id) || invalid(), content_ref = recordContentRef(f.content_ref)
          const actual = project.manifest.files.find(f => f.file_id === file_id)!.content_ref
          if (actual.store_id !== content_ref.store_id || actual.artifact_id !== content_ref.artifact_id || actual.version_id !== content_ref.version_id) invalid()
          return { file_id, content_ref, purpose: key(f.purpose) }
        })
        distinct(files.map(f => f.file_id))
        const result: DramaVersion = { key: key(v.key), label: required(v.label), basis_revision_id: recordID(v.basis_revision_id), parent_version_key: optionalKey(v.parent_version_key), change_note: required(v.change_note), file_refs: files, generation_record_file_ids: references(v.generation_record_file_ids), review: reviewOf(v.review) }
        if (kind === 'global') result.state_key = key(v.state_key)
        if (kind === 'shot') {
          if (!['whitebox', 'storyboard', 'keyframe', 'segment_video', 'shot_video'].includes(String(v.purpose))) invalid()
          result.purpose = String(v.purpose); result.segment_key = optionalKey(v.segment_key)
          if ((v.purpose === 'shot_video' && result.segment_key) || (v.purpose === 'segment_video' && !result.segment_key)) invalid()
        }
        for (const name of extra.filter(k => k.endsWith('_file_id'))) {
          const id = reference(v[name])
          if ((name === 'change_record_file_id' || name === 'composition_file_id') && !id) invalid()
          ;(result as unknown as Record<string, unknown>)[name] = id
        }
        if ((result.purpose === 'whitebox' || files.some(f => f.purpose === 'whitebox')) && !result.spatial_record_file_id) invalid()
        if (files.some(f => f.purpose === 'lighting') && !result.lighting_record_file_id) invalid()
        return result
      }))
      distinct(values.map(v => JSON.stringify({ ...v, key: null, label: null, parent_version_key: null, change_note: null, review: null,
        file_refs: [...v.file_refs].sort((a, b) => a.file_id.localeCompare(b.file_id)), generation_record_file_ids: [...v.generation_record_file_ids].sort()
      })))
      const byKey = new Map(values.map(v => [v.key, v]))
      for (const v of values) {
        const seen = new Set([v.key]); let parent = v.parent_version_key
        while (parent) { if (seen.has(parent) || !byKey.has(parent)) invalid(); seen.add(parent); parent = byKey.get(parent)!.parent_version_key }
      }
      return values
    }
    const selectionsOf = (value: unknown, versions: DramaVersion[], kind: 'global' | 'shot'): DramaSelection[] => {
      const selections = collection(value, item => {
        const r = recordObject(item, ['purpose', 'version_key', kind === 'global' ? 'state_key' : 'segment_key'])
        const result: DramaSelection = { purpose: key(r.purpose), version_key: key(r.version_key) }
        const version = versions.find(v => v.key === result.version_key); if (!version) invalid()
        if (kind === 'global') { result.state_key = key(r.state_key); if (version!.state_key !== result.state_key || !version!.file_refs.some(f => f.purpose === result.purpose)) invalid() }
        else { result.segment_key = optionalKey(r.segment_key); if (version!.purpose !== result.purpose || version!.segment_key !== result.segment_key) invalid() }
        return result
      })
      distinct(selections.map(s => [s.state_key || '', s.segment_key || '', s.purpose].join('/')))
      return selections
    }
    const sameFiles = (ids: string[], other: string[]) => ids.length === other.length && new Set(ids).size === ids.length && ids.every(id => other.includes(id))
    const globals: DramaGlobal[] = unique(collection(body.globals, item => {
      const g = object(item), asset = assetOf(g), review = reviewOf(g.review), selected = references(g.file_ids)
      const definition_refs = definitions(g.definition_refs), definition_review = reviewOf(g.definition_review)
      if (!['script', 'character', 'wardrobe', 'prop', 'location', 'sound', 'music'].includes(String(g.kind))) invalid()
      let music_source: DramaGlobal['music_source'] = null
      if (g.music_source != null) {
        const s = recordObject(g.music_source, ['project_id', 'revision_id', 'song_key'])
        if (g.kind !== 'music' || !uuid.test(String(s.project_id)) || !uuid.test(String(s.revision_id))) invalid()
        music_source = { project_id: String(s.project_id), revision_id: String(s.revision_id), song_key: key(s.song_key) }
      }
      let character_source: DramaGlobal['character_source'] = null
      if (g.character_source != null) {
        const s = recordObject(g.character_source, ['project_id', 'revision_id', 'reference_file_ids'])
        if (g.kind !== 'character' || !uuid.test(String(s.project_id)) || !uuid.test(String(s.revision_id))) invalid()
        if (!Array.isArray(s.reference_file_ids) || s.reference_file_ids.length < 1 || s.reference_file_ids.length > 64) invalid()
        const refIDs = distinct((s.reference_file_ids as unknown[]).map(item => recordID(item)))
        character_source = { project_id: String(s.project_id), revision_id: String(s.revision_id), reference_file_ids: refIDs }
      }
      if (review.state === 'approved' && !selected.length && !asset.asset_id && !character_source) invalid()
      if (definition_review.state === 'approved' && !definition_refs.length) invalid()
      const states = statesOf(g.states), versions = versionsOf(g.versions, 'global'), selected_versions = selectionsOf(g.selected_versions, versions, 'global')
      if (versions.some(v => !states.some(s => s.key === v.state_key))) invalid()
      const setups: DramaLocationSetup[] = unique(collection(g.setups, item => {
        const st = recordObject(item, ['key', 'label', 'state_key', 'scene_refs', 'cast', 'camera_keys', 'primary_camera_key', 'set_package_id', 'poster_file_id', 'review'])
        if (!Array.isArray(st.cast) || !Array.isArray(st.camera_keys)) invalid()
        const state_key = key(st.state_key)
        if (!states.some(s => s.key === state_key)) invalid()
        const camera_keys = unique(collection(st.camera_keys, c => {
          const ck = required(c)
          if (!/^[A-Za-z0-9_-]{1,32}$/.test(ck)) invalid()
          return { key: ck }
        }, 64)).map(c => c.key)
        const primary_camera_key = st.primary_camera_key == null ? null : required(st.primary_camera_key)
        if (primary_camera_key && !camera_keys.includes(primary_camera_key)) invalid()
        const set_package_id = st.set_package_id == null ? null : required(st.set_package_id)
        if (set_package_id && !/^[a-z0-9][a-z0-9._-]{1,62}$/.test(set_package_id)) invalid()
        const scene_refs = collection(st.scene_refs, sr => {
          const r = recordObject(sr, ['episode_key', 'scene_key'])
          return { episode_key: key(r.episode_key), scene_key: key(r.scene_key) }
        })
        const cast: DramaSetupCast[] = collection(st.cast, c => {
          const r = recordObject(c, ['character_key', 'wardrobe_key', 'wardrobe_state_key', 'stand_in', 'mark_note'])
          const wardrobe_key = optionalKey(r.wardrobe_key), wardrobe_state_key = optionalKey(r.wardrobe_state_key)
          if (wardrobe_state_key && !wardrobe_key) invalid()
          const stand_in = text(r.stand_in)
          if (stand_in && !/^ACTOR_[A-Za-z0-9_]{1,60}$/.test(stand_in)) invalid()
          return { character_key: key(r.character_key), wardrobe_key, wardrobe_state_key, stand_in, mark_note: text(r.mark_note) }
        }, 100)
        return {
          key: key(st.key),
          label: required(st.label),
          state_key,
          scene_refs,
          cast,
          camera_keys,
          primary_camera_key,
          set_package_id,
          poster_file_id: reference(st.poster_file_id),
          review: reviewOf(st.review),
        }
      }))
      if (setups.length && g.kind !== 'location') invalid()
      return { states, versions, selected_versions, setups, music_source, character_source, key: key(g.key), kind: g.kind as DramaGlobal['kind'], name: required(g.name), description: text(g.description), file_ids: selected, reference_file_ids: references(g.reference_file_ids), review, definition_refs, definition_review, input_global_keys: keys(g.input_global_keys), generation_record_file_ids: references(g.generation_record_file_ids), ...asset }
    }))
    const globalByKey = new Map(globals.map(g => [g.key, g]))
    if (globals.some(g => g.input_global_keys.some(k => k === g.key || !globalByKey.has(k)))) invalid()
    for (const g of globals) {
      for (const setup of g.setups) {
        for (const c of setup.cast) {
          const cg = globalByKey.get(c.character_key)
          if (!cg || cg.kind !== 'character') return invalid()
          if (c.wardrobe_key) {
            const wg = globalByKey.get(c.wardrobe_key)
            if (!wg || wg.kind !== 'wardrobe') return invalid()
            if (c.wardrobe_state_key && !wg.states.some(s => s.key === c.wardrobe_state_key)) return invalid()
          }
        }
      }
    }
    const bodyContinuity = (value: unknown): DramaContinuity[] => unique(array(value, item => {
      const c = object(item), asset = assetOf(c), global_keys = keys(c.global_keys)
      if (!['character', 'wardrobe', 'location', 'prop', 'voice', 'general'].includes(String(c.kind)) || global_keys.some(k => !globalByKey.has(k))) invalid()
      return { key: key(c.key), name: required(c.name), kind: c.kind as DramaContinuity['kind'], description: text(c.description), reference_file_ids: references(c.reference_file_ids), definition_refs: definitions(c.definition_refs), global_keys, ...asset }
    }))
    const continuity = bodyContinuity(body.continuity), continuityKeys = new Set(continuity.map(c => c.key))
    if (!Array.isArray(body.episodes)) invalid()
    const episodes = unique(array(body.episodes, episode => {
      const ep = object(episode)
      if (!Array.isArray(ep.scenes)) invalid()
      const scenes = unique(array(ep.scenes, scene => {
        const sc = object(scene)
        if (!Array.isArray(sc.shots)) invalid()
        const shots = unique(array(sc.shots, shot => {
          const sh = object(shot), resultFileIDs = references(sh.result_file_ids), selected = reference(sh.selected_result_file_id)
          if (selected && !resultFileIDs.includes(selected)) invalid()
          const linkedContinuity = keys(sh.continuity_keys)
          if (linkedContinuity.some(k => !continuityKeys.has(k))) invalid()
          let run: RunRef | null = null
          if (sh.run_ref != null) {
            const r = object(sh.run_ref)
            run = { service_id: required(r.service_id), run_id: required(r.run_id) }
            if (!project.manifest.run_refs?.some(ref => ref.service_id === run!.service_id && ref.run_id === run!.run_id)) invalid()
          }
          const review = reviewOf(sh.review)
          if (review.state === 'approved' && !selected) invalid()
          const segments = unique(collection(sh.segments, segmentOf)), versions = versionsOf(sh.versions, 'shot'), selected_versions = selectionsOf(sh.selected_versions, versions, 'shot')
          distinct(segments.map(s => s.order))
          if (versions.some(v => v.segment_key && !segments.some(s => s.key === v.segment_key))) invalid()
          if (versions.length) {
            const whole = versions.filter(v => v.purpose === 'shot_video'), ids = whole.map(v => {
              const outputs = v.file_refs.filter(f => f.purpose === 'video'); if (outputs.length !== 1) invalid(); return outputs[0].file_id
            })
            const chosen = whole.find(v => v.key === selected_versions.find(s => s.purpose === 'shot_video')?.version_key)
            if (!sameFiles(resultFileIDs, ids) || selected !== (chosen?.file_refs.find(f => f.purpose === 'video')?.file_id || null) || chosen && JSON.stringify(chosen.review) !== JSON.stringify(review)) invalid()
          }
          return { segments, versions, selected_versions, key: key(sh.key), title: required(sh.title), overview: text(sh.overview), script_anchor: text(sh.script_anchor), duration_seconds: number(sh.duration_seconds), image_file_id: reference(sh.image_file_id), reference_file_ids: references(sh.reference_file_ids), result_file_ids: resultFileIDs, selected_result_file_id: selected, continuity_keys: linkedContinuity, run_ref: run, review, definition_refs: definitions(sh.definition_refs), generation_record_file_ids: references(sh.generation_record_file_ids) }
        }))
        return { key: key(sc.key), title: required(sc.title), overview: text(sc.overview), definition_refs: definitions(sc.definition_refs), shots }
      }))
      const script_key = ep.script_key == null ? null : key(ep.script_key), script_file_id = reference(ep.script_file_id)
      if (script_key) {
        const script = globalByKey.get(script_key)
        if (!script || script.kind !== 'script' || (script_file_id && !script.file_ids.includes(script_file_id))) invalid()
      }
      return { key: key(ep.key), title: required(ep.title), overview: text(ep.overview), script_key, script_file_id, output_file_id: reference(ep.output_file_id), edit_file_id: reference(ep.edit_file_id), scenes }
    }))
    const episodeByKey = new Map(episodes.map(e => [e.key, e]))
    for (const g of globals) {
      for (const setup of g.setups) {
        for (const sr of setup.scene_refs) {
          const ep = episodeByKey.get(sr.episode_key)
          if (!ep || !ep.scenes.some(s => s.key === sr.scene_key)) invalid()
        }
      }
    }
    const usages: DramaUsage[] = unique(collection(body.usages, item => {
      const u = object(item), t = object(u.target), global_key = key(u.global_key)
      if (!globalByKey.has(global_key)) invalid()
      const target: DramaUsage['target'] = { episode_key: key(t.episode_key) }
      const episode = episodeByKey.get(target.episode_key)
      if (!episode) invalid()
      if (t.scene_key !== undefined) {
        target.scene_key = key(t.scene_key)
        const scene = episode!.scenes.find(s => s.key === target.scene_key)
        if (!scene) invalid()
        if (t.shot_key !== undefined) {
          target.shot_key = key(t.shot_key)
          if (!scene!.shots.some(s => s.key === target.shot_key)) invalid()
        }
      } else if (t.shot_key !== undefined) invalid()
      const state_key = optionalKey(u.state_key), version_key = optionalKey(u.version_key), segment = u.segment == null ? null : segmentOf(u.segment), global = globalByKey.get(global_key)!
      if (state_key && !global.states.some(s => s.key === state_key)) invalid()
      if (version_key && (!state_key || !global.versions.some(v => v.key === version_key && v.state_key === state_key))) invalid()
      const setup_key = optionalKey(u.setup_key)
      const camera_key = u.camera_key == null ? null : required(u.camera_key)
      if (camera_key && (!setup_key || !/^[A-Za-z0-9_-]{1,32}$/.test(camera_key))) invalid()
      if (setup_key) {
        if (global.kind !== 'location') invalid()
        const setup = global.setups.find(s => s.key === setup_key)
        if (!setup || (state_key && setup.state_key !== state_key)) invalid()
        if (camera_key && !setup!.camera_keys.includes(camera_key)) invalid()
      }
      if (segment) {
        const actual = episode!.scenes.find(s => s.key === target.scene_key)?.shots.find(s => s.key === target.shot_key)?.segments.find(s => s.key === segment.key)
        if (!actual || actual.order !== segment.order || actual.label !== segment.label) invalid()
      }
      if (u.human !== undefined && (u.human !== true || !target.shot_key || !state_key || segment || setup_key || camera_key ||
          !['character','wardrobe'].includes(global.kind))) invalid()
      const old = u.replaces_global_key === undefined ? undefined : key(u.replaces_global_key)
      if (old && (!u.human || global.kind !== 'character' || old === global_key || globalByKey.get(old)?.kind !== 'character')) invalid()
      return { ...(old ? {replaces_global_key:old} : {}), ...(u.human === true ? {human:true as const} : {}), state_key, version_key, segment, setup_key, camera_key, key: key(u.key), global_key, target, description: text(u.description) }
    }, 10000))
    const occupied = new Set<string>(), pinned = new Set<string>()
    for (const u of usages) {
      if (!u.target.shot_key) continue
      for (const material of [u.global_key, u.replaces_global_key]) {
        if (!material) continue
        const loc = [u.target.episode_key,u.target.scene_key,u.target.shot_key,material].join('/')
        if (pinned.has(loc) || (u.human && occupied.has(loc))) invalid()
        occupied.add(loc)
        if (u.human) pinned.add(loc)
      }
    }
    const deliverables: DramaDeliverable[] = unique(collection(body.deliverables, item => {
      const d = object(item), episode_key = d.episode_key == null ? null : key(d.episode_key), file_ids = references(d.file_ids), review = reviewOf(d.review)
      if ((episode_key && !episodeByKey.has(episode_key)) || (review.state === 'approved' && !file_ids.length)) invalid()
      const versions = versionsOf(d.versions, 'deliverable'), selected_version_key = optionalKey(d.selected_version_key), delivery_record_file_ids = references(d.delivery_record_file_ids)
      if (selected_version_key) {
        const version = versions.find(v => v.key === selected_version_key)
        if (!version || !sameFiles(file_ids, version.file_refs.map(f => f.file_id)) || JSON.stringify(review) !== JSON.stringify(version.review)) invalid()
      } else if (versions.length && file_ids.length) invalid()
      return { versions, selected_version_key, delivery_record_file_ids, key: key(d.key), title: required(d.title), episode_key, description: text(d.description), file_ids, review }
    }))
    const deliveryKeys = new Set(deliverables.map(d => d.key))
    const world_candidates: DramaWorldCandidate[] = unique(collection(body.world_candidates, item => {
      const c = object(item), s = object(c.source), sourceKey = key(s.key), review = reviewOf(c.review)
      if (s.kind === 'global' ? !globalByKey.has(sourceKey) : s.kind === 'deliverable' ? !deliveryKeys.has(sourceKey) : true) invalid()
      const registration_request = c.registration_request == null ? null : parseWorldRegistration(c.registration_request)
      if (registration_request && (review.state !== 'approved' || registration_request.source_project_id !== project.project_id || (registration_request.review_file_id && registration_request.review_file_id !== review.record_file_id))) invalid()
      const publication_record_file_id = reference(c.publication_record_file_id)
      // Historical source files belong to the saved source revision, not necessarily this revision.
      if (registration_request?.source_revision_id === project.revision_id) {
        const sourceItem = s.kind === 'global' ? globalByKey.get(sourceKey)! : deliverables.find(d => d.key === sourceKey)!
        // A versioned publication is resolved from its pinned publication record by
        // the service. Do not misinterpret the current selection as the publish scope.
        if (sourceItem.versions.length) {
          if (!publication_record_file_id || !registration_request.file_ids.includes(publication_record_file_id) || registration_request.file_ids.some(id => !files.has(id))) invalid()
        } else if (registration_request.file_ids.some(id => !files.has(id) || !sourceItem.file_ids.includes(id))) invalid()
      }
      const registration_status = c.registration_status == null ? null : parseWorldRegistrationStatus(c.registration_status, registration_request)
      return { publication_record_file_id, key: key(c.key), name: required(c.name), source: { kind: s.kind as 'global' | 'deliverable', key: sourceKey }, description: text(c.description), review, registration_request, registration_status }
    }))
    result.ai_short_drama = { script_file_id: reference(body.script_file_id), aspect: text(body.aspect), globals, usages, deliverables, world_candidates, continuity, episodes }
  }
  return result
}

// Recorded responses do not prove live publication or authorization. Query World before acting.
const recordInvalid = (): never => { throw new Error('数字世界入库记录格式或来源不一致。') }
const recordObject = (value: unknown, allowed: string[]): Record<string, unknown> => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return recordInvalid()
  const result = value as Record<string, unknown>
  if (Object.keys(result).some(key => !allowed.includes(key))) recordInvalid()
  return result
}
const recordID = (value: unknown): string => typeof value === 'string' && uuid.test(value) ? value : recordInvalid()
const recordName = (value: unknown): string => typeof value === 'string' && value.length > 0 && value.length <= 256 ? value : recordInvalid()
const recordToken = (value: unknown): string => typeof value === 'string' && /^[a-z][a-z0-9_-]{0,63}$/.test(value) ? value : recordInvalid()
const recordArray = <T>(value: unknown, parse: (item: unknown) => T, limit = 10000): T[] => Array.isArray(value) && value.length <= limit ? value.map(parse) : recordInvalid()
const distinct = <T>(items: T[]): T[] => new Set(items).size === items.length ? items : recordInvalid()
const recordRelation = (value: unknown): WorldRegistration['relation'] => value === 'produced_in' || value === 'curated_in' ? value : recordInvalid()
const recordContentRef = (value: unknown): ContentRef => {
  const r = recordObject(value, ['store_id', 'artifact_id', 'version_id'])
  return { store_id: recordID(r.store_id), artifact_id: recordID(r.artifact_id), version_id: recordID(r.version_id) }
}
const recordDependencies = (value: unknown): AssetRef[] => recordArray(value, item => {
  const r = recordObject(item, ['asset_id', 'asset_version_id', 'purpose'])
  return { asset_id: recordID(r.asset_id), asset_version_id: recordID(r.asset_version_id), purpose: recordName(r.purpose) }
})

function parseWorldRegistration(value: unknown): WorldRegistration {
  const r = recordObject(value, ['commit_id', 'source_project_id', 'source_revision_id', 'file_ids', 'name', 'asset_type', 'subjects', 'relation', 'asset_id', 'expected_asset_version_id', 'review_file_id', 'depends_on'])
  const file_ids = distinct(recordArray(r.file_ids, recordID))
  if (!file_ids.length) recordInvalid()
  const result: WorldRegistration = {
    commit_id: recordID(r.commit_id), source_project_id: recordID(r.source_project_id), source_revision_id: recordID(r.source_revision_id), file_ids,
    name: recordName(r.name), asset_type: recordToken(r.asset_type), subjects: distinct(recordArray(r.subjects, recordName, 256)), relation: recordRelation(r.relation)
  }
  if ((r.asset_id === undefined) !== (r.expected_asset_version_id === undefined)) recordInvalid()
  if (r.asset_id !== undefined) {
    result.asset_id = recordID(r.asset_id)
    result.expected_asset_version_id = recordID(r.expected_asset_version_id)
  }
  if (r.review_file_id !== undefined) result.review_file_id = recordID(r.review_file_id)
  if (r.depends_on !== undefined) result.depends_on = recordDependencies(r.depends_on)
  return result
}

function parseWorldRegistrationStatus(value: unknown, request: WorldRegistration | null): WorldRegistrationStatus {
  if (!request) return recordInvalid()
  const r = recordObject(value, ['request_sha256', 'state', 'result', 'error_code', 'current_asset_version_id'])
  const request_sha256 = typeof r.request_sha256 === 'string' && /^[0-9a-f]{64}$/.test(r.request_sha256) ? r.request_sha256 : recordInvalid()
  if (r.state === 'preparing') {
    recordObject(value, ['request_sha256', 'state'])
    return { state: 'preparing', request_sha256 }
  }
  if (r.state === 'failed') {
    recordObject(value, ['request_sha256', 'state', 'error_code'])
    if (!['INVALID_ARGUMENT', 'NOT_FOUND', 'PERMISSION_DENIED', 'CONTENT_NOT_READY'].includes(String(r.error_code))) recordInvalid()
    return { state: 'failed', request_sha256, error_code: r.error_code as Extract<WorldRegistrationStatus, { state: 'failed' }>['error_code'] }
  }
  if (r.state === 'conflict') {
    recordObject(value, ['request_sha256', 'state', 'error_code', 'current_asset_version_id'])
    if (r.error_code !== 'REVISION_CONFLICT' || !request.asset_id) recordInvalid()
    return { state: 'conflict', request_sha256, error_code: 'REVISION_CONFLICT', current_asset_version_id: recordID(r.current_asset_version_id) }
  }
  if (r.state !== 'committed') return recordInvalid()
  recordObject(value, ['request_sha256', 'state', 'result'])
  const output = recordObject(r.result, ['asset_id', 'asset_version_id', 'manifest_ref', 'manifest'])
  const m = recordObject(output.manifest, ['schema_version', 'kind', 'asset_id', 'name', 'asset_type', 'subjects', 'files', 'source', 'depends_on', 'extensions'])
  const s = recordObject(m.source, ['project_id', 'project_revision_id', 'relation', 'review_file_id'])
  const source: WorldResult['manifest']['source'] = { project_id: recordID(s.project_id), project_revision_id: recordID(s.project_revision_id), relation: recordRelation(s.relation) }
  if (s.review_file_id !== undefined) source.review_file_id = recordID(s.review_file_id)
  const asset_id = recordID(output.asset_id), asset_version_id = recordID(output.asset_version_id)
  const files = recordArray(m.files, item => {
    const f = recordObject(item, ['file_id', 'path', 'role', 'content_ref'])
    if (typeof f.path !== 'string' || !f.path.length || f.path.length > 1024 || !/^(?!\/)(?!.*\/\/)(?!.*(?:^|\/)\.{1,2}(?:\/|$))(?!\.vf(?:\/|$))(?!.*[. ](?:\/|$))(?!.*\/$)[^\u0000-\u001f\u007f\\<>:"|?*]+$/.test(f.path)) recordInvalid()
    return { file_id: recordID(f.file_id), path: f.path as string, role: recordToken(f.role), content_ref: recordContentRef(f.content_ref) }
  })
  distinct(files.map(f => f.file_id))
  if (!files.length || m.schema_version !== 1 || m.kind !== 'asset-version' || m.asset_id !== asset_id) recordInvalid()
  if ((request.asset_id && request.asset_id !== asset_id) || source.project_id !== request.source_project_id || source.project_revision_id !== request.source_revision_id || source.relation !== request.relation || source.review_file_id !== request.review_file_id) recordInvalid()
  if (files.length !== request.file_ids.length || files.some(f => !request.file_ids.includes(f.file_id))) recordInvalid()
  const subjects = distinct(recordArray(m.subjects, recordName, 256))
  if (m.name !== request.name || m.asset_type !== request.asset_type || subjects.length !== request.subjects.length || subjects.some(s => !request.subjects.includes(s))) recordInvalid()
  const depends_on = recordDependencies(m.depends_on)
  if (request.depends_on && (depends_on.length !== request.depends_on.length || depends_on.some(d => !request.depends_on!.some(r => d.asset_id === r.asset_id && d.asset_version_id === r.asset_version_id && d.purpose === r.purpose)))) recordInvalid()
  const manifest: WorldResult['manifest'] = { schema_version: 1, kind: 'asset-version', asset_id, name: recordName(m.name), asset_type: recordToken(m.asset_type), subjects, files, source, depends_on }
  if (m.extensions !== undefined) {
    if (!m.extensions || typeof m.extensions !== 'object' || Array.isArray(m.extensions) || Object.keys(m.extensions).some(k => !/^[a-z][a-z0-9_-]*\.[a-z][a-z0-9_.-]*$/.test(k))) recordInvalid()
    manifest.extensions = m.extensions as Record<string, unknown>
  }
  return { state: 'committed', request_sha256, result: { asset_id, asset_version_id, manifest_ref: recordContentRef(output.manifest_ref), manifest } }
}
