import type { ProjectContent } from './project-content.ts'

export type DramaBody = NonNullable<ProjectContent['ai_short_drama']>
export type DramaTarget =
  | { kind: 'new_look'; key: string }
  | { kind: 'state_name' | 'look_note'; state: string; key: string }
  | { kind: 'state_mark'; state: string; mark: string; key: string }
  | { kind: 'score'; episode?:string; scene?:string; key:string }
  | { kind: 'shot'; episode: string; scene: string; key: string }
  | { kind: 'material' | 'deliverable' | 'episode_script' | 'screenplay' | 'biography'; key: string }
export type DramaTextEdit = DramaTarget & { text: string }
export interface DramaChoice { target: DramaTarget; label: string; original: string; documentId?:string }

export function sameDramaTarget(a: DramaTarget, b: DramaTarget) {
  return (['kind','key','episode','scene','state','mark'] as const).every(field =>
    Reflect.get(a, field) === Reflect.get(b, field))
}

// A newly added note becomes a regular mark as soon as its commit lands.
// Only look up the original receipt here, never convert the pending request.
export function matchesPendingEdit(saved: DramaTarget, target: DramaTarget) {
  return sameDramaTarget(saved, target) ||
    (saved.kind === 'look_note' && target.kind === 'state_mark' && target.mark === 'look_note' &&
      saved.key === target.key && saved.state === target.state)
}

export function orderedDramaEdit(edit: DramaTextEdit): DramaTextEdit {
  const validKey = (value: unknown) => typeof value === 'string' && /^[A-Za-z0-9_-]{1,64}$/.test(value)
  const error = new Error('请核对当前对象与修改内容。')
  if (!validKey(edit.key) || typeof edit.text !== 'string' || !edit.text.trim() || new TextEncoder().encode(edit.text).length > 128 * 1024 || /[\ud800-\udfff]/u.test(edit.text)) throw error
  if (edit.text.includes('\0')) throw error
  if (edit.kind === 'new_look' || edit.kind === 'state_name') {
    if (edit.text !== edit.text.trim() || /[\r\n]/.test(edit.text) || [...edit.text].length > 120)
      throw Error('请输入不超过 120 个字的单行名称，首尾不要留空。')
    if (edit.kind === 'new_look') {
      if (Object.keys(edit).length !== 3) throw error
      return {kind: edit.kind, key: edit.key, text: edit.text}
    }
  }
  if (edit.kind === 'state_name' || edit.kind === 'look_note' || edit.kind === 'state_mark') {
    if (!validKey(edit.state)) throw error
    if (edit.kind === 'state_mark') {
      if (Object.keys(edit).length !== 5 || !validKey(edit.mark)) throw error
      return {kind: edit.kind, state: edit.state, mark: edit.mark, key: edit.key, text: edit.text}
    }
    if (Object.keys(edit).length !== 4) throw error
    return {kind: edit.kind, state: edit.state, key: edit.key, text: edit.text}
  }
  if (edit.kind === 'score'){
    if(!/^score_[a-f0-9]{32}$/.test(edit.key) || [...edit.text].length>120 || edit.text!==edit.text.trim() || /[\r\n\0]/.test(edit.text) ||
       edit.scene&&!edit.episode || edit.episode!==undefined&&!validKey(edit.episode) || edit.scene!==undefined&&!validKey(edit.scene) ||
       Object.keys(edit).some(k=>!['kind','episode','scene','key','text'].includes(k)))throw error
    return {kind:'score',...(edit.episode?{episode:edit.episode}:{}),...(edit.scene?{scene:edit.scene}:{}),key:edit.key,text:edit.text}
  }
  if (edit.kind === 'shot') {
    if (Object.keys(edit).length !== 5 || !validKey(edit.episode) || !validKey(edit.scene)) throw error
    return { kind: edit.kind, episode: edit.episode, scene: edit.scene, key: edit.key, text: edit.text }
  }
  if (Object.keys(edit).length !== 3 || !['material', 'deliverable', 'screenplay', 'episode_script', 'biography'].includes(edit.kind) || (edit.kind==='screenplay' && edit.key!=='full') || edit.text.includes('\0')) throw error
  return { kind: edit.kind, key: edit.key, text: edit.text }
}

export function dramaField(body: DramaBody, target: DramaTarget, commit?: string) {
  const unique = <T extends { key: string }>(rows: T[] | undefined, key: string) => {
    const matches = rows?.filter(row => row.key === key)
    if (matches?.length !== 1) throw new Error('无法唯一定位当前项目中的对象。')
    return matches[0]
  }
  if (target.kind === 'shot') {
    const episode = unique(body.episodes, target.episode)
    const scene = unique(episode.scenes, target.scene)
    return unique(scene.shots, target.key).overview ?? ''
  }
  if (target.kind === 'new_look') {
    const person = unique(body.globals, target.key)
    if (!commit || person.kind !== 'character') throw Error('无法核对新增形象。')
    const look = unique(person.states, 'look_' + commit.replaceAll('-', ''))
    if (look.marks.length || look.definition_refs.length) throw Error('新增形象不应复制原有设定。')
    return look.name
  }
  if ('state' in target) {
    const owner = unique(body.globals, target.key)
    const state = unique(owner.states, target.state)
    if (target.kind === 'state_name') return state.name
    if (target.kind === 'state_mark') return unique(state.marks, target.mark).description
    const note = unique(state.marks, 'look_note')
    if (owner.kind !== 'character' || note.kind !== '造型设定' || note.part !== '整体' || note.side !== '不区分')
      throw Error('无法核对造型设定。')
    return note.description
  }
  if (target.kind === 'material') return unique(body.globals, target.key).description ?? ''
  if(target.kind==='deliverable')return unique(body.deliverables, target.key).description ?? ''
  throw Error('请按当前修订读取原稿。')
}

// Use the same routing rule for shot commands and text previews. A malformed
// quoted edit stays local even when a text service is available.
export function isLiteralEdit(instruction: string) {
  return /^(?:请\s*)?(?:(?:把|将)\s*[「“"]|(?:(?:整段|全文|正文|说明)?(?:改为|改成|替换为)|追加|补充)\s*[：:])/u.test(instruction.trim())
}

// Textareas expose LF even when the source file uses CRLF. Match the text
// the editor sees, then splice the original so untouched lines stay identical.
function replaceUnique(original: string, before: string, after: string) {
  const visible = original.replace(/\r\n?/g, '\n')
  const needle = before.replace(/\r\n?/g, '\n')
  const at = visible.indexOf(needle)
  if (at < 0 || visible.indexOf(needle, at + 1) >= 0)
    throw new Error('原文没有唯一匹配，请补充相邻文字。')
  let start = at, end = at + needle.length
  for (let i = original.indexOf('\r\n'); i >= 0 && i < end; i = original.indexOf('\r\n', i + 2)) {
    if (i < start) start++
    end++
  }
  const newline = original.slice(start, end).match(/\r\n?|\n/)?.[0] ?? lineEnding(original)
  return original.slice(0, start) + after.replace(/\r\n?|\n/g, newline) + original.slice(end)
}

function lineEnding(text: string) {
  return text.match(/\r\n?|\n/)?.[0] ?? '\n'
}

// Explicit text changes can be previewed without sending the whole manuscript.
export function proposeText(original: string, instruction: string) {
  const text = instruction.trim().replace(/^请\s*/u, '')
  const replace = text.match(/^(?:把|将)\s*([「“"])([\s\S]+?)([」”"])\s*(?:改成|改为|替换为)\s*([「“"])([\s\S]+)([」”"])\s*。?$/u)
  if (replace) {
    const [, left, before, right, start, after, end] = replace
    const pairs: Record<string,string> = {'「':'」','“':'”','"':'"'}
    if (pairs[left] !== right || pairs[start] !== end) throw Error('请核对原文和新内容的引号。')
    return replaceUnique(original, before, after)
  }
  const whole = text.match(/^(?:整段|全文|正文|说明)?(?:改为|改成|替换为)\s*[：:]\s*([\s\S]+)$/u)
  if (whole) return whole[1]
  const append = text.match(/^(?:追加|补充)\s*[：:]\s*([\s\S]+)$/u)
  if (append) {
    const newline = lineEnding(original)
    return [original, append[1].replace(/\r\n?|\n/g, newline)].filter(Boolean).join(newline)
  }
  throw new Error('请指定要替换的原话，或使用“整段改为：…”“追加：…”给出新文字。')
}

// Keep the adoption controls near the first edit, even for feature-length
// scripts. Slices are presentation-only and never enter the save request.
export function textComparison(before:string, after:string) {
  if (Math.max(before.length,after.length)<=360) return {before,after,shortened:false}
  const left=Array.from(before),right=Array.from(after)
  let offset=0
  while(offset<left.length && left[offset]===right[offset]) offset++
  const start=Math.max(0,offset-68), end=offset+120
  const section=(value:string[]) => (start?'…':'') + value.slice(start,end).join('') + (end<value.length?'…':'')
  return {before:section(left),after:section(right),shortened:start>0 || end<Math.max(left.length,right.length)}
}
