import { savedSample } from './shot-samples.ts'
import { savedCut, orderedSplice, type ShotSplice } from './drama-cut-review.ts'
import { orderedLook, verifyLook, type LookEdit } from './shot-looks.ts'
import { accessStatus } from './client.ts'
import {isManuscript,manuscriptID} from './manuscript.ts'
import { dramaField, orderedDramaEdit, type DramaTextEdit } from './drama-edit.ts'
import type { AppSDK, Context, Json } from './types.ts'
import { commitID, type RecoveryStorage } from './asset-import.ts'
import { parseProjectContent, type ProjectOpen } from './project-content.ts'

import { filmFrameKey, workbench, orderWorkbench, verifyWorkbench, type WorkbenchChange } from './workbench.ts'

export const exportAspects = { original:'原画幅', landscape:'横版 16:9', portrait:'竖版 9:16', square:'方形 1:1' } as const
export type ExportAspect = keyof typeof exportAspects
export type MVAudioChange = { project_id: string; object: string; from_revision_id: string; to_revision_id: string }
export interface EditChanges {
  set_shot_frame?: {object:string;file_id:string;version_id:string}
  replace_shot?: ShotSplice
  set_mv_audio?: MVAudioChange
  creative_export?: { edit_key: string; aspect: ExportAspect }
  workbench?: WorkbenchChange[]
  set_score_source?: { key: string; project_id: string; revision_id: string; song_key: string }
  set_shot_look?: LookEdit
  set_drama_text?: DramaTextEdit
  set_metadata?: { name: string }
  upsert_files?: { file_id: string; path: string; role: string; text: string; mime: 'application/json' }[]
  set_domain_documents?: { document_type: string; file_id: string }[]
}
export interface EditRequest { project_id: string; expected_revision_id: string; commit_id: string; changes: EditChanges }
export interface EditRecord { request: EditRequest; requestHash: string }
export type EditState = 'unknown' | 'preparing' | 'committed' | 'conflict' | 'failed'
const identity = (c: Readonly<Context>) => JSON.stringify([c.userId, c.organizationId, c.stationId, c.appId, c.installationId, c.contextRevision])
const validID = (id: unknown) => typeof id === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(id)
const fail = (message: string): never => { throw new Error(message) }
const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T
function recoveryKey(context: Readonly<Context>, projectID: string) {
  return 'project.edit.v1:' + JSON.stringify([context.userId, context.organizationId, context.stationId, context.installationId, projectID])
}
/** A pending save stays reachable after its successful commit makes the displayed revision historical. */
export function hasProjectEditRecovery(context: Readonly<Context>, storage: RecoveryStorage, projectID: string): boolean {
  if (context.appId !== 'project' || !validID(projectID)) return false
  try { return storage.getItem(recoveryKey(context, projectID)) !== null } catch { return true }
}
/** Match Go CommitRequest / Changes field order and escaping for exact recovery. */
export function orderedEdit(request: EditRequest): EditRequest {
  const c = request.changes
  if (!validID(request.project_id) || !validID(request.expected_revision_id) || !validID(request.commit_id) || !c || Object.keys(request).some(k => !['project_id', 'expected_revision_id', 'commit_id', 'changes'].includes(k)) || Object.keys(c).some(k => !['set_shot_frame','replace_shot', 'set_mv_audio', 'creative_export', 'workbench', 'set_metadata', 'upsert_files', 'set_domain_documents', 'set_drama_text', 'set_shot_look', 'set_score_source'].includes(k))) fail('保存请求不完整。')
  const changes: EditChanges = {}
  if ('set_shot_frame' in c) {
    const op=c.set_shot_frame
    if (!op || Object.keys(c).length!==1 || Object.keys(op).sort().join(',')!=='file_id,object,version_id' ||
        typeof op.object!=='string' || !filmFrameKey.test(op.object) && !/^frame(\/[a-zA-Z0-9_-]{1,64}){3}$/.test(op.object) || !validID(op.file_id) || !validID(op.version_id))
      return fail('请核对分镜和所选图片。')
    changes.set_shot_frame={object:op.object,file_id:op.file_id,version_id:op.version_id}
  }
  if ('replace_shot' in c) {
    if (!c.replace_shot || Object.keys(c).length!==1) return fail('请单独确认补拍区间。')
    changes.replace_shot = orderedSplice(c.replace_shot)
  }
  if ('set_mv_audio' in c) {
    const a = c.set_mv_audio
    if (!a || Object.keys(c).length !== 1 || Object.keys(a).sort().join(',') !== 'from_revision_id,object,project_id,to_revision_id' ||
        !validID(a.project_id) || a.project_id === request.project_id || !validID(a.from_revision_id) || !validID(a.to_revision_id) ||
        a.from_revision_id === a.to_revision_id || typeof a.object !== 'string' || !/^[A-Za-z0-9_-]{1,128}(\/[A-Za-z0-9_-]{1,128}){0,4}$/.test(a.object))
      return fail('请核对原曲和新选用的音源。')
    changes.set_mv_audio = { project_id: a.project_id, object: a.object, from_revision_id: a.from_revision_id, to_revision_id: a.to_revision_id }
  }
  if ('creative_export' in c) {
    const op = c.creative_export
    if (!op || Object.keys(c).length !== 1 || Object.keys(op).sort().join(',') !== 'aspect,edit_key' ||
        typeof op.edit_key !== 'string' || !/^[a-zA-Z0-9_-]{1,96}$/.test(op.edit_key) ||
        typeof op.aspect !== 'string' || !Object.hasOwn(exportAspects, op.aspect)) return fail('请核对剪辑和输出画幅。')
    changes.creative_export = { edit_key: op.edit_key, aspect: op.aspect }
  }
  if ('workbench' in c) {
    if (Object.keys(c).length!==1 || !c.workbench) return fail('工作台不能与其他修改同时提交。')
    changes.workbench = orderWorkbench(c.workbench)
  }
  if ('set_score_source' in c) {
    const src = c.set_score_source
    if (!src || Object.keys(c).length !== 1 || Object.keys(src).sort().join(',') !== 'key,project_id,revision_id,song_key' ||
        !validID(src.project_id) || src.project_id === request.project_id || !validID(src.revision_id) ||
        ![src.key,src.song_key].every(key => typeof key === 'string' && /^[a-zA-Z0-9_-]+$/.test(key))) throw Error('配乐来源不完整。')
    changes.set_score_source = { key:src.key, project_id:src.project_id, revision_id:src.revision_id, song_key:src.song_key }
  }
  if ('set_shot_look' in c) {
    if (!c.set_shot_look || Object.keys(c).length !== 1) fail('造型须单独确认。')
    changes.set_shot_look = orderedLook(c.set_shot_look!)
  }
  if ('set_drama_text' in c) {
    if (!c.set_drama_text || Object.keys(c).length !== 1) fail('一次只能修改一个对象。')
    changes.set_drama_text = orderedDramaEdit(c.set_drama_text!)
  }
  if (c.set_metadata) {
    const name = c.set_metadata.name
    if (Object.keys(c.set_metadata).length !== 1 || typeof name !== 'string' || !name.trim() || [...name].length > 256 || /[\ud800-\udfff]/u.test(name)) fail('请填写 1 至 256 个字符的名称。')
    changes.set_metadata = { name }
  }
  if (c.upsert_files) {
    if (c.upsert_files.length !== 1) fail('每次只能保存一份业务文档。')
    changes.upsert_files = c.upsert_files.map(f => {
      if (Object.keys(f).sort().join(',') !== 'file_id,mime,path,role,text' || !validID(f.file_id) || typeof f.path !== 'string' || typeof f.role !== 'string' || typeof f.text !== 'string' || f.mime !== 'application/json') fail('业务文档保存请求不完整。')
      return { file_id: f.file_id, path: f.path, role: f.role, text: f.text, mime: f.mime }
    })
  }
  if (c.set_domain_documents) {
    if (!c.upsert_files || !Array.isArray(c.set_domain_documents)) fail('业务文档关联不完整。')
    changes.set_domain_documents = c.set_domain_documents.map(d => {
      if (Object.keys(d).sort().join(',') !== 'document_type,file_id' || typeof d.document_type !== 'string' || !validID(d.file_id)) fail('业务文档关联不完整。')
      return { document_type: d.document_type, file_id: d.file_id }
    })
  }
  if (!changes.set_shot_frame && !changes.replace_shot && !changes.set_mv_audio && !changes.creative_export && !changes.workbench && !changes.set_score_source && !changes.set_shot_look && !changes.set_drama_text && !changes.set_metadata && !changes.upsert_files) fail('没有可保存的修改。')
  const result = { project_id: request.project_id, expected_revision_id: request.expected_revision_id, commit_id: request.commit_id, changes }
  if (new TextEncoder().encode(JSON.stringify(result)).length > 1024 * 1024) fail('修改超过单次保存大小，请缩短内容。')
  return result
}
export async function editHash(request: EditRequest): Promise<string> {
  const raw = JSON.stringify(orderedEdit(request)).replace(/[<>&\u2028\u2029]/g, c => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'))
  return [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(raw)))].map(b => b.toString(16).padStart(2, '0')).join('')
}
export function contentChanges(project: ProjectOpen, text: string): EditChanges {
  const doc = project.manifest.domain_documents.find(d => d.document_type === 'project-content')
  const file = doc ? project.manifest.files.find(f => f.file_id === doc.file_id) : undefined
  if (doc && !file) fail('业务文档不在当前修订中。')
  const fileID = file?.file_id || commitID()
  return { upsert_files: [{ file_id: fileID, path: file?.path || 'project-content.json', role: file?.role || 'domain', text, mime: 'application/json' }], ...(!doc ? { set_domain_documents: [...project.manifest.domain_documents, { document_type: 'project-content', file_id: fileID }] } : {}) }
}
/** Recovery validates the persisted operation, even when reopened from another editor. */
export async function verifyEditReadback(request: EditRequest, project: ProjectOpen, document: (id: string) => Promise<{ text: string }>, sourceId?:string): Promise<void> {
  if (project.project_id !== request.project_id) fail('保存回读项目不匹配。')
  if (request.changes.set_metadata && project.manifest.name !== request.changes.set_metadata.name) fail('名称保存回读不匹配。')
  if (request.changes.workbench) {
    if (project.parent_revision_id!==request.expected_revision_id) fail('项目修订已改变。')
    verifyWorkbench(project, request.changes.workbench, request.commit_id)
    const [op] = request.changes.workbench
    if (op?.field === 'selected' && op.action === 'edit' && op.value && op.object.startsWith('shot/')) {
      const row = workbench(project)[op.object]
      const version = row.selected.file_version
      if (version && row.generation?.candidate_inputs?.[version]?.includes('|' + op.object + '|')) {
        const doc = project.manifest.domain_documents.find(d => d.document_type === 'project-content')
        if (!doc || !project.manifest.files.some(f => f.file_id === op.value && f.content_ref.version_id === version) ||
            !savedSample(parseProjectContent((await document(doc.file_id)).text,project),op.object,op.value,request.commit_id))
          fail('本镜选用与剪辑来源不一致，请核对原提交。')
      }
    }
  }
  const audio = request.changes.set_mv_audio
  if (audio) {
    const m = project.manifest
    const src = m.extensions?.['studio.source_work'] as { project_id: string; object: string; revision_id: string } | undefined
    if (project.parent_revision_id !== request.expected_revision_id || m.category !== 'creative_video' || m.extensions?.['studio.production_format'] !== 'mv' ||
        src?.project_id !== audio.project_id || src.object !== audio.object || src.revision_id !== audio.to_revision_id)
      fail('本片音源与确认的版本不匹配，请核对原提交。')
    const doc = m.domain_documents.find(d => d.document_type === 'project-content')
    if (doc) {
      const fixed = parseProjectContent((await document(doc.file_id)).text, project).creative_video?.music_source
      if (fixed?.kind !== 'project_file' || fixed.project_id !== audio.project_id || fixed.revision_id !== audio.to_revision_id)
        fail('任务书音源与本片不一致。')
    }
  }
  const output = request.changes.creative_export
  if (output) {
    const doc = project.manifest.domain_documents.find(d => d.document_type === 'project-content')
    if (!doc || project.parent_revision_id !== request.expected_revision_id) return fail('导出依据的修订不一致。')
    const film = parseProjectContent((await document(doc.file_id)).text, project).creative_video
    const pack = film?.packages.find(v => v.key === request.commit_id && v.edit_key === output.edit_key && v.variant_key === request.commit_id)
    const variant = film?.delivery_variants.find(v => v.key === request.commit_id && v.edit_key === output.edit_key)
    const file = project.manifest.files.find(f => f.file_id === pack?.media_file_id)
    if (!variant || pack?.state !== 'candidate' || !file || file.role !== 'video' ||
        file.path !== 'Production/Edits/' + request.commit_id + '/' + output.aspect + '.mp4') fail('成片与原剪辑或画幅不匹配。')
  }
  const edit = request.changes.set_drama_text
  const source = request.changes.set_score_source
  const look = request.changes.set_shot_look
  const splice = request.changes.replace_shot
  const frame=request.changes.set_shot_frame
  if (edit || source || look || splice || frame) {
    const doc = project.manifest.domain_documents.find(d => d.document_type === 'project-content')
    if (!doc || project.parent_revision_id !== request.expected_revision_id) fail('保存回读的修订与原稿不匹配。')
    const content = parseProjectContent((await document(doc!.file_id)).text, project)
    const body = content.ai_short_drama
    if (!body && !frame)fail('保存回读的对象或正文不匹配。')
    if(frame) {
      const [,episode,scene,shot]=frame.object.split('/')
      const actual=filmFrameKey.test(frame.object)
        ? content.creative_video?.shots.find(s=>s.key===episode)?.storyboard_file_id ??
          content.video?.storyboards.find(s=>s.key===episode)?.image_file_id
        : body?.episodes.find(e=>e.key===episode)?.scenes.find(s=>s.key===scene)?.shots.find(s=>s.key===shot)?.image_file_id
      const choice=workbench(project)[frame.object]?.adopted
      if(actual!==frame.file_id || !choice?.human || choice.version!==request.commit_id ||
         choice.value!==frame.file_id || choice.file_version!==frame.version_id ||
         !project.manifest.files.some(f=>f.file_id===frame.file_id && f.content_ref.version_id===frame.version_id))
        return fail('回读的分镜与选用图片不一致。')
    } else if (splice) {
      const delivery = body!.deliverables.find(d => d.key === request.commit_id)
      const cut = delivery && savedCut(delivery, new Map(project.manifest.files.map(f => [f.file_id,f])))
      if (!cut?.timeline || delivery?.review.state !== 'unreviewed') return fail('没有读到新试剪。')
      const line = JSON.parse((await document(cut.timeline)).text)
      if (line.edit_id !== request.commit_id || line.basis_revision_id !== request.expected_revision_id ||
          JSON.stringify(orderedSplice(line.replace_shot)) !== JSON.stringify(orderedSplice(splice))) fail('回读的替换区间与补拍原片不一致。')
    }
    else if(look){
      verifyLook(body!,look,request.commit_id)
      if(look.default && look.image){
        const pin=workbench(project)[look.image.object]?.adopted
        const purpose='drama/globals/'+look.material+'/'+look.state+'/image'
        const files=project.manifest.selections?.find(s=>s.purpose===purpose)?.file_ids
        if(!pin?.human || pin.version!==request.commit_id || pin.value!==look.image.file_id ||
           pin.file_version!==look.image.version_id || files?.length!==1 || files[0]!==pin.value)
          fail('默认图和项目清单不一致。')
      }
    }
    else if(source){
      const cues = body!.globals.filter(g => g.kind==='music' && g.key===source.key)
      const pinned = cues[0]?.music_source
      if (cues.length!==1 || pinned?.project_id!==source.project_id || pinned.revision_id!==source.revision_id ||
          pinned.song_key!==source.song_key) fail('配乐来源回读不一致。')
    }else if(!edit) throw Error('没有可核对的修改。')
    else if(edit.kind==='score'){
      const cue=body!.globals.filter(g=>g.kind==='music' && g.key===edit.key)
      const uses=body!.usages.filter(u=>u.global_key===edit.key)
      const scope=uses[0]?.target
      if(edit.key!=='score_'+request.commit_id.replaceAll('-','')||cue.length!==1||cue[0].name!==edit.text||
        uses.length!==(edit.episode?1:0)||scope?.episode_key!==edit.episode||scope?.scene_key!==edit.scene||scope?.shot_key)
        fail('配乐名称或使用范围回读不一致。')
    }else if(isManuscript(edit)){
      const id=manuscriptID(body!,project,edit)
      if(!id||id!==sourceId||(await document(id)).text!==edit.text)fail('保存回读的原稿不匹配。')
    }else if(dramaField(body!,edit,request.commit_id)!==edit.text)fail('保存回读的对象或正文不匹配。')
  }
  const saved = request.changes.upsert_files?.[0]
  if (saved) {
    const doc = project.manifest.domain_documents.find(d => d.document_type === 'project-content')
    if (!doc || (await document(doc.file_id)).text !== saved.text) fail('业务内容保存回读不匹配。')
  }
}
/**
 * 写真集单本上限（99 张）由服务端以 `INVALID_ARGUMENT` 拒绝，`details.path` 指向 `character.extensions[]`。
 * 该拒绝是确定结果，原样展示服务端 `details.reason`，不归并为“未确认保存结果”。
 */
export function albumLimitRejection(data: unknown): string | undefined {
  if (!data || typeof data !== 'object' || Array.isArray(data)) return
  const body = data as Record<string, unknown>, details = body.details
  if (body.code !== 'INVALID_ARGUMENT' || !details || typeof details !== 'object' || Array.isArray(details)) return
  const { path, reason } = details as Record<string, unknown>
  if (typeof path !== 'string' || !/(^|[/.])extensions([/.[]|$)/.test(path) || typeof reason !== 'string' || !reason.trim() || reason.length > 512) return
  return reason
}
export function createProjectEditor(sdk: AppSDK, storage: RecoveryStorage, projectID: string, scope: 'edit' | 'export' = 'edit') {
  const context = sdk.context.get(), initial = identity(context)
  if (context.appId !== 'project' || !validID(projectID)) fail('项目地址无效。')
  const key = recoveryKey(context, projectID) + (scope === 'export' ? ':export' : '')
  let disposed = false, hidden = false, working = false, state: EditState = 'unknown'
  const controllers = new Set<AbortController>()
  function live() { if (disposed || identity(sdk.context.get()) !== initial) fail('会话已变化，请重新打开项目。原保存记录已保留。') }
  function read(): EditRecord | undefined {
    try {
      const raw = storage.getItem(key)
      if (!raw) return
      if (raw.length > 1024 * 1024 + 4096) fail('原保存记录过大。')
      const record = JSON.parse(raw) as EditRecord
      if (!record || Object.keys(record).sort().join(',') !== 'request,requestHash' || !/^[0-9a-f]{64}$/.test(record.requestHash) || record.request.project_id !== projectID) fail('原保存记录不完整。')
      if (!!record.request.changes.creative_export !== (scope === 'export')) fail('原操作与当前页面不匹配。')
      orderedEdit(record.request)
      return record
    } catch { return fail('无法读取原保存记录，请保留记录并检查本机存储。') }
  }
  let record = read()
  function dispose() { disposed = true; controllers.forEach(c => c.abort()); controllers.clear() }
  const stopContext = sdk.context.subscribe(c => { if (identity(c) !== initial) dispose() })
  const stopLifecycle = sdk.lifecycle.subscribe(event => { if (event === 'dispose') dispose(); else hidden = event === 'hidden' })
  async function exact() {
    live(); const saved = read()
    if (!record || !saved || JSON.stringify(saved) !== JSON.stringify(record) || await editHash(record.request) !== record.requestHash) fail('保存记录与原请求不一致，已停止操作。')
    live()
    if (JSON.stringify(read()) !== JSON.stringify(record)) fail('原保存记录已被其他页面修改。')
    return record!
  }
  async function request(operation: 'edit' | 'commit_status', body: Json) {
    live(); if (hidden) fail('页面已隐藏，请返回后恢复原保存。')
    const denied = () => Object.assign(new Error('没有保存权限，原请求已保留。'), {name:'ProjectAccessChanged'})
    const controller = new AbortController(); controllers.add(controller)
    try {
      const response = await sdk.app.request({ path: '/api/v1/project/' + operation, method: 'POST', body }, { signal: controller.signal })
      live()
      if (accessStatus(response) || accessStatus(response.data)) throw denied()
      if (response.status !== 200) {
        const code = response.data && typeof response.data === 'object' && !Array.isArray(response.data) ? response.data.code : ''
        if (operation === 'commit_status' && response.status===404 && code === 'NOT_FOUND' &&
            (record?.request.changes.set_shot_frame || record?.request.changes.replace_shot || record?.request.changes.set_mv_audio || record?.request.changes.upsert_files || record?.request.changes.creative_export || record?.request.changes.workbench || record?.request.changes.set_shot_look || record?.request.changes.set_drama_text || record?.request.changes.set_score_source)) {
          const error = new Error('未查到原提交，可使用相同的提交编号重试。')
          error.name = 'EditNotReceived'
          throw error
        }
        if (response.status === 422 && code === 'DUPLICATE_SCRIPT_DRAFT') {
          state = 'failed'
          fail('与同批稿件重复，未保存。可单独重试这一稿。')
        }
        if (code === 'REVISION_CONFLICT') state = 'conflict'
        else if (code === 'INVALID_ARGUMENT' || code === 'CONTENT_NOT_READY') state = 'failed'
        fail(code === 'REVISION_CONFLICT' ? '项目已更新，请保留输入，读取最新修订后重新保存。' : albumLimitRejection(response.data) || '未确认保存结果，请查询或恢复原保存。')
      }
      return response.data as unknown as Record<string, unknown>
    } catch (error) {
      if (accessStatus(error)) throw denied()
      throw error
    } finally { controllers.delete(controller) }
  }
  async function begin(revision: string, changes: EditChanges, explicitCommitId?: string) {
    if (!!changes.creative_export !== (scope === 'export')) fail('请从剪辑页生成成片。')
    live(); if (record || read() || working || hidden) fail('请先确认原保存结果。')
    working = true
    try {
      const request = orderedEdit({ project_id: projectID, expected_revision_id: revision, commit_id: explicitCommitId || commitID(), changes })
      const next = { request, requestHash: await editHash(request) }
      live(); if (hidden || read()) fail('请先确认原保存结果。')
      const raw = JSON.stringify(next)
      storage.setItem(key, raw)
      if (storage.getItem(key) !== raw) fail('无法保存恢复记录，本次未提交。')
      record = next; state = 'unknown'
    } finally { working = false }
  }
  function result(value: unknown): string {
    const v = value as { project_id?: unknown; revision_id?: unknown; manifest?: { project_id?: unknown } }
    if (!v || v.project_id !== projectID || v.manifest?.project_id !== projectID || !validID(v.revision_id)) fail('保存结果不匹配，请保留原请求并查询。')
    return v.revision_id as string
  }
  async function run(status: boolean, stale = false): Promise<{ state: EditState; revision?: string }> {
    if (working) fail('正在确认保存结果。')
    working = true
    try {
      const original = await exact()
      const response = await request(status ? 'commit_status' : 'edit', (status ? { project_id: projectID, commit_id: original.request.commit_id } : original.request) as unknown as Json)
      if (!status) { const revision = result(response); state = 'committed'; return { state, revision } }
      if (response.request_sha256 !== original.requestHash || !['preparing', 'committed', 'conflict', 'failed'].includes(String(response.state))) fail('保存状态与原请求不匹配。')
      const revision = response.state === 'committed' ? result(response.result) : undefined
      state = response.state as EditState
      return { state, revision }
    } catch(error) {
      // A confirmed revision change plus a definitive missing receipt rules
      // out retrying the original edit on the new head. Keep its archive.
      if(stale && status && error instanceof Error && error.name==='EditNotReceived')state='conflict'
      throw error
    } finally { working = false }
  }
  async function clearTerminal() {
    const original = await exact()
    if (working || !['committed', 'conflict', 'failed'].includes(state)) fail('保存结果尚未确认，请恢复原请求。')
    if (original.request.changes.workbench && state==='committed') {
      storage.removeItem(key)
      if (storage.getItem(key)!==null) fail('无法清理已结束记录。')
      record=undefined;state='unknown'
      return
    }
    const archive = key + ':' + original.request.commit_id, raw = JSON.stringify(original), old = storage.getItem(archive)
    if (old !== null && old !== raw) fail('原保存归档不一致。')
    storage.setItem(archive, raw)
    if (storage.getItem(archive) !== raw) fail('无法保留原保存记录。')
    storage.removeItem(key)
    if (storage.getItem(key) !== null) fail('无法清理已结束记录。')
    record = undefined; state = 'unknown'
  }
  return { begin, submit: () => run(false), status: (stale=false) => run(true,stale), clearTerminal, pending: () => record ? clone(record) : undefined, state: () => state, dispose: () => { dispose(); stopContext(); stopLifecycle() } }
}
