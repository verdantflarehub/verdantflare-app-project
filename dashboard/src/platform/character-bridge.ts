import type { AppSDK, Context, Json } from './types.ts'
import { commitID, type RecoveryStorage } from './asset-import.ts'
import type { DramaCharacterSource, DramaGlobal, ProjectContent, ProjectOpen } from './project-content.ts'
import { createProjectCreator, createRequestHash, type CreateRecord } from './project-create.ts'
import {
  contentChanges,
  createProjectEditor,
  editHash,
  orderedEdit,
  verifyEditReadback,
  type EditRecord,
  type EditState,
} from './project-edit.ts'

export interface CharacterImportRequest {
  project_id: string
  expected_revision_id: string
  commit_id: string
  source_project_id: string
  source_revision_id: string
  source_character_key: string
  source_file_ids: string[]
  character_name?: string
}

export interface CharacterReviewRequest {
  project_id: string
  expected_revision_id: string
  commit_id: string
  file_ids: string[]
  basis_file_id?: string
  basis_text?: string
}

export type BridgeOpState = 'unknown' | 'preparing' | 'committed' | 'conflict' | 'failed'

export interface BridgeOpRecord<T> {
  request: T
  requestHash: string
}

export interface BridgeProjectSnapshot {
  project: ProjectOpen
  content?: ProjectContent | null
  document: (fileId: string) => Promise<{ text: string }>
  dispose?: () => void
}

export type BridgeProjectLoader = (projectId: string, revisionId?: string) => Promise<BridgeProjectSnapshot>

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const hashPattern = /^[0-9a-f]{64}$/
const keyPattern = /^[a-zA-Z0-9_-]{1,128}$/
const imageExt = /\.(png|jpe?g|webp|gif)$/i
const scopeTuple = (c: Readonly<Context>) => [c.userId, c.organizationId, c.stationId, c.installationId]
const identity = (c: Readonly<Context>) => JSON.stringify([c.userId, c.organizationId, c.stationId, c.appId, c.installationId, c.contextRevision])
function fail(message: string): never { throw new Error(message) }
const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T
const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const sameStrings = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((v, i) => v === b[i])

function sameCharacterSource(a: DramaCharacterSource | null | undefined, b: DramaCharacterSource | null | undefined): boolean {
  if (!a || !b) return false
  return a.project_id === b.project_id && a.revision_id === b.revision_id && sameStrings(a.reference_file_ids, b.reference_file_ids)
}

function writeStorageChecked(storage: RecoveryStorage, key: string, raw: string, message: string) {
  try {
    storage.setItem(key, raw)
    if (storage.getItem(key) !== raw) throw new Error()
  } catch {
    fail(message)
  }
}

function archiveAndRemoveStorage(storage: RecoveryStorage, key: string, archiveKey: string, raw: string, message: string) {
  try {
    const previous = storage.getItem(archiveKey)
    if (previous !== null && previous !== raw) throw new Error()
    storage.setItem(archiveKey, raw)
    if (storage.getItem(archiveKey) !== raw) throw new Error()
    storage.removeItem(key)
    if (storage.getItem(key) !== null) throw new Error()
  } catch {
    fail(message)
  }
}

function removeStorageChecked(storage: RecoveryStorage, key: string, message: string) {
  try {
    storage.removeItem(key)
    if (storage.getItem(key) !== null) throw new Error()
  } catch {
    fail(message)
  }
}

async function sha256JSON(ordered: unknown): Promise<string> {
  const raw = JSON.stringify(ordered).replace(/[<>&\u2028\u2029]/g, c => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'))
  return [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(raw)))].map(b => b.toString(16).padStart(2, '0')).join('')
}

/** Match Go CharacterImportRequest field order for exact commit_status hash comparison. */
export function orderedCharacterImport(req: CharacterImportRequest): CharacterImportRequest {
  if (!uuid.test(req.project_id) || !uuid.test(req.expected_revision_id) || !uuid.test(req.commit_id) ||
    !uuid.test(req.source_project_id) || !uuid.test(req.source_revision_id) ||
    req.project_id === req.source_project_id || !keyPattern.test(req.source_character_key) ||
    !Array.isArray(req.source_file_ids) || !req.source_file_ids.length || req.source_file_ids.length > 64 ||
    new Set(req.source_file_ids).size !== req.source_file_ids.length ||
    !req.source_file_ids.every(id => uuid.test(id))) {
    fail('导入身份参考请求不完整。')
  }
  const out: CharacterImportRequest = {
    project_id: req.project_id,
    expected_revision_id: req.expected_revision_id,
    commit_id: req.commit_id,
    source_project_id: req.source_project_id,
    source_revision_id: req.source_revision_id,
    source_character_key: req.source_character_key,
    source_file_ids: [...req.source_file_ids],
  }
  if (req.character_name && req.character_name.trim()) out.character_name = req.character_name.trim()
  return out
}

/** Match Go CharacterReviewRequest field order for exact commit_status hash comparison. */
export function orderedCharacterReview(req: CharacterReviewRequest): CharacterReviewRequest {
  if (!uuid.test(req.project_id) || !uuid.test(req.expected_revision_id) || !uuid.test(req.commit_id) ||
    !Array.isArray(req.file_ids) || !req.file_ids.length || req.file_ids.length > 64 ||
    new Set(req.file_ids).size !== req.file_ids.length || !req.file_ids.every(id => uuid.test(id))) {
    fail('审定记录请求不完整。')
  }
  const hasFile = !!req.basis_file_id
  const hasText = req.basis_text !== undefined && req.basis_text !== null
  if (hasFile === hasText) fail('请提供审定依据说明或依据文件。')
  if (hasFile && !uuid.test(req.basis_file_id!)) fail('审定依据文件编号无效。')
  if (hasText && !req.basis_text!.trim()) fail('请填写审定依据说明。')
  const out: CharacterReviewRequest = {
    project_id: req.project_id,
    expected_revision_id: req.expected_revision_id,
    commit_id: req.commit_id,
    file_ids: [...req.file_ids],
  }
  if (hasFile) out.basis_file_id = req.basis_file_id
  if (hasText) out.basis_text = req.basis_text
  return out
}

export async function characterImportHash(req: CharacterImportRequest): Promise<string> {
  return sha256JSON(orderedCharacterImport(req))
}

export async function characterReviewHash(req: CharacterReviewRequest): Promise<string> {
  return sha256JSON(orderedCharacterReview(req))
}

/** Collect existing image files owned by a short-drama character global (for Entry 3 bootstrap). */
export function dramaCharacterImageFiles(project: ProjectOpen, global: DramaGlobal): { file_id: string; path: string; label: string }[] {
  const byID = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const out: { file_id: string; path: string; label: string }[] = []
  const seen = new Set<string>()
  const add = (id: string, group: string) => {
    if (seen.has(id)) return
    const f = byID.get(id)
    if (!f || !imageExt.test(f.path)) return
    seen.add(id)
    const name = f.path.split('/').pop() || f.path
    out.push({ file_id: id, path: f.path, label: `${group} · ${name}` })
  }
  for (const v of global.versions) {
    for (const ref of v.file_refs) add(ref.file_id, v.label)
  }
  for (const id of global.file_ids) add(id, '已有成果')
  for (const id of global.reference_file_ids) add(id, '参考图')
  return out
}

/** Patch only the target character global's character_source in raw project-content JSON, preserving all other data. */
export function patchDramaCharacterSource(rawDocumentText: string, characterKey: string, source: DramaCharacterSource | null): string {
  const doc = JSON.parse(rawDocumentText) as Record<string, any>
  const globals = doc?.ai_short_drama?.globals
  if (!Array.isArray(globals)) fail('短剧资料正文缺少人物列表。')
  const target = globals.find((g: { key?: string; kind?: string }) => g?.key === characterKey && g?.kind === 'character')
  if (!target) fail('当前短剧修订中未找到此人物。')
  if (source === null) delete target.character_source
  else target.character_source = { project_id: source.project_id, revision_id: source.revision_id, reference_file_ids: [...source.reference_file_ids] }
  return JSON.stringify(doc)
}

export interface DramaCharacterEditExpectation {
  dramaProjectId: string
  characterKey: string
  expectedSource?: DramaCharacterSource
  expectedRevisionId?: string
  expectedCommitId?: string
  expectedHash?: string
  baseRawDoc?: string
}

/** Verify a project-scoped editor.pending() record belongs strictly to the expected drama character_source write. */
export async function verifyDramaCharacterEditPayload(record: EditRecord, expected: DramaCharacterEditExpectation): Promise<DramaCharacterSource> {
  const req = orderedEdit(record.request)
  if (req.project_id !== expected.dramaProjectId) fail('待提交编辑的目标短剧不匹配。')
  if (expected.expectedCommitId && req.commit_id !== expected.expectedCommitId) fail('待提交编辑的请求编号与当前步骤不匹配。')
  if (expected.expectedRevisionId && req.expected_revision_id !== expected.expectedRevisionId) fail('待提交编辑的短剧基线修订不匹配。')
  if (expected.expectedHash && record.requestHash !== expected.expectedHash) fail('待提交编辑的请求摘要与当前步骤不匹配。')
  if (await editHash(req) !== record.requestHash) fail('待提交编辑的正文摘要校验失败。')
  if (req.changes.set_metadata !== undefined) fail('待提交编辑包含非人物关联的项目元数据修改。')
  if (!req.changes.upsert_files || req.changes.upsert_files.length !== 1) fail('待提交编辑不包含单一短剧业务文档更新。')

  let doc: Record<string, any>
  try {
    doc = JSON.parse(req.changes.upsert_files[0].text) as Record<string, any>
  } catch {
    fail('待提交编辑的业务文档正文不是有效 JSON。')
  }
  if (!doc || doc.schema_version !== 1 || doc.kind !== 'project-content' || doc.category !== 'ai_short_drama' || !Array.isArray(doc.ai_short_drama?.globals)) {
    fail('待提交编辑的业务文档不是短剧资料正文。')
  }
  const target = doc.ai_short_drama.globals.find((g: { key?: string; kind?: string }) => g?.key === expected.characterKey && g?.kind === 'character')
  if (!target || !target.character_source || typeof target.character_source !== 'object') {
    fail('待提交编辑未包含当前人物的角色来源绑定。')
  }
  const src = target.character_source as Record<string, unknown>
  if (
    typeof src.project_id !== 'string' || !uuid.test(src.project_id) ||
    typeof src.revision_id !== 'string' || !uuid.test(src.revision_id) ||
    !Array.isArray(src.reference_file_ids) || !src.reference_file_ids.length ||
    new Set(src.reference_file_ids).size !== src.reference_file_ids.length ||
    !src.reference_file_ids.every(v => typeof v === 'string' && uuid.test(v))
  ) {
    fail('待提交编辑中的角色来源结构不完整。')
  }
  const found: DramaCharacterSource = {
    project_id: src.project_id as string,
    revision_id: src.revision_id as string,
    reference_file_ids: [...(src.reference_file_ids as string[])],
  }
  if (expected.expectedSource && !sameCharacterSource(found, expected.expectedSource)) {
    fail('待提交编辑中的角色来源目标或参考图清单不匹配。')
  }
  if (expected.baseRawDoc !== undefined) {
    const recomputed = patchDramaCharacterSource(expected.baseRawDoc, expected.characterKey, found)
    if (recomputed !== req.changes.upsert_files[0].text) {
      fail('待提交编辑包含其他人物或无关字段修改，拒绝代为提交。')
    }
  }
  return found
}

/** Verify character_review commit readback contains a review covering every requested file at its exact ContentRef. */
export function verifyCharacterReviewReadback(request: CharacterReviewRequest, project: ProjectOpen, content: ProjectContent | null | undefined): void {
  if (project.project_id !== request.project_id) fail('审定回读项目不匹配。')
  const reviews = content?.character?.reference_reviews || []
  const filesByID = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const matched = reviews.some(review => {
    if (request.basis_file_id && review.basis_file_id !== request.basis_file_id) return false
    return request.file_ids.every(fileId => {
      const manifestFile = filesByID.get(fileId)
      if (!manifestFile) return false
      const reviewed = review.files.find(f => f.file_id === fileId)
      if (!reviewed) return false
      return (
        reviewed.content_ref.store_id === manifestFile.content_ref.store_id &&
        reviewed.content_ref.artifact_id === manifestFile.content_ref.artifact_id &&
        reviewed.content_ref.version_id === manifestFile.content_ref.version_id
      )
    })
  })
  if (!matched) fail('审定回读未确认所选参考图的固定审定记录。')
}

function createBridgeOperation<T extends { project_id: string; commit_id: string }>(
  sdk: AppSDK,
  storage: RecoveryStorage,
  projectID: string,
  operation: 'character_import' | 'character_review',
  order: (req: T) => T,
  hashOf: (req: T) => Promise<string>,
) {
  const context = sdk.context.get(), initial = identity(context)
  if (context.appId !== 'project' || !uuid.test(projectID)) fail('项目地址无效。')
  const key = `project.${operation}.v1:` + JSON.stringify([...scopeTuple(context), projectID])
  let disposed = false, hidden = false, working = false, state: BridgeOpState = 'unknown'
  const controllers = new Set<AbortController>()
  function live() { if (disposed || identity(sdk.context.get()) !== initial) fail('会话已变化，原恢复记录已保留。') }
  function read(): BridgeOpRecord<T> | undefined {
    try {
      const raw = storage.getItem(key)
      if (!raw) return
      if (raw.length > 1024 * 1024 + 4096) fail('原操作恢复记录过大。')
      const rec = JSON.parse(raw) as BridgeOpRecord<T>
      if (!rec || Object.keys(rec).sort().join(',') !== 'request,requestHash' || rec.request?.project_id !== projectID || !hashPattern.test(rec.requestHash)) {
        fail('原操作记录不完整。')
      }
      order(rec.request)
      return rec
    } catch { return fail('无法读取原操作恢复记录，请保留记录。') }
  }
  let record = read()
  function dispose() { disposed = true; controllers.forEach(c => c.abort()); controllers.clear() }
  const stopContext = sdk.context.subscribe(c => { if (identity(c) !== initial) dispose() })
  const stopLifecycle = sdk.lifecycle.subscribe(event => { if (event === 'dispose') dispose(); else hidden = event === 'hidden' })

  async function exact() {
    live()
    const saved = read()
    if (!record || !saved || JSON.stringify(saved) !== JSON.stringify(record) || await hashOf(record.request) !== record.requestHash) {
      fail('恢复记录与原请求不一致，已停止操作。')
    }
    live()
    if (JSON.stringify(read()) !== JSON.stringify(record)) {
      fail('原操作恢复记录已被其他标签页修改。')
    }
    return record!
  }

  async function send(op: typeof operation | 'commit_status', body: Json) {
    live()
    if (hidden) fail('页面已隐藏，请返回后恢复原操作。')
    const controller = new AbortController()
    controllers.add(controller)
    try {
      const response = await sdk.app.request({ path: '/api/v1/project/' + op, method: 'POST', body }, { signal: controller.signal })
      live()
      if (response.status !== 200) {
        const code = response.data && typeof response.data === 'object' && !Array.isArray(response.data) ? (response.data as Record<string, unknown>).code : ''
        if (code === 'REVISION_CONFLICT') state = 'conflict'
        else if (code === 'INVALID_ARGUMENT' || code === 'CONTENT_NOT_READY' || code === 'IDEMPOTENCY_CONFLICT') state = 'failed'
        fail(
          code === 'PERMISSION_DENIED' ? '当前身份没有权限执行此操作。'
            : code === 'REVISION_CONFLICT' ? '目标项目已更新，请读取最新修订后重试。'
              : code === 'IDEMPOTENCY_CONFLICT' ? '原提交编号对应不同参数，已拒绝重复写入。'
                : '暂未确认操作结果，原请求已保留，请查询或重试恢复。',
        )
      }
      return response.data as unknown as Record<string, unknown>
    } finally { controllers.delete(controller) }
  }

  function parseRevision(value: unknown): string {
    const v = value as { project_id?: unknown; revision_id?: unknown; manifest?: { project_id?: unknown } }
    if (!v || v.project_id !== projectID || v.manifest?.project_id !== projectID || typeof v.revision_id !== 'string' || !uuid.test(v.revision_id)) {
      fail('返回结果不匹配，原请求已保留。')
    }
    return v.revision_id as string
  }

  async function begin(input: Omit<T, 'project_id' | 'commit_id'> & { commit_id?: string }) {
    live()
    if (record || read() || working || hidden) fail('请先确认原操作结果。')
    working = true
    try {
      const request = order({ ...input, project_id: projectID, commit_id: input.commit_id || commitID() } as unknown as T)
      const next: BridgeOpRecord<T> = { request, requestHash: await hashOf(request) }
      live()
      if (hidden || read()) fail('请先确认原操作结果。')
      const raw = JSON.stringify(next)
      writeStorageChecked(storage, key, raw, '无法保存恢复记录，本次未提交。')
      record = next
      state = 'unknown'
    } finally { working = false }
  }

  async function run(statusOnly: boolean): Promise<{ state: BridgeOpState; revision?: string }> {
    if (working) fail('正在确认操作结果。')
    working = true
    try {
      const original = await exact()
      const response = await send(
        statusOnly ? 'commit_status' : operation,
        (statusOnly ? { project_id: projectID, commit_id: original.request.commit_id } : original.request) as unknown as Json,
      )
      if (!statusOnly) {
        const revision = parseRevision(response)
        state = 'committed'
        return { state, revision }
      }
      if (response.request_sha256 !== original.requestHash || !['preparing', 'committed', 'conflict', 'failed'].includes(String(response.state))) {
        fail('操作状态与原请求不匹配。')
      }
      const revision = response.state === 'committed' ? parseRevision(response.result) : undefined
      state = response.state as BridgeOpState
      return { state, revision }
    } finally { working = false }
  }

  async function clearTerminal() {
    const original = await exact()
    if (working || !['committed', 'conflict', 'failed'].includes(state)) fail('操作结果尚未确认，请先恢复或查询。')
    const raw = JSON.stringify(original)
    archiveAndRemoveStorage(storage, key, key + ':' + original.request.commit_id, raw, '无法归档或清理已结束的操作记录。')
    record = undefined
    state = 'unknown'
    return original
  }

  return {
    begin,
    submit: () => run(false),
    status: () => run(true),
    clearTerminal,
    pending: () => record ? clone(record) : undefined,
    state: () => state,
    dispose: () => { dispose(); stopContext(); stopLifecycle() },
  }
}

export function createCharacterImporter(sdk: AppSDK, storage: RecoveryStorage, targetProjectID: string) {
  return createBridgeOperation<CharacterImportRequest>(sdk, storage, targetProjectID, 'character_import', orderedCharacterImport, characterImportHash)
}

export function createCharacterReviewer(sdk: AppSDK, storage: RecoveryStorage, characterProjectID: string) {
  return createBridgeOperation<CharacterReviewRequest>(sdk, storage, characterProjectID, 'character_review', orderedCharacterReview, characterReviewHash)
}

export interface CharacterBootstrapState {
  groupId?: string
  schemaVersion?: 1
  dramaProjectId: string
  dramaRevisionId: string
  dramaName?: string
  characterKey: string
  characterName: string
  sourceFileIds: string[]
  approveAndBind?: boolean
  approvalBasis?: string
  createCommitId?: string
  createEntryPath?: string
  createEntryText?: string
  createRequestHash?: string
  importCommitId?: string
  reviewCommitId?: string
  bindCommitId?: string
  bindExpectedDramaRevisionId?: string
  bindRequestHash?: string
  targetFileIds?: string[]
  createdProjectId?: string
  createdRevisionId?: string
  importedRevisionId?: string
  reviewedRevisionId?: string
  boundDramaRevisionId?: string
}

/** Persist Entry 3 multi-step recovery progress (create -> character_import -> review -> bind) per drama character. */
export function createBootstrapTracker(sdk: AppSDK, storage: RecoveryStorage, dramaProjectID: string, characterKey: string) {
  const c = sdk.context.get()
  const key = 'project.character-bootstrap.v1:' + JSON.stringify([...scopeTuple(c), dramaProjectID, characterKey])
  return {
    key,
    read(): CharacterBootstrapState | undefined {
      try {
        const raw = storage.getItem(key)
        return raw ? JSON.parse(raw) as CharacterBootstrapState : undefined
      } catch { return undefined }
    },
    save(next: CharacterBootstrapState) {
      writeStorageChecked(storage, key, JSON.stringify(next), '无法持久化建项恢复进度，请检查本机存储。')
    },
    archiveAndClear(suffix: string, snapshot: CharacterBootstrapState) {
      archiveAndRemoveStorage(storage, key, `${key}:completed:${suffix}`, JSON.stringify(snapshot), '无法归档已完成的建项恢复记录。')
    },
    clear() {
      removeStorageChecked(storage, key, '无法清理建项恢复记录。')
    },
  }
}

export type BootstrapOutcome =
  | { kind: 'imported'; projectId: string; revisionId: string }
  | { kind: 'bound'; projectId: string; revisionId: string; dramaRevisionId: string }

export interface BootstrapRunInput {
  groupId?: string
  dramaProject: ProjectOpen
  dramaName: string
  readDramaDoc: (fileId: string) => Promise<{ text: string }>
  characterName: string
  sourceFileIds: string[]
  approveAndBind: boolean
  approvalBasis?: string
  onStep?: (label: string) => void
}

function validateBootstrapState(raw: CharacterBootstrapState | undefined, dramaProjectId: string, characterKey: string): CharacterBootstrapState | undefined {
  if (!raw) return undefined
  if (
    raw.schemaVersion !== 1 ||
    raw.dramaProjectId !== dramaProjectId ||
    !uuid.test(raw.dramaRevisionId) ||
    raw.characterKey !== characterKey ||
    typeof raw.characterName !== 'string' || !raw.characterName.trim() ||
    !Array.isArray(raw.sourceFileIds) || !raw.sourceFileIds.length ||
    new Set(raw.sourceFileIds).size !== raw.sourceFileIds.length ||
    !raw.sourceFileIds.every(id => uuid.test(id)) ||
    (raw.groupId !== undefined && (typeof raw.groupId !== 'string' || !uuid.test(raw.groupId))) ||
    typeof raw.createCommitId !== 'string' || !uuid.test(raw.createCommitId) ||
    typeof raw.createEntryPath !== 'string' || !raw.createEntryPath ||
    typeof raw.createEntryText !== 'string' ||
    typeof raw.createRequestHash !== 'string' || !hashPattern.test(raw.createRequestHash) ||
    typeof raw.importCommitId !== 'string' || !uuid.test(raw.importCommitId) ||
    typeof raw.approveAndBind !== 'boolean'
  ) {
    fail('建项工作流恢复记录不完整，已停止自动续做并保留记录。')
  }
  const optionalIds: (keyof CharacterBootstrapState)[] = [
    'reviewCommitId', 'bindCommitId', 'bindExpectedDramaRevisionId',
    'createdProjectId', 'createdRevisionId', 'importedRevisionId',
    'reviewedRevisionId', 'boundDramaRevisionId',
  ]
  for (const field of optionalIds) {
    const value = raw[field]
    if (value !== undefined && (typeof value !== 'string' || !uuid.test(value))) {
      fail('建项工作流恢复记录编号损坏，已保留记录。')
    }
  }
  if (raw.bindRequestHash !== undefined && (typeof raw.bindRequestHash !== 'string' || !hashPattern.test(raw.bindRequestHash))) {
    fail('建项回写摘要损坏，已保留记录。')
  }
  if (raw.targetFileIds !== undefined && (!Array.isArray(raw.targetFileIds) || !raw.targetFileIds.length || !raw.targetFileIds.every(id => uuid.test(id)))) {
    fail('建项目标参考图列表损坏，已保留记录。')
  }
  if (raw.approveAndBind && (!raw.approvalBasis || !raw.approvalBasis.trim())) {
    fail('建项审定依据记录损坏，已保留记录。')
  }
  return clone(raw)
}

function matchesOwnedCreatePending(pending: CreateRecord, st: CharacterBootstrapState): boolean {
  return (
    pending.request.group_id === st.groupId &&
    pending.request.commit_id === st.createCommitId &&
    pending.requestHash === st.createRequestHash &&
    pending.request.category === 'character' &&
    pending.request.name === st.characterName &&
    pending.request.entry_path === st.createEntryPath &&
    pending.request.entry_text === st.createEntryText &&
    (!st.createdProjectId || !pending.result || (
      pending.result.project_id === st.createdProjectId &&
      pending.result.revision_id === st.createdRevisionId
    ))
  )
}

/**
 * Multi-step recovery controller for Entry 3 (DramaCharacterBootstrapDialog).
 * Guarantees:
 * 1. Fixed commit_ids & expected payloads persisted BEFORE calling begin().
 * 2. Durable step receipt persisted in workflow tracker BEFORE calling clearTerminal(), with recoverable cleanup.
 * 3. Strict ownership checks on user-scoped creator.pending() and project-scoped importer/reviewer/editor.pending();
 *    foreign pendings are NEVER submitted, cleared, or overwritten.
 * 4. CAS checks on workflow tracker prevent cross-tab races and duplicate writebacks.
 */
export function createCharacterBootstrapController(
  sdk: AppSDK,
  storage: RecoveryStorage,
  options: { dramaProjectId: string; characterKey: string; loadProject: BridgeProjectLoader },
) {
  const context = sdk.context.get(), initial = identity(context)
  if (context.appId !== 'project' || !uuid.test(options.dramaProjectId) || !keyPattern.test(options.characterKey)) {
    fail('短剧人物建项参数无效。')
  }
  const tracker = createBootstrapTracker(sdk, storage, options.dramaProjectId, options.characterKey)
  let disposed = false, hidden = false, working = false
  let current: CharacterBootstrapState | undefined

  function live() {
    if (disposed || identity(sdk.context.get()) !== initial) fail('会话已变化，原建项恢复记录已保留。')
  }

  function readValidated(): CharacterBootstrapState | undefined {
    live()
    return validateBootstrapState(tracker.read(), options.dramaProjectId, options.characterKey)
  }

  function persist(next: CharacterBootstrapState): CharacterBootstrapState {
    live()
    const onDisk = tracker.read()
    if (!same(onDisk, current)) fail('建项恢复记录已被其他标签页修改，请重新打开后继续。')
    tracker.save(next)
    current = clone(next)
    return clone(next)
  }

  function finishTracker(st: CharacterBootstrapState) {
    live()
    const onDisk = tracker.read()
    if (!same(onDisk, current)) fail('建项恢复记录已被其他标签页修改，请核对最新状态。')
    tracker.archiveAndClear(st.boundDramaRevisionId || st.importedRevisionId || st.createCommitId!, st)
    current = undefined
  }

  const stopContext = sdk.context.subscribe(c => { if (identity(c) !== initial) disposed = true })
  const stopLifecycle = sdk.lifecycle.subscribe(event => { if (event === 'dispose') disposed = true; else hidden = event === 'hidden' })

  function canDiscardSaved(): boolean {
    const st = readValidated()
    if (!st) return false
    if (st.createdProjectId || st.createdRevisionId || st.importedRevisionId || st.reviewedRevisionId || st.boundDramaRevisionId) return false
    const creator = createProjectCreator(sdk, storage)
    try {
      const cp = creator.pending()
      if (cp && matchesOwnedCreatePending(cp, st)) return false
      return true
    } finally { creator.dispose() }
  }

  function discardSaved(): void {
    live()
    if (working) fail('正在执行建项流程。')
    current = readValidated()
    if (!current) return
    if (!canDiscardSaved()) fail('建项已提交或存在待确认请求，不能丢弃恢复记录。')
    const onDisk = tracker.read()
    if (!same(onDisk, current)) fail('建项恢复记录已被其他标签页修改。')
    tracker.clear()
    current = undefined
  }

  async function inspectExternalConflict(): Promise<string | undefined> {
    live()
    const st = readValidated()
    if (!st || !st.createdProjectId) {
      const creator = createProjectCreator(sdk, storage)
      try {
        const cp = creator.pending()
        if (cp && (!st || !matchesOwnedCreatePending(cp, st))) {
          return '还有其他项目创建操作尚未确认，已保留原记录。请先在原建项入口确认后再从此人物建立角色设计。'
        }
      } finally { creator.dispose() }
    }
    if (st?.approveAndBind && st.reviewedRevisionId && !st.boundDramaRevisionId) {
      const editor = createProjectEditor(sdk, storage, options.dramaProjectId)
      try {
        const ep = editor.pending()
        if (ep) {
          if (!st.bindCommitId || !st.bindRequestHash || !st.bindExpectedDramaRevisionId || !st.targetFileIds) {
            return '目标短剧存在其他待确认编辑（如其他人物或项目修改），已保留原记录，未代为提交。'
          }
          try {
            await verifyDramaCharacterEditPayload(ep, {
              dramaProjectId: options.dramaProjectId,
              characterKey: options.characterKey,
              expectedSource: { project_id: st.createdProjectId!, revision_id: st.reviewedRevisionId, reference_file_ids: st.targetFileIds },
              expectedRevisionId: st.bindExpectedDramaRevisionId,
              expectedCommitId: st.bindCommitId,
              expectedHash: st.bindRequestHash,
            })
          } catch {
            return '目标短剧存在其他待确认编辑（如其他人物或项目修改），已保留原记录，未代为提交。'
          }
        }
      } finally { editor.dispose() }
    }
    return undefined
  }

  async function runBindStep(
    st: CharacterBootstrapState,
    dramaSource: { dramaProject?: ProjectOpen; readDramaDoc?: (fileId: string) => Promise<{ text: string }> },
    onStep?: (label: string) => void,
  ): Promise<BootstrapOutcome> {
    const expectedSource: DramaCharacterSource = {
      project_id: st.createdProjectId!,
      revision_id: st.reviewedRevisionId!,
      reference_file_ids: [...st.targetFileIds!],
    }
    const editor = createProjectEditor(sdk, storage, st.dramaProjectId)
    try {
      // Recoverable cleanup if receipt was already persisted before clearTerminal() / tracker clear.
      if (st.boundDramaRevisionId) {
        const ep = editor.pending()
        if (ep && st.bindCommitId && st.bindRequestHash && st.bindExpectedDramaRevisionId) {
          let owned = false
          try {
            await verifyDramaCharacterEditPayload(ep, {
              dramaProjectId: st.dramaProjectId,
              characterKey: st.characterKey,
              expectedSource,
              expectedRevisionId: st.bindExpectedDramaRevisionId,
              expectedCommitId: st.bindCommitId,
              expectedHash: st.bindRequestHash,
            })
            owned = true
          } catch {
            owned = false
          }
          if (owned) {
            onStep?.('步骤 3/3：清理已确认的回写恢复记录…')
            const statusRes = await editor.status()
            if (statusRes.state !== 'committed' || statusRes.revision !== st.boundDramaRevisionId) {
              fail('短剧回写恢复记录状态与工作流收据不一致，已保留原记录。')
            }
            await editor.clearTerminal()
          }
        }
        const outcome: BootstrapOutcome = {
          kind: 'bound',
          projectId: st.createdProjectId!,
          revisionId: st.reviewedRevisionId!,
          dramaRevisionId: st.boundDramaRevisionId,
        }
        finishTracker(st)
        return outcome
      }

      onStep?.('步骤 3/3：回写短剧人物角色来源…')
      const ep = editor.pending()
      if (ep) {
        if (!st.bindCommitId || !st.bindRequestHash || !st.bindExpectedDramaRevisionId) {
          fail('目标短剧存在其他待确认编辑（可能是其他人物或项目修改），已保留原记录，未代为提交。请先处理原编辑后再继续恢复。')
        }
        try {
          await verifyDramaCharacterEditPayload(ep, {
            dramaProjectId: st.dramaProjectId,
            characterKey: st.characterKey,
            expectedSource,
            expectedRevisionId: st.bindExpectedDramaRevisionId,
            expectedCommitId: st.bindCommitId,
            expectedHash: st.bindRequestHash,
          })
        } catch {
          fail('目标短剧存在其他待确认编辑（可能是其他人物或项目修改），已保留原记录，未代为提交。请先处理原编辑后再继续恢复。')
        }
      } else {
        let loadedSnap: BridgeProjectSnapshot | undefined
        try {
          let targetDrama: ProjectOpen
          let readDoc: (fileId: string) => Promise<{ text: string }>
          const canUseProvided = (
            dramaSource.dramaProject &&
            dramaSource.readDramaDoc &&
            dramaSource.dramaProject.project_id === st.dramaProjectId &&
            dramaSource.dramaProject.can_write === true &&
            dramaSource.dramaProject.revision_id === dramaSource.dramaProject.head_revision_id &&
            (!st.bindExpectedDramaRevisionId || dramaSource.dramaProject.revision_id === st.bindExpectedDramaRevisionId)
          )
          if (canUseProvided) {
            targetDrama = dramaSource.dramaProject!
            readDoc = dramaSource.readDramaDoc!
          } else {
            loadedSnap = await options.loadProject(st.dramaProjectId, st.bindExpectedDramaRevisionId)
            targetDrama = loadedSnap.project
            readDoc = loadedSnap.document
          }
          if (targetDrama.can_write !== true || (!st.bindExpectedDramaRevisionId && targetDrama.revision_id !== targetDrama.head_revision_id)) {
            fail('当前身份无法编辑最新短剧修订，角色设计已保留，请刷新后重试回写。')
          }
          const docRef = targetDrama.manifest.domain_documents.find(d => d.document_type === 'project-content')
          if (!docRef) fail('当前短剧缺少业务内容文档。')
          const rawDoc = (await readDoc(docRef.file_id)).text
          const nextText = patchDramaCharacterSource(rawDoc, st.characterKey, expectedSource)
          const changes = contentChanges(targetDrama, nextText)
          const bindCommitId = st.bindCommitId || commitID()
          const expectedReq = orderedEdit({
            project_id: st.dramaProjectId,
            expected_revision_id: targetDrama.revision_id,
            commit_id: bindCommitId,
            changes,
          })
          const expectedHash = await editHash(expectedReq)
          if (st.bindRequestHash && (st.bindExpectedDramaRevisionId !== targetDrama.revision_id || st.bindRequestHash !== expectedHash)) {
            fail('短剧回写基线与原定请求不一致，已停止提交以防重复写入。')
          }
          if (!st.bindCommitId || !st.bindExpectedDramaRevisionId || !st.bindRequestHash) {
            st = persist({
              ...st,
              bindCommitId,
              bindExpectedDramaRevisionId: targetDrama.revision_id,
              bindRequestHash: expectedHash,
            })
          }
          await editor.begin(targetDrama.revision_id, changes, bindCommitId)
        } finally {
          loadedSnap?.dispose?.()
        }
      }

      const res = await editor.submit()
      if (res.state !== 'committed' || !res.revision) fail('短剧人物绑定待确认，原提交编号已保留，请重试恢复。')
      const ownedPending = editor.pending()
      if (!ownedPending) fail('短剧回写恢复记录缺失，请核对最新修订。')

      const verifySnap = await options.loadProject(st.dramaProjectId, res.revision)
      try {
        await verifyEditReadback(ownedPending.request, verifySnap.project, verifySnap.document)
        if (verifySnap.content?.ai_short_drama) {
          const boundGlobal = verifySnap.content.ai_short_drama.globals.find(g => g.key === st.characterKey && g.kind === 'character')
          if (!sameCharacterSource(boundGlobal?.character_source, expectedSource)) {
            fail('短剧回读未确认当前人物的角色来源绑定。')
          }
        }
      } finally {
        verifySnap.dispose?.()
      }

      // Persist workflow receipt FIRST so any crash before clearTerminal() never repeats project.edit!
      st = persist({ ...st, boundDramaRevisionId: res.revision })
      await editor.clearTerminal()
      const outcome: BootstrapOutcome = {
        kind: 'bound',
        projectId: st.createdProjectId!,
        revisionId: st.reviewedRevisionId!,
        dramaRevisionId: res.revision,
      }
      finishTracker(st)
      return outcome
    } finally {
      editor.dispose()
    }
  }

  async function run(input: BootstrapRunInput): Promise<BootstrapOutcome> {
    live()
    if (hidden) fail('页面已隐藏，请返回后再继续恢复。')
    if (working) fail('建项流程正在执行。')
    working = true
    try {
      current = readValidated()
      let st: CharacterBootstrapState

      if (!current) {
        const trimmedName = input.characterName.trim()
        if (!trimmedName) fail('请填写新建角色设计名称。')
        if (!input.sourceFileIds.length) fail('请至少选择一张当前人物的图片作为身份参考。')
        const trimmedBasis = input.approvalBasis?.trim()
        if (input.approveAndBind && !trimmedBasis) fail('请填写审定依据说明，或先仅建项导入。')

        // Refuse to start if an unrelated user-level project.create is already pending!
        const preCreator = createProjectCreator(sdk, storage)
        try {
          if (preCreator.pending()) {
            fail('还有其他项目创建操作待确认，已保留原记录，请先处理该创建操作后再建立角色设计。')
          }
        } finally { preCreator.dispose() }

        const createCommitId = commitID()
        const importCommitId = commitID()
        const reviewCommitId = input.approveAndBind ? commitID() : undefined
        const bindCommitId = input.approveAndBind ? commitID() : undefined
        const createEntryPath = 'README.md'
        const createEntryText = `# ${trimmedName}\n\n来源短剧：${input.dramaName}（${options.dramaProjectId}）\n来源固定修订：${input.dramaProject.revision_id}\n来源人物键：${options.characterKey}\n`
        const reqHash = await createRequestHash({
          commit_id: createCommitId,
          name: trimmedName,
          category: 'character',
          entry_path: createEntryPath,
          entry_text: createEntryText,
          ...(input.groupId ? {group_id:input.groupId} : {}),
        })
        live()
        const recheckCreator = createProjectCreator(sdk, storage)
        try {
          if (recheckCreator.pending()) {
            fail('还有其他项目创建操作已开始，已保留原记录，请先处理原操作。')
          }
        } finally { recheckCreator.dispose() }

        st = persist({
          schemaVersion: 1,
          dramaProjectId: options.dramaProjectId,
          dramaRevisionId: input.dramaProject.revision_id,
          dramaName: input.dramaName,
          characterKey: options.characterKey,
          characterName: trimmedName,
          sourceFileIds: [...input.sourceFileIds],
          approveAndBind: input.approveAndBind,
          ...(input.approveAndBind ? { approvalBasis: trimmedBasis } : {}),
          createCommitId,
          createEntryPath,
          createEntryText,
          createRequestHash: reqHash,
          ...(input.groupId ? {groupId:input.groupId} : {}),
          importCommitId,
          ...(reviewCommitId ? { reviewCommitId } : {}),
          ...(bindCommitId ? { bindCommitId } : {}),
        })
      } else {
        st = clone(current)
        const recomputedCreateHash = await createRequestHash({
          commit_id: st.createCommitId!,
          name: st.characterName,
          category: 'character',
          entry_path: st.createEntryPath!,
          entry_text: st.createEntryText!,
          ...(st.groupId ? {group_id:st.groupId} : {}),
        })
        if (recomputedCreateHash !== st.createRequestHash) {
          fail('建项恢复记录请求摘要不一致，已停止操作并保留记录。')
        }
      }

      // Step 1: project.create (user-scoped pending — strict ownership + persist-before-clear + recoverable cleanup)
      {
        const creator = createProjectCreator(sdk, storage)
        try {
          if (!st.createdProjectId || !st.createdRevisionId) {
            input.onStep?.('步骤 1/3：创建角色设计项目…')
            const cp = creator.pending()
            if (cp) {
              if (!matchesOwnedCreatePending(cp, st) || await createRequestHash(cp.request) !== st.createRequestHash) {
                fail('还有其他项目创建操作待确认，已保留原记录，未代为提交。请先处理原创建操作后再恢复。')
              }
            } else {
              await creator.begin({
                name: st.characterName,
                category: 'character',
                entry_path: st.createEntryPath!,
                entry_text: st.createEntryText!,
                ...(st.groupId ? {group_id:st.groupId} : {}),
              }, st.createCommitId!)
            }
            const res = await creator.submit()
            if (res.state !== 'committed' || !res.result) fail('建项结果待确认，原提交编号已保留，请重试恢复。')
            // Persist workflow receipt BEFORE clearing terminal pending!
            st = persist({ ...st, createdProjectId: res.result.project_id, createdRevisionId: res.result.revision_id })
            await creator.clearTerminal()
          } else {
            const cp = creator.pending()
            if (cp && matchesOwnedCreatePending(cp, st)) {
              input.onStep?.('步骤 1/3：清理已确认的建项恢复记录…')
              const stRes = cp.result ? await creator.status() : await creator.submit()
              if (stRes.state !== 'committed' || stRes.result?.project_id !== st.createdProjectId || stRes.result?.revision_id !== st.createdRevisionId) {
                fail('建项恢复记录状态与工作流收据不一致，已保留原记录。')
              }
              await creator.clearTerminal()
            }
          }
        } finally {
          creator.dispose()
        }
      }

      // Step 2: character_import (project-scoped pending — strict ownership + persist-before-clear + recoverable cleanup)
      {
        const expectedImportReq = orderedCharacterImport({
          project_id: st.createdProjectId!,
          expected_revision_id: st.createdRevisionId!,
          commit_id: st.importCommitId!,
          source_project_id: st.dramaProjectId,
          source_revision_id: st.dramaRevisionId,
          source_character_key: st.characterKey,
          source_file_ids: st.sourceFileIds,
          character_name: st.characterName,
        })
        const expectedImportHash = await characterImportHash(expectedImportReq)
        const importer = createCharacterImporter(sdk, storage, st.createdProjectId!)
        try {
          const matchesImport = (ip: BridgeOpRecord<CharacterImportRequest>) =>
            ip.requestHash === expectedImportHash && same(orderedCharacterImport(ip.request), expectedImportReq)

          if (!st.importedRevisionId) {
            input.onStep?.('步骤 2/3：导入身份参考并登记短剧出处…')
            const ip = importer.pending()
            if (ip) {
              if (!matchesImport(ip)) {
                fail('角色项目存在其他待确认导入操作，已保留原记录，未代为提交。')
              }
            } else {
              await importer.begin({
                commit_id: st.importCommitId!,
                expected_revision_id: st.createdRevisionId!,
                source_project_id: st.dramaProjectId,
                source_revision_id: st.dramaRevisionId,
                source_character_key: st.characterKey,
                source_file_ids: st.sourceFileIds,
                character_name: st.characterName,
              })
            }
            const res = await importer.submit()
            if (res.state !== 'committed' || !res.revision) fail('身份图导入结果待确认，原提交编号已保留，请重试恢复。')
            // Persist workflow receipt BEFORE clearing terminal pending!
            st = persist({ ...st, importedRevisionId: res.revision })
            await importer.clearTerminal()
          } else {
            const ip = importer.pending()
            if (ip && matchesImport(ip)) {
              input.onStep?.('步骤 2/3：清理已确认的导入恢复记录…')
              const stRes = await importer.status()
              if (stRes.state !== 'committed' || stRes.revision !== st.importedRevisionId) {
                fail('导入恢复记录状态与工作流收据不一致，已保留原记录。')
              }
              await importer.clearTerminal()
            }
          }
        } finally {
          importer.dispose()
        }
      }

      if (!st.approveAndBind) {
        const outcome: BootstrapOutcome = {
          kind: 'imported',
          projectId: st.createdProjectId!,
          revisionId: st.importedRevisionId!,
        }
        finishTracker(st)
        return outcome
      }

      // Step 2.5: Read imported revision and lock deterministic targetFileIds before review/bind
      {
        const importedSnap = await options.loadProject(st.createdProjectId!, st.importedRevisionId!)
        try {
          const lastImport = importedSnap.content?.character?.import_sources?.at(-1)
          if (
            !lastImport ||
            lastImport.source_project_id !== st.dramaProjectId ||
            lastImport.source_revision_id !== st.dramaRevisionId ||
            lastImport.source_character_key !== st.characterKey
          ) {
            fail('无法核对已导入的身份参考出处记录。')
          }
          const importedFileIds = lastImport.files.map(f => f.target_file_id)
          if (!importedFileIds.length) fail('无法读取已导入的目标参考图清单。')
          if (st.targetFileIds) {
            if (!sameStrings(st.targetFileIds, importedFileIds)) {
              fail('已导入目标参考图清单与原恢复记录不一致，已停止操作。')
            }
          } else {
            st = persist({
              ...st,
              targetFileIds: importedFileIds,
              reviewCommitId: st.reviewCommitId || commitID(),
              bindCommitId: st.bindCommitId || commitID(),
            })
          }
        } finally {
          importedSnap.dispose?.()
        }
      }

      // Step 3a: character_review (project-scoped pending — strict ownership + persist-before-clear + recoverable cleanup)
      {
        const expectedReviewReq = orderedCharacterReview({
          project_id: st.createdProjectId!,
          expected_revision_id: st.importedRevisionId!,
          commit_id: st.reviewCommitId!,
          file_ids: st.targetFileIds!,
          basis_text: st.approvalBasis!,
        })
        const expectedReviewHash = await characterReviewHash(expectedReviewReq)
        const reviewer = createCharacterReviewer(sdk, storage, st.createdProjectId!)
        try {
          const matchesReview = (rp: BridgeOpRecord<CharacterReviewRequest>) =>
            rp.requestHash === expectedReviewHash && same(orderedCharacterReview(rp.request), expectedReviewReq)

          if (!st.reviewedRevisionId) {
            input.onStep?.('步骤 3/3：写入人工审定记录…')
            const rp = reviewer.pending()
            if (rp) {
              if (!matchesReview(rp)) {
                fail('角色项目存在其他待确认审定操作，已保留原记录，未代为提交。')
              }
            } else {
              await reviewer.begin({
                commit_id: st.reviewCommitId!,
                expected_revision_id: st.importedRevisionId!,
                file_ids: st.targetFileIds!,
                basis_text: st.approvalBasis!,
              })
            }
            const res = await reviewer.submit()
            if (res.state !== 'committed' || !res.revision) fail('审定结果待确认，原提交编号已保留，请重试恢复。')
            const reviewSnap = await options.loadProject(st.createdProjectId!, res.revision)
            try {
              verifyCharacterReviewReadback(expectedReviewReq, reviewSnap.project, reviewSnap.content)
            } finally {
              reviewSnap.dispose?.()
            }
            // Persist workflow receipt BEFORE clearing terminal pending!
            st = persist({ ...st, reviewedRevisionId: res.revision })
            await reviewer.clearTerminal()
          } else {
            const rp = reviewer.pending()
            if (rp && matchesReview(rp)) {
              input.onStep?.('步骤 3/3：清理已确认的审定恢复记录…')
              const stRes = await reviewer.status()
              if (stRes.state !== 'committed' || stRes.revision !== st.reviewedRevisionId) {
                fail('审定恢复记录状态与工作流收据不一致，已保留原记录。')
              }
              await reviewer.clearTerminal()
            }
          }
        } finally {
          reviewer.dispose()
        }
      }

      // Step 3b: project.edit bind back to drama (strict ownership + persist-before-clear + no duplicate writeback)
      return await runBindStep(st, { dramaProject: input.dramaProject, readDramaDoc: input.readDramaDoc }, input.onStep)
    } finally {
      working = false
    }
  }

  /** Clear an owned conflicted bind edit and re-bind on the latest writable drama revision with a fresh commit_id. */
  async function retryBindAfterConflict(onStep?: (label: string) => void): Promise<BootstrapOutcome> {
    live()
    if (hidden) fail('页面已隐藏，请返回后再重试。')
    if (working) fail('建项流程正在执行。')
    working = true
    try {
      current = readValidated()
      if (!current || !current.reviewedRevisionId || !current.targetFileIds) {
        fail('当前没有待重试的短剧回写步骤。')
      }
      if (current.boundDramaRevisionId) {
        return await runBindStep(current, {}, onStep)
      }
      if (!current.bindCommitId || !current.bindRequestHash || !current.bindExpectedDramaRevisionId) {
        fail('当前回写步骤尚未提交，请直接继续恢复。')
      }
      const expectedSource: DramaCharacterSource = {
        project_id: current.createdProjectId!,
        revision_id: current.reviewedRevisionId,
        reference_file_ids: [...current.targetFileIds],
      }
      const editor = createProjectEditor(sdk, storage, current.dramaProjectId)
      try {
        const ep = editor.pending()
        if (!ep) fail('未找到原短剧回写记录。')
        try {
          await verifyDramaCharacterEditPayload(ep, {
            dramaProjectId: current.dramaProjectId,
            characterKey: current.characterKey,
            expectedSource,
            expectedRevisionId: current.bindExpectedDramaRevisionId,
            expectedCommitId: current.bindCommitId,
            expectedHash: current.bindRequestHash,
          })
        } catch {
          fail('目标短剧的待确认编辑不属于本建项流程，已保留原记录，拒绝清理。')
        }
        const stRes = await editor.status()
        if (stRes.state === 'committed' && stRes.revision) {
          const verifySnap = await options.loadProject(current.dramaProjectId, stRes.revision)
          try {
            await verifyEditReadback(ep.request, verifySnap.project, verifySnap.document)
          } finally { verifySnap.dispose?.() }
          const next = persist({ ...current, boundDramaRevisionId: stRes.revision })
          await editor.clearTerminal()
          finishTracker(next)
          return { kind: 'bound', projectId: next.createdProjectId!, revisionId: next.reviewedRevisionId!, dramaRevisionId: stRes.revision }
        }
        if (stRes.state !== 'conflict' && stRes.state !== 'failed') {
          fail('原回写请求尚未结束，请先查询或继续恢复。')
        }
        await editor.clearTerminal()
      } finally {
        editor.dispose()
      }

      const refreshed = persist({
        ...current,
        bindCommitId: commitID(),
        bindExpectedDramaRevisionId: undefined,
        bindRequestHash: undefined,
      })
      return await runBindStep(refreshed, {}, onStep)
    } finally {
      working = false
    }
  }

  return {
    readState: () => readValidated(),
    canDiscardSaved,
    discardSaved,
    inspectExternalConflict,
    run,
    retryBindAfterConflict,
    dispose: () => { disposed = true; stopContext(); stopLifecycle() },
  }
}

export interface DramaCharacterEditIntent {
  schemaVersion: 1
  scope: 'picker' | 'assign'
  dramaProjectId: string
  expectedRevisionId: string
  characterKey: string
  source: DramaCharacterSource
  commitId: string
  requestHash: string
  committedRevisionId?: string
}

export type PendingOwnership = 'none' | 'owned' | 'foreign'

export interface DramaCharacterEditInspection {
  status: PendingOwnership
  state: EditState
  intent?: DramaCharacterEditIntent
  message?: string
}

/**
 * Ownership-verified recovery controller for Entry 1 (DramaCharacterPickerDialog) and Entry 2 (CharacterAssignDramaDialog).
 * Prevents hijacking or clearing foreign project-scoped editor.pending() edits (renames, covers, music sources, other characters,
 * or edits from another source character revision), enforces fixed commit_ids across tabs/interruptions, and persists receipt
 * before clearTerminal() to prevent duplicate writebacks.
 */
export function createDramaCharacterEditController(
  sdk: AppSDK,
  storage: RecoveryStorage,
  options: {
    scope: 'picker' | 'assign'
    dramaProjectId: string
    characterKey?: string
    sourceProjectId?: string
    sourceRevisionId?: string
    loadProject: BridgeProjectLoader
  },
) {
  const context = sdk.context.get(), initial = identity(context)
  if (context.appId !== 'project' || !uuid.test(options.dramaProjectId)) fail('目标短剧地址无效。')
  if (options.scope === 'picker' && (!options.characterKey || !keyPattern.test(options.characterKey))) fail('目标人物键无效。')
  if (options.scope === 'assign' && (!options.sourceProjectId || !uuid.test(options.sourceProjectId) || !options.sourceRevisionId || !uuid.test(options.sourceRevisionId))) {
    fail('来源角色设计固定修订参数无效。')
  }

  const intentKey = options.scope === 'picker'
    ? 'project.drama-character-edit-intent.v1:' + JSON.stringify([...scopeTuple(context), 'picker', options.dramaProjectId, options.characterKey])
    : 'project.drama-character-edit-intent.v1:' + JSON.stringify([...scopeTuple(context), 'assign', options.sourceProjectId, options.sourceRevisionId, options.dramaProjectId])

  const editStorageKey = 'project.edit.v1:' + JSON.stringify([...scopeTuple(context), options.dramaProjectId])
  let editor = createProjectEditor(sdk, storage, options.dramaProjectId)
  let editorRawSnapshot = storage.getItem(editStorageKey)
  let disposed = false, hidden = false, working = false

  function syncEditor() {
    live()
    let raw: string | null
    try { raw = storage.getItem(editStorageKey) } catch { fail('无法读取短剧保存恢复记录，请检查本机存储。') }
    if (raw !== editorRawSnapshot) {
      editor.dispose()
      editor = createProjectEditor(sdk, storage, options.dramaProjectId)
      editorRawSnapshot = raw
    }
  }

  function live() {
    if (disposed || identity(sdk.context.get()) !== initial) fail('会话已变化，原恢复记录已保留。')
  }

  function readIntent(): DramaCharacterEditIntent | undefined {
    live()
    let raw: string | null
    try { raw = storage.getItem(intentKey) } catch { fail('无法读取人物关联恢复意图，请检查本机存储。') }
    if (!raw) return undefined
    let parsed: DramaCharacterEditIntent
    try { parsed = JSON.parse(raw) as DramaCharacterEditIntent } catch { fail('人物关联恢复意图损坏，已保留原记录。') }
    if (
      !parsed || parsed.schemaVersion !== 1 ||
      parsed.scope !== options.scope ||
      parsed.dramaProjectId !== options.dramaProjectId ||
      !uuid.test(parsed.expectedRevisionId) ||
      !keyPattern.test(parsed.characterKey) ||
      !uuid.test(parsed.commitId) ||
      !hashPattern.test(parsed.requestHash) ||
      !parsed.source || !uuid.test(parsed.source.project_id) || !uuid.test(parsed.source.revision_id) ||
      !Array.isArray(parsed.source.reference_file_ids) || !parsed.source.reference_file_ids.length ||
      !parsed.source.reference_file_ids.every(id => uuid.test(id)) ||
      (parsed.committedRevisionId !== undefined && !uuid.test(parsed.committedRevisionId))
    ) {
      fail('人物关联恢复意图不完整，已停止自动恢复并保留原记录。')
    }
    if (options.characterKey && parsed.characterKey !== options.characterKey) fail('人物关联恢复意图人物键不匹配。')
    if (options.sourceProjectId && parsed.source.project_id !== options.sourceProjectId) fail('人物关联恢复意图来源项目不匹配。')
    if (options.sourceRevisionId && parsed.source.revision_id !== options.sourceRevisionId) fail('人物关联恢复意图来源修订不匹配。')
    return clone(parsed)
  }

  function saveIntent(next: DramaCharacterEditIntent, expectedPrevious: DramaCharacterEditIntent | undefined) {
    live()
    if (!same(readIntent(), expectedPrevious)) fail('人物关联恢复记录已被其他标签页修改，请重新打开。')
    writeStorageChecked(storage, intentKey, JSON.stringify(next), '无法保存人物关联恢复记录，本次未提交。')
  }

  function clearIntent(expectedCurrent: DramaCharacterEditIntent) {
    live()
    if (!same(readIntent(), expectedCurrent)) fail('人物关联恢复记录已被其他标签页修改。')
    removeStorageChecked(storage, intentKey, '无法清理人物关联恢复记录。')
  }

  async function matchesIntent(ep: EditRecord, intent: DramaCharacterEditIntent): Promise<boolean> {
    try {
      await verifyDramaCharacterEditPayload(ep, {
        dramaProjectId: options.dramaProjectId,
        characterKey: intent.characterKey,
        expectedSource: intent.source,
        expectedRevisionId: intent.expectedRevisionId,
        expectedCommitId: intent.commitId,
        expectedHash: intent.requestHash,
      })
      return true
    } catch {
      return false
    }
  }

  async function inspect(): Promise<DramaCharacterEditInspection> {
    syncEditor()
    const intent = readIntent()
    const ep = editor.pending()
    if (intent?.committedRevisionId) {
      return { status: 'owned', state: 'committed', intent }
    }
    if (ep) {
      if (!intent) {
        return {
          status: 'foreign',
          state: 'unknown',
          message: '目标短剧存在其他未确认的保存操作（如项目重命名、其他人物或配乐修改），已保留原记录，请先到原入口处理。',
        }
      }
      if (await matchesIntent(ep, intent)) {
        return { status: 'owned', state: editor.state(), intent }
      }
      return {
        status: 'foreign',
        state: 'unknown',
        message: '目标短剧的待确认保存与当前人物关联请求不一致，已保留原记录，未代为提交。',
      }
    }
    return { status: 'none', state: 'unknown', ...(intent ? { intent } : {}) }
  }

  async function recoverInternal(statusOnly: boolean): Promise<{ state: EditState; revision?: string; characterKey: string }> {
    const inspected = await inspect()
    if (inspected.status !== 'owned' || !inspected.intent) {
      fail(inspected.message || '当前没有属于此入口的待确认保存。')
    }
    const intent = inspected.intent

    // Recoverable cleanup if receipt was persisted before clearTerminal() / clearIntent() — ZERO duplicate edit calls!
    if (intent.committedRevisionId) {
      const ep = editor.pending()
      if (ep && await matchesIntent(ep, intent)) {
        const stRes = await editor.status()
        if (stRes.state !== 'committed' || stRes.revision !== intent.committedRevisionId) {
          fail('短剧保存恢复状态与已持久化收据不一致，已保留原记录。')
        }
        await editor.clearTerminal()
        editorRawSnapshot = storage.getItem(editStorageKey)
      }
      clearIntent(intent)
      return { state: 'committed', revision: intent.committedRevisionId, characterKey: intent.characterKey }
    }

    const res = await (statusOnly ? editor.status() : editor.submit())
    if (res.state === 'committed' && res.revision) {
      const ownedPending = editor.pending()
      if (!ownedPending || !(await matchesIntent(ownedPending, intent))) {
        fail('保存回读前校验恢复记录失败，已保留原记录。')
      }
      const verifySnap = await options.loadProject(options.dramaProjectId, res.revision)
      try {
        await verifyEditReadback(ownedPending.request, verifySnap.project, verifySnap.document)
      } finally {
        verifySnap.dispose?.()
      }
      // Persist receipt FIRST, THEN clearTerminal(), THEN clearIntent()!
      const committedIntent: DramaCharacterEditIntent = { ...intent, committedRevisionId: res.revision }
      saveIntent(committedIntent, intent)
      await editor.clearTerminal()
      editorRawSnapshot = storage.getItem(editStorageKey)
      clearIntent(committedIntent)
      return { state: 'committed', revision: res.revision, characterKey: intent.characterKey }
    }
    return { state: res.state, revision: res.revision, characterKey: intent.characterKey }
  }

  async function save(params: {
    dramaSnapshot: BridgeProjectSnapshot
    characterKey: string
    source: DramaCharacterSource
    statusOnly?: boolean
  }): Promise<{ state: EditState; revision?: string; characterKey: string }> {
    live()
    if (hidden) fail('页面已隐藏，请返回后再保存。')
    if (working) fail('正在确认保存结果。')
    working = true
    try {
      const inspected = await inspect()
      if (inspected.status === 'foreign') fail(inspected.message!)
      if (inspected.status === 'owned') {
        return await recoverInternal(!!params.statusOnly)
      }

      if (options.characterKey && params.characterKey !== options.characterKey) fail('目标人物键与当前入口不一致。')
      if (options.sourceProjectId && params.source.project_id !== options.sourceProjectId) fail('来源角色项目与当前入口不一致。')
      if (options.sourceRevisionId && params.source.revision_id !== options.sourceRevisionId) fail('来源角色修订与当前入口不一致。')

      const targetDrama = params.dramaSnapshot.project
      if (targetDrama.project_id !== options.dramaProjectId) fail('目标短剧不匹配。')
      if (targetDrama.can_write !== true || targetDrama.revision_id !== targetDrama.head_revision_id) {
        fail('请在有编辑权限的最新短剧修订中修改。')
      }
      const docRef = targetDrama.manifest.domain_documents.find(d => d.document_type === 'project-content')
      if (!docRef) fail('当前短剧缺少业务内容文档。')
      const rawDoc = (await params.dramaSnapshot.document(docRef.file_id)).text
      const nextText = patchDramaCharacterSource(rawDoc, params.characterKey, params.source)
      const changes = contentChanges(targetDrama, nextText)

      const reusable = (
        inspected.intent &&
        !inspected.intent.committedRevisionId &&
        inspected.intent.expectedRevisionId === targetDrama.revision_id &&
        inspected.intent.characterKey === params.characterKey &&
        sameCharacterSource(inspected.intent.source, params.source)
      )
      const fixedCommitId = reusable ? inspected.intent!.commitId : commitID()
      const expectedReq = orderedEdit({
        project_id: options.dramaProjectId,
        expected_revision_id: targetDrama.revision_id,
        commit_id: fixedCommitId,
        changes,
      })
      const reqHash = await editHash(expectedReq)

      // Re-check for foreign pending after async hash (live cross-tab check)
      syncEditor()
      if (editor.pending()) {
        fail('目标短剧已有其他保存操作开始，已保留原记录，本次未提交。')
      }

      const nextIntent: DramaCharacterEditIntent = {
        schemaVersion: 1,
        scope: options.scope,
        dramaProjectId: options.dramaProjectId,
        expectedRevisionId: targetDrama.revision_id,
        characterKey: params.characterKey,
        source: { project_id: params.source.project_id, revision_id: params.source.revision_id, reference_file_ids: [...params.source.reference_file_ids] },
        commitId: fixedCommitId,
        requestHash: reqHash,
      }
      saveIntent(nextIntent, inspected.intent)
      await editor.begin(targetDrama.revision_id, changes, fixedCommitId)
      editorRawSnapshot = storage.getItem(editStorageKey)
      return await recoverInternal(!!params.statusOnly)
    } finally {
      working = false
    }
  }

  async function recover(statusOnly = false): Promise<{ state: EditState; revision?: string; characterKey: string }> {
    live()
    if (hidden) fail('页面已隐藏，请返回后恢复。')
    if (working) fail('正在确认保存结果。')
    working = true
    try {
      return await recoverInternal(statusOnly)
    } finally {
      working = false
    }
  }

  async function clearOwnedConflict(): Promise<void> {
    live()
    if (working) fail('正在确认保存结果。')
    working = true
    try {
      const inspected = await inspect()
      if (inspected.status !== 'owned' || !inspected.intent) {
        fail(inspected.message || '当前没有可清理的冲突保存记录。')
      }
      if (inspected.intent.committedRevisionId) {
        fail('原保存已提交，请直接恢复清理而非放弃。')
      }
      if (!['conflict', 'failed'].includes(editor.state())) {
        const stRes = await editor.status()
        if (!['conflict', 'failed'].includes(stRes.state)) {
          fail('原保存尚未进入冲突或失败终态，请先查询结果。')
        }
      }
      await editor.clearTerminal()
      editorRawSnapshot = storage.getItem(editStorageKey)
      clearIntent(inspected.intent)
    } finally {
      working = false
    }
  }

  const stopContext = sdk.context.subscribe(c => { if (identity(c) !== initial) disposed = true })
  const stopLifecycle = sdk.lifecycle.subscribe(event => { if (event === 'dispose') disposed = true; else hidden = event === 'hidden' })

  return {
    inspect,
    save,
    recover,
    clearOwnedConflict,
    dispose: () => { disposed = true; editor.dispose(); stopContext(); stopLifecycle() },
  }
}

/** Check whether CharacterAssignDramaDialog has an owned pending intent for a given (characterProject, characterRevision, dramaProject). */
export function readOwnedAssignDramaIntent(
  sdk: AppSDK,
  storage: RecoveryStorage,
  sourceProjectId: string,
  sourceRevisionId: string,
  dramaProjectId: string,
): DramaCharacterEditIntent | undefined {
  const c = sdk.context.get()
  const key = 'project.drama-character-edit-intent.v1:' + JSON.stringify([...scopeTuple(c), 'assign', sourceProjectId, sourceRevisionId, dramaProjectId])
  try {
    const raw = storage.getItem(key)
    return raw ? JSON.parse(raw) as DramaCharacterEditIntent : undefined
  } catch {
    return undefined
  }
}

export interface CharacterReviewIntent {
  schemaVersion: 1
  projectId: string
  expectedRevisionId: string
  fileIds: string[]
  basisText: string
  commitId: string
  requestHash: string
  committedRevisionId?: string
}

export interface CharacterReviewInspection {
  status: PendingOwnership
  state: BridgeOpState
  intent?: CharacterReviewIntent
  message?: string
}

/**
 * Ownership-verified recovery controller for CharacterReviewDialog.
 * Prevents hijacking or clearing foreign project-scoped reviewer.pending() records (e.g., from DramaCharacterBootstrapDialog
 * or another revision), persists fixed commit_ids across tabs/interruptions, verifies readback, and persists receipt before clearTerminal().
 */
export function createCharacterReviewController(
  sdk: AppSDK,
  storage: RecoveryStorage,
  options: { projectId: string; expectedRevisionId: string; loadProject: BridgeProjectLoader },
) {
  const context = sdk.context.get(), initial = identity(context)
  if (context.appId !== 'project' || !uuid.test(options.projectId) || !uuid.test(options.expectedRevisionId)) {
    fail('角色审定参数无效。')
  }
  const intentKey = 'project.character-review-intent.v1:' + JSON.stringify([...scopeTuple(context), options.projectId, options.expectedRevisionId])
  const reviewStorageKey = 'project.character_review.v1:' + JSON.stringify([...scopeTuple(context), options.projectId])
  let reviewer = createCharacterReviewer(sdk, storage, options.projectId)
  let reviewerRawSnapshot = storage.getItem(reviewStorageKey)
  let disposed = false, hidden = false, working = false

  function syncReviewer() {
    live()
    let raw: string | null
    try { raw = storage.getItem(reviewStorageKey) } catch { fail('无法读取审定恢复记录，请检查本机存储。') }
    if (raw !== reviewerRawSnapshot) {
      reviewer.dispose()
      reviewer = createCharacterReviewer(sdk, storage, options.projectId)
      reviewerRawSnapshot = raw
    }
  }

  function live() {
    if (disposed || identity(sdk.context.get()) !== initial) fail('会话已变化，原审定恢复记录已保留。')
  }

  function readIntent(): CharacterReviewIntent | undefined {
    live()
    let raw: string | null
    try { raw = storage.getItem(intentKey) } catch { fail('无法读取审定恢复意图，请检查本机存储。') }
    if (!raw) return undefined
    let parsed: CharacterReviewIntent
    try { parsed = JSON.parse(raw) as CharacterReviewIntent } catch { fail('审定恢复意图损坏，已保留原记录。') }
    if (
      !parsed || parsed.schemaVersion !== 1 ||
      parsed.projectId !== options.projectId ||
      parsed.expectedRevisionId !== options.expectedRevisionId ||
      !Array.isArray(parsed.fileIds) || !parsed.fileIds.length ||
      new Set(parsed.fileIds).size !== parsed.fileIds.length ||
      !parsed.fileIds.every(id => uuid.test(id)) ||
      typeof parsed.basisText !== 'string' || !parsed.basisText.trim() ||
      !uuid.test(parsed.commitId) ||
      !hashPattern.test(parsed.requestHash) ||
      (parsed.committedRevisionId !== undefined && !uuid.test(parsed.committedRevisionId))
    ) {
      fail('审定恢复意图不完整，已保留原记录。')
    }
    return clone(parsed)
  }

  function saveIntent(next: CharacterReviewIntent, expectedPrevious: CharacterReviewIntent | undefined) {
    live()
    if (!same(readIntent(), expectedPrevious)) fail('审定恢复记录已被其他标签页修改，请重新打开。')
    writeStorageChecked(storage, intentKey, JSON.stringify(next), '无法保存审定恢复记录，本次未提交。')
  }

  function clearIntent(expectedCurrent: CharacterReviewIntent) {
    live()
    if (!same(readIntent(), expectedCurrent)) fail('审定恢复记录已被其他标签页修改。')
    removeStorageChecked(storage, intentKey, '无法清理审定恢复记录。')
  }

  async function matchesIntent(rp: BridgeOpRecord<CharacterReviewRequest>, intent: CharacterReviewIntent): Promise<boolean> {
    try {
      const expected = orderedCharacterReview({
        project_id: options.projectId,
        expected_revision_id: options.expectedRevisionId,
        commit_id: intent.commitId,
        file_ids: intent.fileIds,
        basis_text: intent.basisText,
      })
      const expectedHash = await characterReviewHash(expected)
      return (
        rp.requestHash === intent.requestHash &&
        rp.requestHash === expectedHash &&
        same(orderedCharacterReview(rp.request), expected) &&
        await characterReviewHash(rp.request) === rp.requestHash
      )
    } catch {
      return false
    }
  }

  async function inspect(): Promise<CharacterReviewInspection> {
    syncReviewer()
    const intent = readIntent()
    const rp = reviewer.pending()
    if (intent?.committedRevisionId) {
      return { status: 'owned', state: 'committed', intent }
    }
    if (rp) {
      if (!intent) {
        return {
          status: 'foreign',
          state: 'unknown',
          message: '当前角色项目存在其他未确认的审定提交（如来自建项流程或其他修订），已保留原记录，请先到原入口处理。',
        }
      }
      if (await matchesIntent(rp, intent)) {
        return { status: 'owned', state: reviewer.state(), intent }
      }
      return {
        status: 'foreign',
        state: 'unknown',
        message: '当前角色项目的待确认审定记录与本修订审定请求不一致，已保留原记录，未代为提交。',
      }
    }
    return { status: 'none', state: 'unknown', ...(intent ? { intent } : {}) }
  }

  async function recoverInternal(statusOnly: boolean): Promise<{ state: BridgeOpState; revision?: string }> {
    const inspected = await inspect()
    if (inspected.status !== 'owned' || !inspected.intent) {
      fail(inspected.message || '当前没有属于此入口的待确认审定记录。')
    }
    const intent = inspected.intent

    if (intent.committedRevisionId) {
      const rp = reviewer.pending()
      if (rp && await matchesIntent(rp, intent)) {
        const stRes = await reviewer.status()
        if (stRes.state !== 'committed' || stRes.revision !== intent.committedRevisionId) {
          fail('审定恢复状态与已持久化收据不一致，已保留原记录。')
        }
        await reviewer.clearTerminal()
        reviewerRawSnapshot = storage.getItem(reviewStorageKey)
      }
      clearIntent(intent)
      return { state: 'committed', revision: intent.committedRevisionId }
    }

    const res = await (statusOnly ? reviewer.status() : reviewer.submit())
    if (res.state === 'committed' && res.revision) {
      const ownedPending = reviewer.pending()
      if (!ownedPending || !(await matchesIntent(ownedPending, intent))) {
        fail('审定回读前校验恢复记录失败，已保留原记录。')
      }
      const verifySnap = await options.loadProject(options.projectId, res.revision)
      try {
        verifyCharacterReviewReadback(ownedPending.request, verifySnap.project, verifySnap.content)
      } finally {
        verifySnap.dispose?.()
      }
      // Persist receipt FIRST, THEN clearTerminal(), THEN clearIntent()!
      const committedIntent: CharacterReviewIntent = { ...intent, committedRevisionId: res.revision }
      saveIntent(committedIntent, intent)
      await reviewer.clearTerminal()
      reviewerRawSnapshot = storage.getItem(reviewStorageKey)
      clearIntent(committedIntent)
      return { state: 'committed', revision: res.revision }
    }
    return res
  }

  async function submit(params: {
    project: ProjectOpen
    fileIds: string[]
    basisText: string
    statusOnly?: boolean
  }): Promise<{ state: BridgeOpState; revision?: string }> {
    live()
    if (hidden) fail('页面已隐藏，请返回后再提交。')
    if (working) fail('正在确认审定结果。')
    working = true
    try {
      const inspected = await inspect()
      if (inspected.status === 'foreign') fail(inspected.message!)
      if (inspected.status === 'owned') {
        return await recoverInternal(!!params.statusOnly)
      }

      if (params.project.project_id !== options.projectId || params.project.revision_id !== options.expectedRevisionId) {
        fail('角色项目修订不匹配。')
      }
      if (params.project.can_write !== true || params.project.revision_id !== params.project.head_revision_id) {
        fail('请在有编辑权限的最新修订中记录审定依据。')
      }
      if (!params.fileIds.length) fail('请至少选择一张要审定的参考图。')
      const trimmedBasis = params.basisText.trim()
      if (!trimmedBasis) fail('请填写人类审定依据说明。')

      const reusable = (
        inspected.intent &&
        !inspected.intent.committedRevisionId &&
        sameStrings(inspected.intent.fileIds, params.fileIds) &&
        inspected.intent.basisText === trimmedBasis
      )
      const fixedCommitId = reusable ? inspected.intent!.commitId : commitID()
      const expectedReq = orderedCharacterReview({
        project_id: options.projectId,
        expected_revision_id: options.expectedRevisionId,
        commit_id: fixedCommitId,
        file_ids: params.fileIds,
        basis_text: trimmedBasis,
      })
      const reqHash = await characterReviewHash(expectedReq)

      syncReviewer()
      if (reviewer.pending()) {
        fail('当前角色项目已有其他审定提交开始，已保留原记录，本次未提交。')
      }

      const nextIntent: CharacterReviewIntent = {
        schemaVersion: 1,
        projectId: options.projectId,
        expectedRevisionId: options.expectedRevisionId,
        fileIds: [...params.fileIds],
        basisText: trimmedBasis,
        commitId: fixedCommitId,
        requestHash: reqHash,
      }
      saveIntent(nextIntent, inspected.intent)
      await reviewer.begin({
        commit_id: fixedCommitId,
        expected_revision_id: options.expectedRevisionId,
        file_ids: params.fileIds,
        basis_text: trimmedBasis,
      })
      reviewerRawSnapshot = storage.getItem(reviewStorageKey)
      return await recoverInternal(!!params.statusOnly)
    } finally {
      working = false
    }
  }

  async function recover(statusOnly = false): Promise<{ state: BridgeOpState; revision?: string }> {
    live()
    if (hidden) fail('页面已隐藏，请返回后恢复。')
    if (working) fail('正在确认审定结果。')
    working = true
    try {
      return await recoverInternal(statusOnly)
    } finally {
      working = false
    }
  }

  async function clearOwnedFailed(): Promise<void> {
    live()
    if (working) fail('正在确认审定结果。')
    working = true
    try {
      const inspected = await inspect()
      if (inspected.status !== 'owned' || !inspected.intent) {
        fail(inspected.message || '当前没有可清理的失败审定记录。')
      }
      if (inspected.intent.committedRevisionId) {
        fail('原审定已提交，请直接完成恢复清理而非放弃。')
      }
      if (!['conflict', 'failed'].includes(reviewer.state())) {
        const stRes = await reviewer.status()
        if (!['conflict', 'failed'].includes(stRes.state)) {
          fail('原审定尚未进入冲突或失败终态，请先查询结果。')
        }
      }
      await reviewer.clearTerminal()
      reviewerRawSnapshot = storage.getItem(reviewStorageKey)
      clearIntent(inspected.intent)
    } finally {
      working = false
    }
  }

  const stopContext = sdk.context.subscribe(c => { if (identity(c) !== initial) disposed = true })
  const stopLifecycle = sdk.lifecycle.subscribe(event => { if (event === 'dispose') disposed = true; else hidden = event === 'hidden' })

  return {
    inspect,
    submit,
    recover,
    clearOwnedFailed,
    dispose: () => { disposed = true; reviewer.dispose(); stopContext(); stopLifecycle() },
  }
}
