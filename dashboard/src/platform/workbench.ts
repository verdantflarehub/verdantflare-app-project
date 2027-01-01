import { shootingList } from './shot-order.ts'
import type { ProjectContent, ProjectOpen } from './project-content.ts'

// Saving a draft or a receipt changes the revision, but leaves the scene
// document intact. Remount the editor only when its actual source changes.
export function dramaDocumentVersion(project: ProjectOpen) {
  const { domain_documents, files } = project.manifest
  const doc = domain_documents?.find(d => d.document_type === 'project-content')
  return doc && files.find(f => f.file_id === doc.file_id)?.content_ref.version_id
}

// Lives only in the project page while its child views are suspended.
// Never persist an unsaved brief or pass it to a production operation.
export type WorkbenchDraft = {
  project: string
  object: string
  skill: string
  values: Record<string, string>
  bases: Record<string, string | undefined>
  files: Record<string, string | undefined>
}

export type WorkbenchChange = {
  object: string
  field: string
  action: 'attach' | 'edit' | 'draft' | 'keep' | 'adopt'
  base?: string
  value?: string
  suggestion?: string
  sha256?: string
  task_id?: string
}
export type Proposal = {
  id: string
  base: string
  reason: string
  impact: string
  value: string
  file_version?: string
}
export type WorkField = {
  value: string
  version: string
  human: boolean
  file_version?: string
  suggestions?: Proposal[]
  frame_history?: Record<string,string>
  original_history?: Record<string,string>
  candidate_inputs?: Record<string, string>
  verified_outputs?: string[]
}
export type Workbench = Record<string, Record<string, WorkField>>

export const originalVideoObject = 'video/original'
function originalKey(key: string) {
  return key === originalVideoObject || /^video\/original\/[0-9a-f]{64}$/.test(key)
}
export function originalFiles(board: Workbench) {
  const originals = new Set<string>()
  for (const [key, { reference }] of Object.entries(board)) {
    if (originalKey(key) && reference?.human && reference.file_version)
      originals.add(reference.value + '/' + reference.file_version)
  }
  return originals
}
// Current and earlier local imports are pinned independently of references and generated outputs.
export function shotOriginals(row?: Record<string, WorkField>): [string,string][] {
  const field=row?.imported_take
  if (!field?.human || !field.file_version || !field.value) return []
  return [[field.value,field.file_version], ...Object.entries(field.original_history ?? {})]
}
export const mvAudioObject = 'mv/soundtrack'
export function importedTrack(project: ProjectOpen) {
  if (
    project.manifest.category !== 'creative_video' ||
    project.manifest.extensions?.['studio.production_format'] !== 'mv'
  )
    return
  const track = workbench(project)[mvAudioObject]?.reference
  if (!track) return
  const file = project.manifest.files.find(
    (f) => f.file_id === track.value && f.content_ref.version_id === track.file_version,
  )
  if (
    !track.human ||
    !file ||
    mediaKind(file.path) !== 'audio' ||
    project.manifest.extensions?.['studio.source_work']
  )
    throw Error('本片音源与原件不一致。')
  return file
}

// A preview or a filename alone is never sufficient to identify a song.
export function selectedAudio(project: ProjectOpen, row?: Record<string, WorkField>) {
  const selected = row?.selected
  if (project.manifest.category !== 'music' || !selected?.human || !selected.value || !selected.file_version)
    return
  return project.manifest.files.find(
    (f) =>
      f.file_id === selected.value &&
      f.content_ref.version_id === selected.file_version &&
      mediaKind(f.path) === 'audio',
  )
}
export type WorkObject = {
  key: string
  name: string
  description?: string | null
  files: string[]
  formal?: boolean
  position?: Record<string, string>
}
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/
export const filmFrameKey = /^frame\/[a-zA-Z0-9_-]{1,128}$/
const objectKey = /^[A-Za-z0-9_-]{1,128}(\/[A-Za-z0-9_-]{1,128}){0,4}$/
const fieldKey = /^[a-z][a-z0-9_-]{0,63}$/
export function orderWorkbench(changes: WorkbenchChange[]): WorkbenchChange[] {
  if (!Array.isArray(changes) || !changes.length || changes.length > 128) throw Error('请检查修改数量。')
  const keys = new Set<string>()
  return changes.map((c) => {
    const { object, field, action, base, value, suggestion, sha256, task_id } = c
    const frameUpload = field === 'upload' && (filmFrameKey.test(object) || /^look((\/[a-zA-Z0-9_-]{1,128}){2}){1,2}$/.test(object) || /^frame(\/[A-Za-z0-9_-]{1,64}){3}$/.test(object))
    const original = field === 'imported_take' && /^(?:shot\/[a-zA-Z0-9_-]{1,96}|board\/[a-zA-Z0-9_-]{1,128}|shot(?:\/[a-zA-Z0-9_-]{1,64}){3})$/.test(object)
    const key = object + ':' + field
    if (
      keys.has(key) ||
      !objectKey.test(object) ||
      !fieldKey.test(field) ||
      field === 'original' ||
      (field === 'imported_take' && (action !== 'attach' || !original || changes.length !== 1)) ||
      !['attach', 'draft', 'edit', 'keep', 'adopt'].includes(action) ||
      (base !== undefined && !uuid.test(base)) ||
      Object.keys(c).some(
        (k) => !['object', 'field', 'action', 'base', 'value', 'suggestion', 'sha256', 'task_id'].includes(k),
      ) ||
      (action === 'attach'
        ? !value?.startsWith('vfa1_') ||
          !uuid.test(value.slice(5)) ||
          !sha256 ||
          !/^[a-f0-9]{64}$/.test(sha256) ||
          (!original && !frameUpload && !['reference', 'selected', 'candidate'].includes(field)) ||
          (field !== 'reference' && !frameUpload && !original) !== !!task_id ||
          suggestion !== undefined
        : sha256 !== undefined || task_id !== undefined) ||
      (action === 'attach' || action === 'edit' || action === 'draft'
        ? typeof value !== 'string' || /[\u0000\ud800-\udfff]/u.test(value) || suggestion !== undefined
        : !base || !suggestion || !uuid.test(suggestion) || value !== undefined)
    )
      throw Error('请检查修改对象和版本。')
    keys.add(key)
    return {
      object,
      field,
      action,
      ...(base ? { base } : {}),
      ...(value !== undefined ? { value } : {}),
      ...(suggestion ? { suggestion } : {}),
      ...(sha256 ? { sha256 } : {}),
      ...(task_id ? { task_id } : {}),
    }
  })
}
export function workbench(project: ProjectOpen): Workbench {
  const raw = project.manifest.extensions?.['studio.workbench']
  if (raw === undefined) return Object.create(null)
  if (!raw || Array.isArray(raw) || typeof raw !== 'object') throw Error('无法读取工作台。')
  const result: Workbench = Object.create(null)
  for (const [key, fields] of Object.entries(raw as Workbench)) {
    if (!objectKey.test(key) || !fields || typeof fields !== 'object' || Array.isArray(fields))
      throw Error('工作台对象无效。')
    result[key] = Object.create(null)
    for (const [name, f] of Object.entries(fields)) {
      if (
        !fieldKey.test(name) ||
        !f ||
        !uuid.test(f.version) ||
        typeof f.value !== 'string' ||
        typeof f.human !== 'boolean' ||
        (f.suggestions !== undefined &&
          (!Array.isArray(f.suggestions) ||
            f.suggestions.some(
              (s) =>
                !uuid.test(s.id) ||
                !uuid.test(s.base) ||
                typeof s.value !== 'string' ||
                !s.impact ||
                !s.reason,
            )))
      )
        throw Error('工作台版本不完整。')
      result[key][name] = f
    }
  }
  return result
}
export function verifyWorkbench(project: ProjectOpen, changes: WorkbenchChange[], commit: string) {
  const data = workbench(project)
  for (const op of changes) {
    const field = data[op.object]?.[op.field]
    if (
      !field ||
      (!(op.action === 'keep' && field.version === op.base) &&
        (field.version !== commit || field.human !== (op.action !== 'draft'))) ||
      field.suggestions?.some((s) => s.id === op.suggestion) ||
      (op.action === 'attach' &&
        (!field.file_version ||
          op.value !== 'vfa1_' + field.file_version ||
          !project.manifest.files.some(
            (f) => f.file_id === field.value && f.content_ref.version_id === field.file_version,
          ))) ||
      ((op.action === 'edit' || op.action === 'draft') && field.value !== op.value)
    )
      throw Error('工作台保存回读不一致，请核对原提交。')
  }
}
export const types: Record<
  string,
  { noun: string; prompt: string; sections: [string, string][]; skills: [string, string][] }
> = {
  script: {
    noun: '稿件',
    prompt: '剧本正文',
    sections: [
      ['outline', '故事大纲'],
      ['characters', '人物小传'],
      ['scenes', '分场'],
      ['notes', '修改说明'],
    ],
    skills: [['精修选段', '在正文中选中一段文字，核对改写前后再保存']],
  },
  ai_short_drama: {
    noun: '镜头',
    prompt: '视频提示词',
    sections: [
      ['scene', '剧本与场次'],
      ['cast', '人物与造型'],
      ['board', '分镜与动作'],
      ['camera', '机位与运镜'],
      ['lighting', '灯光'],
      ['sound', '对白与声音'],
      ['retake', '补拍要求'],
    ],
    skills: [
      ['检查前后镜', '仅对照相邻镜，交回接戏意见'],
      ['补拍这一镜', '按当前镜头要求准备补拍'],
      ['导演安排', '先安排流程、分工和审看点'],
    ],
  },
  creative_video: {
    noun: '镜头',
    prompt: '视频提示词',
    sections: [
      ['brief', '创意要求'],
      ['cast', '出镜人物'],
      ['board', '关键分镜'],
      ['camera', '机位与运镜'],
      ['lighting', '灯光'],
      ['sound', '音乐与节奏'],
      ['retake', '补拍要求'],
    ],
    skills: [
      ['检查前后镜', '核对动作、光线和节奏'],
      ['补拍这一镜', '提交本镜的补拍方案'],
      ['导演安排', '先安排流程、分工和审看点'],
    ],
  },
  music: {
    noun: '曲目',
    prompt: '音乐风格与编配',
    sections: [
      ['lyrics', '歌词'],
      ['structure', '段落与节奏'],
      ['voice', '人声与演唱'],
      ['mix', '混音要求'],
    ],
    skills: [
      ['重做副歌', '只处理本段，保留原曲'],
      ['检查编配', '核对当前段落与整体节奏'],
    ],
  },
  image: {
    noun: '画面',
    prompt: '画面提示词',
    sections: [
      ['subject', '主体与人物'],
      ['composition', '构图与光线'],
      ['style', '美术风格'],
      ['region', '局部修改范围'],
    ],
    skills: [
      ['提取造型和光线', '读取当前参考，交回画面描述'],
      ['检查人物一致性', '对照所选人物和当前画面'],
    ],
  },
}
types.video = types.creative_video
export type TextSelection = { start: number; end: number; text: string }
export function replaceSelection(body: string, range: TextSelection, replacement: string) {
  if (range.start < 0 || range.end <= range.start || body.slice(range.start, range.end) !== range.text)
    throw Error('选段已发生变化，请重新选择。')
  return body.slice(0, range.start) + replacement + body.slice(range.end)
}
// Only use stable SDK errors. Do not infer missing installation grants from a network failure.
export function creationAccessHint(error: unknown) {
  const code = error && typeof error === 'object' && 'code' in error ? error.code : undefined
  if (code === 'CAPABILITY_DENIED')
    return '当前会话未获项目创作授权。仍可保存草稿，请管理员核对应用中心的安装授权后重新打开项目。'
  if (code === 'SESSION_EXPIRED' || code === 'SESSION_REVOKED' || code === 'CONTEXT_CHANGED')
    return '当前会话已变化，请重新打开项目核对权限。'
  if (error instanceof Error && error.message === 'WEB_REQUIRED')
    return '请从网页版 Studio 打开项目使用创作功能。'
  return ''
}
export function generationPrompt(category: string, read: (k: string) => string) {
  const chunks = types[category].sections.flatMap(([key, label]) =>
    key !== 'lyrics' && read(key).trim() ? [label + ' · ' + read(key)] : [],
  )
  return [read('prompt'), ...chunks].join('\n')
}
export function inputVersions(category: string, fields: Record<string, WorkField>) {
  return ['prompt', 'reference', 'selected', ...types[category].sections.map(([k]) => k)]
    .map((k) => fields[k]?.version || '')
    .join('|')
}
export function previewInputsFor(project: ProjectOpen, fields: Record<string, WorkField>) {
  const { category, extensions } = project.manifest
  const source = extensions?.['studio.source_work'] as { revision_id?: string } | undefined
  return inputVersions(category, fields) + (category === 'creative_video' && source?.revision_id ? '|' + source.revision_id : '')
}
// Only the chosen file may have changed since this receipt. The server
// verifies each output on archive and clears this list on a new receipt.
export function samePreviewBatch(project: ProjectOpen, row: Record<string, WorkField>, inputs: string, target?: string) {
  const { generation, selected } = row
  const chosen = selected?.file_version
  const verified = generation?.verified_outputs
  if (!generation?.human || !selected?.human || !chosen || !verified?.includes(chosen) ||
      (target !== undefined && !verified.includes(target)) || generation.candidate_inputs?.[chosen] !== inputs)
    return false
  if (!project.manifest.files.some(f => f.file_id === selected.value && f.content_ref.version_id === chosen))
    return false
  const original = inputs.split('|')
  original[2] = selected.version
  return original.join('|') === previewInputsFor(project, row)
}
export function previewSelectable(project: ProjectOpen, board: Workbench, object: string, fileID: string) {
  if (!fileID) return true
  const file = project.manifest.files.find((f) => f.file_id === fileID)
  if (!file) return false
  const row = board[object], version = file.content_ref.version_id
  const inputs = row?.generation?.candidate_inputs?.[version]
  // The server stamps legacy candidates with the old mix on the first switch.
  if (inputs !== undefined)
    return inputs === previewInputsFor(project, row) || inputs === inputVersions(project.manifest.category, row) ||
      (!/^(frame|look)\//.test(object) && samePreviewBatch(project, row, inputs, version))
  if (Object.values(board).some((r) => r.generation?.candidate_inputs?.[version] !== undefined)) return false
  return !/^workbench\/(candidate|selected)\//.test(file.path)
}
export function workObjects(c: ProjectContent | null, w: Workbench, noun: string): WorkObject[] {
  const items = new Map<string, WorkObject>()
  function add(
    key: string,
    name: string,
    description?: string | null,
    files: (string | null)[] = [],
    position?: Record<string, string>,
  ) {
    items.set(key, {
      key,
      name,
      description,
      files: [...new Set(files.filter((v): v is string => !!v))],
      formal: !!position,
      position,
    })
  }
  c?.ai_short_drama?.episodes.forEach((e) =>
    e.scenes.forEach((s) =>
      s.shots.forEach((t) =>
        add(
          'shot/' + e.key + '/' + s.key + '/' + t.key,
          [e.title, s.title, t.title].join(' · '),
          t.overview,
          [t.selected_result_file_id, t.image_file_id, ...t.result_file_ids, ...t.reference_file_ids],
          { episode: e.key, scene: s.key, shot: t.key },
        ),
      ),
    ),
  )
  if (c?.creative_video) shootingList(c.creative_video).forEach((t) => {
    const key = 'shot/' + t.key
    const original = /^source-([1-9][0-9]*)$/.exec(t.key)
    add(
      key,
      w[key]?.title?.value || (original ? '原片镜头 ' + original[1] : t.key),
      null,
      [
        t.storyboard_file_id,
        ...(c.creative_video?.takes.filter((k) => k.shot_key === t.key).map((k) => k.file_id) || []),
      ],
      { shot: t.key },
    )
  })
  c?.video?.storyboards.forEach((t) =>
    add('board/' + t.key, t.title, t.prompt, [t.image_file_id, ...t.result_file_ids], { item: t.key }),
  )
  c?.music?.songs.forEach((t) => add('song/' + t.key, t.title, t.prompt, t.result_file_ids))
  c?.image?.works.forEach((t) =>
    add(
      'image/' + t.key,
      t.title,
      t.overview,
      t.versions.flatMap((v) => v.file_refs.filter((f) => f.purpose === 'output').map((f) => f.file_id)),
    ),
  )
  for (const [key, fields] of Object.entries(w)) {
    if ((c?.creative_video || c?.video) && filmFrameKey.test(key)) continue
    if (c?.ai_short_drama && (/^look((\/[a-zA-Z0-9_-]+){2}){1,2}$/.test(key) || /^frame(\/[a-zA-Z0-9_-]+){3}$/.test(key))) continue
    if (key.startsWith('range/') && fields.order?.human) continue
    if (key === mvAudioObject || (originalKey(key) && Object.keys(fields).every(field => field === 'reference'))) continue
    if (!items.has(key)) add(key, fields.title?.value || (key === 'main' ? noun + ' 1' : key))
    const item = items.get(key)!
    item.files = [
      ...new Set([fields.selected?.value, fields.candidate?.value, ...item.files].filter(Boolean)),
    ]
  }
  if (!items.size) add('main', noun + ' 1')
  return [...items.values()]
}
export function mediaKind(path: string) {
  if (path.startsWith('workbench/mask/')) return 'file'
  return /\.(png|jpe?g|webp|gif|avif)$/i.test(path)
    ? 'image'
    : /\.(wav|mp3|m4a|flac|ogg)$/i.test(path)
      ? 'audio'
      : /\.(mp4|mov|webm)$/i.test(path)
        ? 'video'
        : 'file'
}

// Only an authored scene or sequence establishes adjacency. Workbench field order
// and matching shot numbers in other episodes are not an editing timeline.
export function reviewShots(content: ProjectContent | null, current: Pick<WorkObject, 'key' | 'position'>, project: ProjectOpen, rows: Workbench) {
  const pos = current.position
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  function clip(key: string, id?: string | null) {
    const file = id && files.get(id)
    return { key, file: file && mediaKind(file.path) === 'video' ? file : undefined }
  }
  function chosen(object: string) {
    const choice = rows[object]?.selected
    if (choice?.human && choice.file_version && files.get(choice.value)?.content_ref.version_id === choice.file_version)
      return choice.value
  }
  const scene = content?.ai_short_drama?.episodes.find(e => e.key === pos?.episode)
    ?.scenes.find(s => s.key === pos?.scene)
  const film = content?.creative_video
  let shots: ReturnType<typeof clip>[] = []
  if (scene && pos) {
    shots = scene.shots.map(s => {
      const object = ['shot', pos.episode, scene.key, s.key].join('/')
      return clip(s.key, rows[object]?.selected ? chosen(object) : s.selected_result_file_id)
    })
  } else if (pos?.shot && film) {
    const groups = film.sequences.filter(s => s.shot_keys.includes(pos.shot))
    const formal = new Map<string, (string | null)[]>()
    for (const t of film.takes) {
      if (!formal.has(t.shot_key)) formal.set(t.shot_key, [])
      if (t.status === 'selected') formal.get(t.shot_key)!.push(t.file_id)
    }
    function original(key: string) {
      const ids = formal.get(key)
      if (!ids) return chosen('shot/' + key)
      return ids.length === 1 ? ids[0] : undefined
    }
    if (groups.length !== 1 || groups[0].shot_keys.filter(key => key === pos.shot).length !== 1)
      return { current: clip('', original(pos.shot)) }
    shots = groups[0].shot_keys.map(key => clip(key, original(key)))
  }
  const index = shots.findIndex(s => s.key === pos?.shot)
  if (index < 0 || shots.filter(s => s.key === pos?.shot).length !== 1)
    return { current: clip('', chosen(current.key)) }
  return { previous: shots[index - 1], current: shots[index], next: shots[index + 1] }
}
type ReviewClip = ReturnType<typeof reviewShots>['current'] & { keys?: string[]; issue?: string }
export type ReviewShots = { current: ReviewClip; previous?: ReviewClip; next?: ReviewClip }

export function shotContext(content: ProjectContent | null, current: WorkObject, project: ProjectOpen, rows: Workbench) {
  return reviewContext(reviewShots(content, current, project, rows))
}

export function reviewContext({previous, current: shot, next}: ReviewShots) {
  const label = (item: typeof shot) => item.issue || item.file?.path || '待补选原片'
  if (!shot.key) return '本镜 · ' + label(shot) + '。尚无可核对的相邻镜顺序。'
  const name = (item: ReviewClip) => item.keys?.length && item.keys.length > 1 ? item.keys.join('、') + ' 合拍' : item.key
  const lines = ['本镜 ' + name(shot) + ' · ' + label(shot)]
  for (const item of [previous, next]) {
    if (item) lines.push('仅对照 ' + name(item) + ' · ' + label(item))
  }
  if (lines.length === 1) lines.push('当前范围没有相邻镜。')
  return lines.join('\n')
}
