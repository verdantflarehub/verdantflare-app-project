import { callTool, MCPRequestError } from './mcp.ts'
import { fixedMedia, forgetFixedMedia } from './media-descriptor.ts'
import { ProjectReads } from './project-reads.ts'

export * from './project-content.ts'
export type { AssetRef as AssetReference } from './project-content.ts'
import { parseProjectContent, type ContentRef, type ProjectFile, type ProjectOpen, type ProjectContent } from './project-content.ts'
export interface Download { version: ContentRef & { mime: string; size: number; sha256: string }; content_path: string; representation?: { mime: string; size: number; sha256: string } }
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
export function isProjectID(value: string): boolean { return uuid.test(value) }
export function readerError(error: unknown): string {
  if (error instanceof MCPRequestError && error.status === 401) return '当前会话已失效，请登录后重试。'
  if (error instanceof MCPRequestError && error.status === 403) return '当前账号没有读取此内容的权限。'
  return error instanceof Error ? error.message : '内容暂不可用，请重试。'
}

/** The SDK binds this opaque handle to its current session and fixed ContentRef. */
export function controlledContentPath(path: string): string {
  const fail = (): never => { throw new Error('媒体读取地址与当前项目不匹配。') }
  const uuid4 = '[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}'
  if (!new RegExp(`^/studio/dashboards/${uuid4}/content/${uuid4}$`).test(path) && !/^\/studio\/media\/[a-f0-9]{64}\/[a-f0-9]{64}\/(?:original-v1|thumbnail-(?:320|640)-v(?:1|2)|poster-(?:320|640)-v1)$/.test(path)) fail()
  const url = new URL(path, location.origin)
  if (url.origin !== location.origin || url.pathname !== path || url.search || url.hash) fail()
  return url.pathname
}

export async function verifiedMediaBlob(response: Response, version: {size:number;sha256:string}, mime:string) {
  if (!response.body) throw new Error('媒体没有可读取的内容。')
  const stream = response.body.getReader(), chunks: BlobPart[] = []
  let size = 0
  try {
    for (;;) {
      const { done, value } = await stream.read()
      if (done) break
      size += value.byteLength
      if (size > version.size || size > 128 * 1024 * 1024) { await stream.cancel(); throw new Error('媒体大小与声明不匹配。') }
      chunks.push(new Uint8Array(value))
    }
  } finally { stream.releaseLock() }
  const blob = new Blob(chunks, { type: mime })
  if (blob.size !== version.size) throw new Error('媒体未完整读取，请重试。')
  const digest = await crypto.subtle.digest('SHA-256', await blob.arrayBuffer())
  if (Array.from(new Uint8Array(digest), n => n.toString(16).padStart(2, '0')).join('') !== version.sha256) throw new Error('媒体内容校验失败，请重试。')
  return blob
}

export class ProjectReader {
  project: ProjectOpen | null = null
  content: ProjectContent | null = null
  private disposed = false
  private controller = new AbortController()
  private documents = new Map<string, Promise<{ text: string; mime: string }>>()
  private reads = new ProjectReads(error => error instanceof MCPRequestError && [404, 429, 502, 503, 504].includes(error.status))
  private downloads = new Map<string, Promise<Download>>()
  private thumbnails = new Map<string, Promise<string>>()
  private blobs = new Map<string, Promise<string>>()
  private urls = new Set<string>()
  constructor(readonly projectID: string, readonly revisionID?: string) {}
  private active() { if (this.disposed) throw new Error('项目已切换。') }
  async load(): Promise<void> {
    if (!isProjectID(this.projectID) || (this.revisionID && !isProjectID(this.revisionID))) throw new Error('项目地址无效。')
    const args: Record<string, string> = { project_id: this.projectID }
    if (this.revisionID) args.revision_id = this.revisionID
    const project = await callTool<ProjectOpen>('project.open', args, this.projectID)
    this.active()
    if (project.project_id !== this.projectID || !isProjectID(project.revision_id) || (this.revisionID && project.revision_id !== this.revisionID) || !Array.isArray(project.manifest?.files) || !Array.isArray(project.manifest?.domain_documents)) throw new Error('项目修订返回内容不正确。')
    if (typeof project.manifest.name !== 'string' || typeof project.manifest.category !== 'string' || new Set(project.manifest.files.map(f => f.file_id)).size !== project.manifest.files.length) throw new Error('项目文件清单不正确。')
    if (project.manifest.asset_refs != null && (!Array.isArray(project.manifest.asset_refs) || project.manifest.asset_refs.length > 10000 || project.manifest.asset_refs.some(ref => !isProjectID(ref.asset_id) || !isProjectID(ref.asset_version_id) || typeof ref.purpose !== 'string'))) throw new Error('项目资产引用不正确。')
    if (project.head_revision_id !== undefined && !isProjectID(project.head_revision_id)) throw new Error('项目最新修订信息不正确。')
    if (project.parent_revision_id !== undefined && project.parent_revision_id !== '' && !isProjectID(project.parent_revision_id)) throw new Error('项目父修订信息不正确。')
    if (project.can_write !== undefined && typeof project.can_write !== 'boolean') throw new Error('项目权限信息不正确。')
    this.project = project
    const documents = project.manifest.domain_documents.filter(d => d.document_type === 'project-content')
    if (documents.length > 1) throw new Error('当前修订包含重复的项目业务文档。')
    if (!documents.length) return
    const read = await this.document(documents[0].file_id)
    this.content = parseProjectContent(read.text, project)
  }
  file(id: string): ProjectFile {
    this.active()
    const file = this.project?.manifest.files.find(f => f.file_id === id)
    if (!file || !isProjectID(file.file_id) || !file.content_ref || ![file.content_ref.store_id, file.content_ref.artifact_id, file.content_ref.version_id].every(isProjectID)) throw new Error('文件不在当前项目修订中。')
    return file
  }
  private access() { return { project_id: this.projectID, project_revision_id: this.project!.revision_id } }
  async document(id: string): Promise<{ text: string; mime: string }> {
    this.active()
    this.file(id)
    if (!this.documents.has(id)) {
      const promise = this.readDocument(id).catch(error => { this.documents.delete(id); throw error })
      this.documents.set(id, promise)
    }
    return this.documents.get(id)!
  }
  private async readDocument(id: string): Promise<{ text: string; mime: string }> {
    this.active()
    const dl = await this.download(id)
    const v = dl.version
    if (v.size > 4 * 1024 * 1024) throw new Error('资料正文过大，请下载查看。')
    const response = await this.reads.run(() => this.fetchOriginal(id, dl))
    if (!response.ok) throw new MCPRequestError('资料读取失败，请重试。', response.status)
    const buf = await response.arrayBuffer()
    this.active()
    if (buf.byteLength !== v.size || buf.byteLength > 4 * 1024 * 1024) throw new Error('资料正文不完整。')
    const hash = await crypto.subtle.digest('SHA-256', buf)
    this.active()
    if (Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('') !== v.sha256) throw new Error('资料内容校验失败。')
    return { text: new TextDecoder('utf-8', { fatal: true }).decode(buf), mime: v.mime.split(';')[0].trim().toLowerCase() }
  }
  private fetchContent(path: string) {
    return fetch(path, { credentials: 'same-origin', cache: path.startsWith('/studio/media/') ? 'default' : 'no-store', redirect: 'error', signal: this.controller.signal })
  }

  // Only prepare a descriptor for an unambiguous deep link. Never fetch the movie before play.
  private selectedMovie?: string
  prepareShot(shot: string) {
    this.selectedMovie = undefined
    if (!shot || this.disposed) return
    const takes = this.content?.creative_video?.takes.filter(take => take.shot_key === shot)
    if (takes?.length !== 1 || !takes[0].file_id || takes[0].status === 'rejected' || takes[0].status === 'failed') return
    // download() caches the in-flight descriptor and evicts a failed lookup. The player
    // still handles the actual download, integrity check, retry and error display.
    this.selectedMovie = takes[0].file_id
    void this.download(takes[0].file_id).catch(() => {})
  }
  async download(id: string): Promise<Download> {
    this.active()
    if (!this.downloads.has(id)) {
      const file = this.file(id)
      const promise = this.reads.run(() => this.describeOriginal(id)).catch(error => { this.downloads.delete(id); throw error })
      this.downloads.set(id, promise)
    }
    return this.downloads.get(id)!
  }
  // Every explicit export needs a current grant, even after previewing.
  async downloadOriginal(id: string, signal?: AbortSignal): Promise<Download> {
    return this.reads.run(() => this.describeOriginal(id, true), 0, () => !signal?.aborted)
  }
  private async describeOriginal(id: string, fresh = false): Promise<Download> {
    const file = this.file(id)
    const lookup = () => callTool<Download>('artifact.read', { mode: 'download', content_ref: file.content_ref, access: this.access(), representation: 'original-v1' }, this.projectID)
    const read = await (fresh ? lookup() : fixedMedia<Download>([this.access(), file.content_ref, 'original-v1'], lookup))
    this.validateDescriptor(read, file.content_ref)
    return { ...read, content_path: controlledContentPath(read.content_path) }
  }
  private validateDescriptor(read: Download, ref: ContentRef) {
    this.active()
    if (!read.version || typeof read.version.mime !== 'string' || !Number.isSafeInteger(read.version.size) || read.version.size < 0 || !/^[a-f0-9]{64}$/.test(read.version.sha256) || typeof read.content_path !== 'string') throw new Error('媒体信息不完整。')
    if (read.version.store_id !== ref.store_id || read.version.artifact_id !== ref.artifact_id || read.version.version_id !== ref.version_id) throw new Error('媒体版本与当前项目不匹配。')
  }
  private async fetchOriginal(id: string, read: Download): Promise<Response> {
    let response = await this.fetchContent(read.content_path)
    if (response.status === 404) {
      forgetFixedMedia()
      this.downloads.delete(id)
      const fresh = await this.describeOriginal(id)
      if (fresh.version.sha256 !== read.version.sha256 || fresh.version.size !== read.version.size || fresh.version.mime !== read.version.mime) throw new Error('固定媒体信息发生变化。')
      this.downloads.set(id, Promise.resolve(fresh))
      response = await this.fetchContent(fresh.content_path)
    }
    return response
  }
  thumbnail(id: string, edge: 320 | 640, eligible: () => boolean = () => true) { return this.preview(id, edge, 'thumbnail', eligible) }
  poster(id: string, edge: 320 | 640, eligible: () => boolean = () => true) { return this.preview(id, edge, 'poster', eligible) }
  private async preview(id: string, edge: 320 | 640, kind: 'thumbnail' | 'poster', eligible: () => boolean = () => true): Promise<string> {
    this.active()
    const file = this.file(id), cacheKey = `${id}:${kind}:${edge}`
    if (!this.thumbnails.has(cacheKey)) {
      const promise = this.reads.run(async () => {
        const representation = `${kind}-${edge}-${kind === 'thumbnail' ? 'v2' : 'v1'}`
        const dl = await fixedMedia<Download>([this.access(), file.content_ref, representation], () => callTool<Download>('artifact.read', {
          mode: 'download', content_ref: file.content_ref, access: this.access(), representation,
        }, this.projectID))
        this.validateDescriptor(dl, file.content_ref)
        if (!eligible()) throw new DOMException('素材已离开可视范围。', 'AbortError')
        const path = controlledContentPath(dl.content_path)
        const response = await this.fetchContent(path)
        if (!response.ok) { if (response.status === 404) forgetFixedMedia(); throw new MCPRequestError('缩略图暂不可用。', response.status) }
        if (response.headers.get('Content-Type')?.split(';')[0] !== 'image/webp') throw new Error('缩略图格式不正确。')
        const bytes = await response.arrayBuffer()
        if (!bytes.byteLength || bytes.byteLength > 4 * 1024 * 1024) throw new Error('缩略图大小不正确。')
        this.active()
        const url = URL.createObjectURL(new Blob([bytes], { type: 'image/webp' })); this.urls.add(url)
        return url
      }, 1, eligible, false).catch(error => { this.thumbnails.delete(cacheKey); throw error })
      this.thumbnails.set(cacheKey, promise)
    }
    return this.thumbnails.get(cacheKey)!
  }
  private async streamingSource(read: Download): Promise<string | null> {
    // Studio verifies the original against the granted SHA-256 at cache fill and
    // rechecks access and integrity on each range. Legacy session URLs still use blobs.
    const path = controlledContentPath(read.content_path)
    if (!path.startsWith('/studio/media/') || !path.endsWith('/original-v1')) return null
    const head = await fetch(path, {
      method: 'HEAD', credentials: 'same-origin', redirect: 'error', cache: 'no-store', signal: this.controller.signal
    })
    this.active()
    if (head.status === 401 || head.status === 403) throw new MCPRequestError('视频读取权限已失效。', head.status)
    if (head.status !== 200 || head.headers.get('Accept-Ranges') !== 'bytes') return null
    const tag = head.headers.get('ETag')
    const length = head.headers.get('Content-Length')
    if (!tag || !length) return null
    if (tag !== '"' + read.version.sha256 + '"' || length !== String(read.version.size)
        || head.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase() !== 'video/mp4') {
      throw new Error('视频版本、长度或类型不匹配。')
    }
    return new URL(path, location.origin).href
  }

  async media(id: string, kind: 'image' | 'audio' | 'video'): Promise<string> {
    const read = await this.download(id)
    const mime = read.version.mime.split(';')[0].trim().toLowerCase()
    const supported = { image: ['image/png', 'image/jpeg', 'image/webp', 'image/gif'], audio: ['audio/mpeg', 'audio/mp3', 'audio/wav', 'audio/x-wav', 'audio/flac', 'audio/ogg', 'audio/mp4'], video: ['video/mp4', 'video/webm', 'video/ogg'] }
    if (!supported[kind].includes(mime)) throw new Error('文件格式不支持此类预览。')
    if (read.version.size > 128 * 1024 * 1024) throw new Error('文件超过浏览器预览大小，请下载查看。')
    if (!this.blobs.has(id)) {
      const promise = this.reads.run(async () => {
        if (this.selectedMovie === id && mime === 'video/mp4') {
          const url = await this.streamingSource(read)
          if (url) return url
        }
        const response = await this.fetchOriginal(id, read)
        if (!response.ok) throw new MCPRequestError('媒体读取失败，请重试。', response.status)
        const blob = await verifiedMediaBlob(response, read.version, mime)
        this.active()
        const url = URL.createObjectURL(new Blob([blob], { type: mime })); this.urls.add(url); return url
      }).catch(error => { this.blobs.delete(id); throw error })
      this.blobs.set(id, promise)
    }
    return this.blobs.get(id)!
  }
  dispose() { this.disposed = true; this.reads.dispose(); this.controller.abort(); this.urls.forEach(url => URL.revokeObjectURL(url)); this.urls.clear(); this.blobs.clear(); this.thumbnails.clear(); this.downloads.clear(); this.documents.clear() }
}
