import type { CreativeVideoContent } from './project-content.ts'
import type { Workbench, WorkbenchChange, Proposal } from './workbench.ts'

// The production shot plan uses 24 fps independently of the edit timeline.
export const shotPlanFps = 24

export type ShotGroup = { episode: string; scene: string } | { sequence: string }
export type ExtraShot = { key: string; title: string; script_anchor: string; duration_seconds?: number }
type Row = { key: string }
function unique<T extends Row>(rows: T[], key: string) {
  const found = rows.filter(r => r.key === key)
  if (found.length !== 1) throw Error('镜头或所属段落已变化，请重新读取。')
  return found[0]
}

export function moveShot(keys: string[], key: string, target: number) {
  const from = keys.indexOf(key)
  if (from < 0 || !Number.isInteger(target) || target < 0 || target >= keys.length) return keys
  const next = keys.slice()
  next.splice(from, 1)
  next.splice(target, 0, key)
  return next
}

// Only permute original records. The display model omits fields such as take inputs.
export function saveOrder(text: string, group: ShotGroup, order: string[], extra?: ExtraShot) {
  const root = JSON.parse(text)
  function reorder<T extends Row>(rows: T[]) {
    const index = new Map(rows.map(r => [r.key,r]))
    if (index.size !== rows.length || order.length !== rows.length || new Set(order).size !== rows.length ||
        order.some(k => !index.has(k))) throw Error('镜序与原稿不一致，请核对后重试。')
    return order.map(k => index.get(k)!)
  }
  if ('episode' in group) {
    const episodes: (Row & {scenes: (Row & {shots: (Row & Partial<ExtraShot>)[]})[]})[] = root.ai_short_drama.episodes
    const scene = unique(unique(episodes,group.episode).scenes,group.scene)
    if (extra) {
      if (!/^[a-zA-Z0-9_-]{1,128}$/.test(extra.key) || !extra.title.trim() || !extra.script_anchor.trim() ||
          (extra.duration_seconds !== undefined && (!Number.isFinite(extra.duration_seconds) || extra.duration_seconds <= 0)))
        throw Error('请填写新镜号、画面和对应原段，时长可留空。')
      scene.shots.push({key:extra.key,title:extra.title.trim(),script_anchor:extra.script_anchor.trim(),duration_seconds:extra.duration_seconds})
    }
    scene.shots = reorder(scene.shots)
  } else {
    if (extra) throw Error('请从分镜页添加镜头。')
    const film: CreativeVideoContent = root.creative_video
    const sequence = unique(film.sequences,group.sequence)
    sequence.shot_keys = reorder(sequence.shot_keys.map(key => ({key}))).map(r => r.key)
    // A shot can be referenced by multiple sequences. Never rearrange another sequence.
  }
  return JSON.stringify(root)
}

export function shootingList(film: CreativeVideoContent) {
  const shots = new Map(film.shots.map(s => [s.key,s]))
  const keys = new Set([...(film.sequences || []).flatMap(s => s.shot_keys), ...shots.keys()])
  return [...keys].flatMap(k => shots.get(k) || [])
}

export function takeTitles(film: CreativeVideoContent) {
  const order = new Map(shootingList(film).map((s, i) => [s.key, i + 1]))
  const counts = new Map<string, number>()
  const titles = new Map<string, string>()
  for (const take of film.takes) {
    const shot = order.get(take.shot_key)
    if (!shot) continue
    const clip = (counts.get(take.shot_key) || 0) + 1
    counts.set(take.shot_key, clip)
    titles.set(take.key, '第 ' + shot + ' 镜 · 素材 ' + clip)
  }
  return titles
}

// An episode can reuse shot numbers. A creative film can reuse a shot across sequences.
export function firstShotChanges(board: Workbench, scope: string[], object: string, first: boolean, proposal?: Proposal) {
  if (!scope.includes(object)) throw Error('请核对首拍范围。')
  const current = board[object]?.first
  const value = first ? '1' : ''
  const changes: WorkbenchChange[] = []
  if (first) for (const key of scope) {
    const before = board[key]?.first
    if (key !== object && before?.value === '1') {
      changes.push({object:key,field:'first',action:'edit',value:'',base:before.version})
    }
  }
  if (proposal) {
    if (proposal.base !== current?.version || proposal.value !== value ||
        !current.suggestions?.some(s => s.id === proposal.id && s.base === proposal.base && s.value === value))
      throw Error('首拍建议已过期，请重读项目。')
    changes.push({object,field:'first',action:'adopt',base:current.version,suggestion:proposal.id})
  } else if ((current?.value ?? '') !== value) {
    changes.push({object,field:'first',action:'edit',value,...(current && {base:current.version})})
  }
  return changes
}

// First to shoot is independent of playback. Change the old and new flags in one CAS.
export function shotPriorities(board: Workbench, scope: string[], object: string, action: string, reason: string, first: boolean) {
  if (!scope.includes(object) || (reason.trim() && !action.trim())) throw Error('请核对本镜的必拍动作。')
  const changes: WorkbenchChange[] = []
  function edit(key: string, field: string, value: string) {
    const before = board[key]?.[field]
    if ((before?.value ?? '') !== value) changes.push({object:key,field,action:'edit',value,...(before && {base:before.version})})
  }
  if (reason.trim()) edit(object,'board',action)
  edit(object,'priority',reason.trim())
  return [...changes, ...firstShotChanges(board,scope,object,first)]
}
