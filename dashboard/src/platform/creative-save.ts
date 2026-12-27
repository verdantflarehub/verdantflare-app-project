import type { AppSDK, Json } from './types.ts'
import { contentChanges, editHash, orderedEdit, type EditRequest } from './project-edit.ts'
import { commitID } from './asset-import.ts'
import { creativeDirections, type CreativeMusicSource, type ProjectOpen } from './project-content.ts'

const id = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
const scope = (sdk: AppSDK) => {
  const c = sdk.context.get()
  return JSON.stringify([c.userId, c.organizationId, c.stationId, c.appId, c.installationId, c.contextRevision])
}
const object = (value: unknown): Record<string, unknown> => value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : fail()
const fail = (): never => { throw new Error('保存记录或服务返回内容不正确，原提交仍保留。') }

interface Pending {
  version: 1 | 2; phase: 'write' | 'link' | 'edit'; request: EditRequest
  document_sha256: string; request_sha256: string
}

function checkPending(value: unknown, projectID: string): Pending {
  const p = object(value), request = object(p.request)
  if (!(p.version === 1 && ['write', 'link'].includes(String(p.phase)) || p.version === 2 && p.phase === 'edit') || !/^[0-9a-f]{64}$/.test(String(p.document_sha256)) || !/^[0-9a-f]{64}$/.test(String(p.request_sha256)) || request.project_id !== projectID || ![request.expected_revision_id, request.commit_id].every(v => typeof v === 'string' && id.test(v))) fail()
  object(request.changes)
  return p as unknown as Pending
}

function result(value: unknown, projectID: string): ProjectOpen {
  const response = object(value), manifest = object(response.manifest)
  if (response.project_id !== projectID || manifest.project_id !== projectID || manifest.category !== 'creative_video' || typeof response.revision_id !== 'string' || !id.test(response.revision_id) || !Array.isArray(manifest.files) || !Array.isArray(manifest.domain_documents)) fail()
  return response as unknown as ProjectOpen
}

export function creativeDraft(direction: string, goal: string, brief: { client: string; audience: string; message: string; action: string }, musicSource: CreativeMusicSource | null, original?: Record<string, unknown>): Record<string, unknown> {
  if (typeof direction !== 'string' || !Object.hasOwn(creativeDirections, direction) || !goal.trim() || goal.length > 256) throw new Error('请填写创作方向和 1 至 256 个字符的创作要求。')
  const root = original ? structuredClone(original) : {
    schema_version: 1, kind: 'project-content', category: 'creative_video',
    creative_video: { direction, brief: { key: 'main', file_id: null, goal }, rights: [], concepts: [], selected_concept_key: null, sequences: [], shots: [], takes: [], edits: [], delivery_variants: [], reviews: [], packages: [] },
  }
  if (root.category !== 'creative_video') fail()
  const work = object(root.creative_video), oldBrief = object(work.brief)
  work.direction = direction
  work.brief = { ...oldBrief, goal: goal.trim(), ...Object.fromEntries(Object.entries(brief).map(([key, value]) => [key, value.trim() || null])) }
  work.music_source = musicSource
  return root
}

export function createCreativeSaver(sdk: AppSDK, projectID: string, storage: Storage) {
  if (!id.test(projectID) || sdk.context.get().appId !== 'project') fail()
  const initialScope = scope(sdk), key = `creative.save.v1:${initialScope}:${projectID}`
  let working = false
  const live = () => { if (scope(sdk) !== initialScope) throw new Error('会话已变化，原提交记录已保留。') }
  const load = (): Pending | null => {
    let raw: string | null
    try { raw = storage.getItem(key) } catch { throw new Error('无法读取保存恢复记录。') }
    if (!raw) return null
    if (raw.length > 4 * 1024 * 1024) fail()
    try { return checkPending(JSON.parse(raw), projectID) } catch { return fail() }
  }
  const store = (pending: Pending) => {
    live()
    const raw = JSON.stringify(pending)
    try { storage.setItem(key, raw); if (storage.getItem(key) !== raw) throw Error() }
    catch { throw new Error('无法写入保存恢复记录，尚未提交。') }
  }
  function ensureCurrent(p: Pending) {
    live()
    if (storage.getItem(key) !== JSON.stringify(p)) throw Error('保存记录已变化，请重新核对。')
  }
  async function digest(text: string): Promise<string> {
    const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))
    return [...new Uint8Array(hash)].map(v => v.toString(16).padStart(2, '0')).join('')
  }
  async function prepare(opened: ProjectOpen, content: string): Promise<Pending> {
    if (opened.project_id !== projectID || opened.manifest.category !== 'creative_video') fail()
    const document = object(JSON.parse(content))
    if (document.schema_version !== 1 || document.kind !== 'project-content' || document.category !== 'creative_video') fail()
    const request = orderedEdit({
      project_id: projectID, expected_revision_id: opened.revision_id, commit_id: commitID(),
      changes: contentChanges(opened, content),
    })
    return { version: 2, phase: 'edit', request, document_sha256: await digest(content), request_sha256: await editHash(request) }
  }
  async function send(p: Pending) {
    ensureCurrent(p)
    const response = await sdk.app.request({ path: '/api/v1/project/edit', method: 'POST', body: p.request as unknown as Json })
    live()
    if (response.status !== 200) throw new Error(response.status === 409 ? '项目已有新修订；原提交记录已保留，请核对冲突。' : response.status === 403 ? '没有项目写入权限；原提交记录已保留。' : '提交结果未确认；请恢复原提交。')
    return result(response.data, projectID)
  }
  async function verify(p: Pending, committed: ProjectOpen) {
    const docs = committed.manifest.domain_documents.filter(doc => doc.document_type === 'project-content')
    const file = committed.manifest.files.find(item => item.file_id === docs[0]?.file_id)
    if (docs.length !== 1 || !file || !id.test(file.file_id)) throw new Error('创意视频业务文档未绑定到项目修订。')
    const update = p.request.changes.upsert_files?.[0]
    if (update && (file.path !== update.path || file.role !== update.role ||
        (!p.request.changes.set_domain_documents && file.file_id !== update.file_id))) fail()
    ensureCurrent(p)
    const read = object(await sdk.capabilities.call('artifact.read', {
      mode: 'metadata', content_ref: file.content_ref,
      access: { project_id: projectID, project_revision_id: committed.revision_id },
    } as unknown as Json))
    const version = object(read.version)
    if (version.sha256 !== p.document_sha256 || version.store_id !== file.content_ref.store_id ||
        version.artifact_id !== file.content_ref.artifact_id || version.version_id !== file.content_ref.version_id) fail()
    ensureCurrent(p)
    storage.removeItem(key)
    if (storage.getItem(key) !== null) throw Error('提交已完成，但恢复记录未能清除；请刷新后核对修订。')
    return committed
  }
  async function resume(opened?: ProjectOpen): Promise<ProjectOpen> {
    if (working) throw Error('已有保存正在进行。')
    working = true
    try {
      const p = load()
      if (!p) throw Error('没有待恢复的提交。')
      const hash = p.version === 2 ? await editHash(p.request) : await digest(JSON.stringify(p.request))
      if (hash !== p.request_sha256) fail()
      ensureCurrent(p)
      const response = await sdk.app.request({ path: '/api/v1/project/commit_status', method: 'POST',
        body: { project_id: projectID, commit_id: p.request.commit_id } })
      ensureCurrent(p)
      const receipt = object(response.data)
      if (response.status === 200) {
        if (p.version === 2 && receipt.request_sha256 !== hash) fail()
        if (receipt.state !== 'committed') throw Error('原保存尚未成功，请核对项目修订。')
        return await verify(p, result(receipt.result, projectID))
      }
      if (response.status !== 404 || receipt.code !== 'NOT_FOUND') throw Error('原提交状态未确认，已保留保存记录。')
      if (p.version === 2) return await verify(p, await send(p))
      // Legacy Dashboard writes used an unavailable route. Convert only an
      // explicitly resumed, unreceived document on its original revision.
      const text = p.request.changes.upsert_files?.[0]?.text
      if (!opened || p.phase !== 'write' || !text || opened.revision_id !== p.request.expected_revision_id ||
          (opened.head_revision_id && opened.head_revision_id !== opened.revision_id) || await digest(text) !== p.document_sha256)
        throw Error('旧保存需要核对原修订，记录已保留。')
      const next = await prepare(opened, text)
      ensureCurrent(p)
      store(next)
      return await verify(next, await send(next))
    } finally { working = false }
  }
  async function beginDocument(opened: ProjectOpen, document: Record<string, unknown>) {
    live()
    if (working || load()) throw Error('已有待确认的提交，请先恢复原提交。')
    working = true
    try {
      const pending = await prepare(opened, JSON.stringify(document))
      if (load()) throw Error('已有待确认的提交，请先恢复原提交。')
      store(pending)
      return await verify(pending, await send(pending))
    } finally { working = false }
  }
  async function begin(opened: ProjectOpen, original: Record<string, unknown> | undefined, direction: string, goal: string, brief: { client: string; audience: string; message: string; action: string }, musicSource: CreativeMusicSource | null) {
    return beginDocument(opened, creativeDraft(direction, goal, brief, musicSource, original))
  }
  return { begin, beginDocument, resume, pending: load }
}
