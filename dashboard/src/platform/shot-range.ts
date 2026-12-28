import type { DramaBody } from './drama-edit.ts'
import type { DramaScene, DramaShot } from './project-content.ts'
import { shotLookSummary, type LookTarget } from './shot-looks.ts'
import type { Workbench, WorkbenchChange } from './workbench.ts'

export type ShotPick = Pick<LookTarget,'scene'|'shot'>
export function shotRange(body:DramaBody, episode:string, picks:ShotPick[], work:Workbench) {
  const sceneKey = picks[0]?.scene
  if (picks.length < 2) return {error:'请勾选至少两镜。'}
  const other = picks.find(p=>p.scene!==sceneKey)
  if (other) return {error:other.shot+' 在另一场，请只选同一场的连续镜头。'}
  const keys = new Set(picks.map(p=>p.shot))
  const episodes = body.episodes.filter(e=>e.key===episode)
  const scenes = episodes.length===1 && episodes[0].scenes.filter(s=>s.key===sceneKey)
  if (!scenes || scenes.length!==1 || keys.size!==picks.length) return {error:'集、场或镜号重复或缺失，请重新选择。'}
  const scene = scenes[0]
  const shots = scene.shots.filter(s=>keys.has(s.key))
  if (shots.length!==keys.size || new Set(shots.map(s=>s.key)).size!==keys.size)
    return {error:'镜号重复或已变更，请重新选择。'}
  const gap = scene.shots.slice(scene.shots.indexOf(shots[0]),scene.shots.indexOf(shots.at(-1)!)).find(s=>!keys.has(s.key))
  if (gap) return {error:'漏选了 '+gap.key+'，请勾选连续镜头。'}
  const unknown = shots.find(s=>!Number.isFinite(s.duration_seconds) || !(s.duration_seconds!>0))
  if (unknown) return {error:unknown.key+' 时长未定，请先补充。'}
  const seconds = Number(shots.reduce((sum,s)=>sum+s.duration_seconds!,0).toFixed(6))
  const object = ['range',episode,sceneKey,shots[0].key,shots.at(-1)!.key].join('/')
  const order = JSON.stringify(shots.map(s=>s.key))
  const saved = work[object]
  if (saved && saved.order?.value!==order) return {error:'已保存的合拍范围内镜序有变化，请先核对原分镜。'}
  const rows = shots.map(shot=>{
    const position = {episode,scene:sceneKey,shot:shot.key}
    const edits = work[['shot',episode,sceneKey,shot.key].join('/')]
    const action = edits?.board?.value ?? shot.overview ?? shot.title
    const look = shotLookSummary(body,position)
    return {shot,action,look}
  })
  return {object,order,seconds,rows,requirement:saved?.requirement?.value ?? rows.map(r=>r.action).filter(Boolean).join('，')}
}

export function rangeChanges(board:Workbench, range:ReturnType<typeof shotRange>, requirement:string) {
  if (!range.object || !range.order || !requirement.trim()) throw Error('请核对范围并填写共同要求。')
  const object = range.object
  const edits:WorkbenchChange[] = []
  for (const [field,value] of [['order',range.order],['requirement',requirement]]) {
    const old = board[object]?.[field]
    if (old?.value!==value) edits.push({object,field,action:'edit',value,...(old && {base:old.version})})
  }
  return edits
}

export function throughShot(scene:DramaScene,start:string,end:string):ShotPick[] {
  const a = scene.shots.findIndex(s=>s.key===start), b = scene.shots.findIndex(s=>s.key===end)
  if (a<0 || b<0) return []
  return scene.shots.slice(Math.min(a,b),Math.max(a,b)+1).map(s=>({scene:scene.key,shot:s.key}))
}

// The selected production versions have their own review flow. Only replace
// the standalone image. Preserve the original file and all prior takes.
export function fixedFrame(shot:DramaShot) {
  return shot.selected_versions?.some(s=>s.purpose==='storyboard' || s.purpose==='keyframe')
}
export function replaceFrame(text:string,t:LookTarget,original:string|null,file:string) {
  const root = JSON.parse(text)
  const data:DramaBody = root.ai_short_drama
  const episodes = data.episodes.filter(e=>e.key===t.episode)
  const scenes = episodes.length===1 && episodes[0].scenes.filter(s=>s.key===t.scene)
  const shots = scenes && scenes.length===1 && scenes[0].shots.filter(s=>s.key===t.shot)
  if (!shots || shots.length!==1 || fixedFrame(shots[0]) || (shots[0].image_file_id ?? null)!==original ||
      !file || original===file) throw Error('本镜画面或选用已变化，请重新核对。')
  shots[0].image_file_id = file
  return JSON.stringify(root)
}
