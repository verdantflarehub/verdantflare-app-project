import type { DramaGlobal, DramaUsage } from './project-content.ts'
import type { DramaBody } from './drama-edit.ts'

export type LookTarget = { episode:string; scene:string; shot:string }
export type LookImage = {object:string;file_id:string;version_id:string}
export type LookEdit = { image?:LookImage; default?:true; reuse?:string; material:string; replaces?:string; origin?:LookTarget; state:string; version?:string; shots:LookTarget[] }
export const appearance = (g: DramaGlobal) => g.kind === 'character' || g.kind === 'wardrobe'
export const sceneId = (t:LookTarget) => t.episode+'/'+t.scene
export const shotId = (t:LookTarget) => sceneId(t)+'/'+t.shot

export function orderedLook(op: LookEdit): LookEdit {
  const key = (s:unknown) => typeof s === 'string' && /^[a-zA-Z0-9_-]+$/.test(s)
  if (!op || !key(op.material) || !key(op.state) || ('version' in op && !key(op.version)) ||
      Object.keys(op).some(k=>!['image','default','reuse','material','replaces','origin','state','version','shots'].includes(k)) ||
      !Array.isArray(op.shots) || (!op.default && !op.shots.length) || op.shots.length > 10000) throw Error('请核对造型与使用范围。')
  if (('default' in op && (op.default!==true || !op.image || op.shots.length)) ||
      ('reuse' in op && (!op.default || !key(op.reuse)))) throw Error('请核对默认图和使用范围。')
  if (('replaces' in op && (!key(op.replaces) || op.material===op.replaces || op.image)) ||
      ('origin' in op && (!op.origin || op.image))) throw Error('请核对出场人物和发起镜头。')
  const seen = new Set<string>()
  const target = (t:LookTarget)=>{
    if (!t || !key(t.episode) || !key(t.scene) || !key(t.shot) || Object.keys(t).length !== 3)
      throw Error('集、场、镜不完整或重复。')
    return { episode:t.episode, scene:t.scene, shot:t.shot }
  }
  const shots = op.shots.map(t=>{
    const shot = target(t)
    if (seen.has(shotId(shot))) throw Error('集、场、镜不完整或重复。')
    seen.add(shotId(shot))
    return shot
  })
  const image=op.image
  if('image' in op){
    const id=/^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/
    if(!image || Object.keys(image).sort().join()!=='file_id,object,version_id' ||
      (op.default ? image.object!=='look/'+op.material+'/'+op.state :
        !/^look(\/[a-zA-Z0-9_-]{1,128}){4}$/.test(image.object) || image.object.split('/')[4]!==op.material) ||
      !id.test(image.file_id) || !id.test(image.version_id))throw Error('请核对造型图片和版本。')
  }
  return { ...(image?{image:{object:image.object,file_id:image.file_id,version_id:image.version_id}}:{}),
    ...(op.default?{default:true as const}:{}), ...(op.reuse?{reuse:op.reuse}:{}), material:op.material,
    ...(op.replaces ? {replaces:op.replaces}:{}), ...(op.origin ? {origin:target(op.origin)}:{}),
    state:op.state, ...(op.version ? {version:op.version}:{}), shots }
}

export function atShot(u: DramaUsage,t:LookTarget) {
  return u.target.episode_key === t.episode && (!u.target.scene_key || u.target.scene_key === t.scene) &&
    (!u.target.shot_key || u.target.shot_key === t.shot)
}

// Retain independent segment and setup records. Only resolve inherited appearances.
export function shotUses(d:DramaBody, t:LookTarget) {
  const rows = d.usages.filter(u=>atShot(u,t))
  const hidden = new Set(rows.map(u=>u.replaces_global_key))
  const looks = new Set(d.globals.filter(appearance).map(g=>g.key))
  const level = (u:DramaUsage)=> u.target.shot_key ? 3 : u.target.scene_key ? 2 : 1
  const most = new Map<string,number>()
  for (const u of rows) if (!u.segment && looks.has(u.global_key))
    most.set(u.global_key,Math.max(most.get(u.global_key)||0, level(u)))
  return rows.filter(u=>!hidden.has(u.global_key) && (u.segment || !most.has(u.global_key) || level(u)===most.get(u.global_key)))
}

export function appearances(d:DramaBody, material:string) {
  const scopes=new Map<string,DramaUsage[]>()
  const replacedBy=new Map<string,string>()
  for (const u of d.usages) {
    if (u.global_key!==material && u.replaces_global_key!==material) continue
    const t=u.target, k=[t.episode_key,t.scene_key,t.shot_key].filter(Boolean).join('/')
    if (u.replaces_global_key===material) { replacedBy.set(k,u.global_key); continue }
    const rows=scopes.get(k)||[]
    rows.push(u)
    scopes.set(k,rows)
  }
  return d.episodes.flatMap(e=>e.scenes.flatMap(s=>s.shots.map(sh=>{
    const target={episode:e.key,scene:s.key,shot:sh.key}
    const specific=scopes.get(shotId(target))
    const inherited=scopes.get(sceneId(target)) || scopes.get(e.key) || []
    const replacement=replacedBy.get(shotId(target))
    const rows=replacement ? [] : !specific ? inherited : specific.every(u=>u.segment) ? [...inherited,...specific] : specific
    return { target, rows, replacement, inherited, scene:e.title+' · '+s.title, title:sh.key+' '+sh.title,
      hasPicture:!!(sh.result_file_ids.length || sh.image_file_id || sh.versions.length) }
  })))
}

export function appearanceUses(d:DramaBody,g:DramaGlobal) {
  if(!appearance(g))return d.usages.filter(u=>u.global_key===g.key)
  const shown=new Set<string>()
  const expanded=appearances(d,g.key).flatMap(({target,rows})=>rows.map(u=>{
    shown.add(u.key)
    return {...u,key:u.key+'/'+shotId(target),target:{episode_key:target.episode,scene_key:target.scene,shot_key:target.shot}}
  }))
  // Preserve the broader source records too when no shot yet exists.
  return [...expanded,...d.usages.filter(u=>u.global_key===g.key && !shown.has(u.key) &&
    !d.episodes.find(e=>e.key===u.target.episode_key)?.scenes.some(s=>(!u.target.scene_key||s.key===u.target.scene_key)&&s.shots.length))]
}

type Entry = ReturnType<typeof appearances>[number]
export function lookPreview(entries:Entry[],current:LookTarget,scenes:string[]|null,state:string,version:string,newImage=false) {
  const origin=entries.find(e=>shotId(e.target)===shotId(current))
  if(!origin) throw Error('本镜已变化，请重读项目。')
  const base=origin.rows[0]
  const update:Entry[]=[], kept:{entry:Entry;reason:string}[]=[]
  const selected = new Set(scenes)
  for(const e of entries){
    if (scenes ? !selected.has(sceneId(e.target)) || (!e.rows.length && !e.replacement) : e!==origin) continue
    const u=e.rows[0]
    const reason = e.replacement ? '已人工换人' : e.rows.some(v=>v.segment) ? '分段使用' : e.rows.length>1 ? '多条记录' :
      scenes && u.human ? '人工指定' :
      scenes && (!base || origin.rows.length!==1 || base.segment || u.state_key!==base.state_key || u.version_key!==base.version_key) ? '其他造型或版本' :
      !newImage && u?.state_key===state && (u.version_key||'')===version ? '已在使用' : ''
    if (reason) kept.push({entry:e,reason})
    else update.push(e)
  }
  return {update,kept}
}

export function replacementConflicts(entries: Entry[], destination: Entry[], source: string) {
  const byShot = new Map(destination.map(e=>[shotId(e.target),e]))
  return entries.flatMap(entry=>{
    const other=byShot.get(shotId(entry.target))
    const reason = !other || !entry.rows.length ? '原出场已变化' :
      other.rows.length ? '新人物已出场' :
      other.replacement && other.replacement!==source ? '新人物已在本镜被替换' :
      entry.rows[0].replaces_global_key && entry.inherited.length ? '原人物另有出场' : ''
    return reason ? [{entry,reason}] : []
  })
}

// Reuse a fixed image only for the requested age or wardrobe state.
// In particular, never substitute an unselected candidate or another age.
export const isShotLook=(key:string)=>/^look_[a-f0-9]{32}$/.test(key)

export function defaultLookVersion(g:DramaGlobal,state:string) {
  return g.selected_versions?.find(s=>s.state_key===state && s.purpose==='image')?.version_key || ''
}

export function followsDefault(u: DramaUsage) {
  return !!u.state_key && !u.human && !u.version_key
}

export function defaultLookImpact(d:DramaBody,material:string,state:string) {
  const update:Entry[]=[],kept:Entry[]=[]
  for (const e of appearances(d,material)) {
    const rows=e.rows.filter(u=>u.state_key===state)
    if (!rows.length) continue
    if (rows.some(followsDefault)) update.push(e)
    if (rows.some(u=>!followsDefault(u))) kept.push(e)
  }
  return {update,kept}
}

export function lookOriginal(g:DramaGlobal,state:string,version:string,path:(id:string)=>string|undefined) {
  const picture=(id:string)=>{const p=path(id);return p && !p.startsWith('workbench/mask/') && /[.](png|jpe?g|webp)$/i.test(p)}
  version ||= defaultLookVersion(g,state)
  const selected=new Set(g.selected_versions.filter(s=>s.state_key===state).map(s=>s.version_key))
  for(const v of g.versions){
    if(v.state_key!==state||v.review.state==='rejected'||(version?v.key!==version:!selected.has(v.key)))continue
    for(const purpose of ['image','portrait','preview','']){
      const match=v.file_refs.find(f=>(f.purpose||'')===purpose && picture(f.file_id))
      if(match)return match.file_id
    }
  }
  if(!version && g.versions.every(v=>isShotLook(v.key)) && g.states.length===1)return [...g.file_ids,...g.reference_file_ids].find(picture)
}

export function verifyLook(body:DramaBody,op:LookEdit,commit?:string) {
  let version=op.version
  if(op.image){
    const image=op.image
    version=op.reuse || 'look_'+commit?.replaceAll('-','')
    const v=body.globals.find(g=>g.key===op.material)?.versions.find(v=>v.key===version)
    const refs=v?.file_refs.filter(f=>!op.reuse || f.purpose==='image')
    if(!commit||!v||v.state_key!==op.state||v.review.state==='rejected'||
       (!op.reuse && (v.review.state!=='unreviewed'||(v.parent_version_key||'')!==(op.version||'')))||
       refs?.length!==1 || refs[0].file_id!==image.file_id || refs[0].content_ref.version_id!==image.version_id)
      throw Error('新造型图片回读不一致。')
    if(op.default){
      const g=body.globals.find(g=>g.key===op.material)
      if(!g || defaultLookVersion(g,op.state)!==version)throw Error('默认图回读不一致。')
      return
    }
  }
  const previous=op.replaces ? new Map(appearances(body,op.replaces).map(e=>[shotId(e.target),e.rows])) : undefined
  const matched=new Map(body.usages.filter(u=>u.global_key===op.material && u.human).map(u=>
    [[u.target.episode_key,u.target.scene_key,u.target.shot_key].join('/'),u]))
  for(const t of op.shots){
    const u=matched.get(shotId(t))
    if (previous && previous.get(shotId(t))?.length!==0) throw Error('换人后原人物仍在本镜出场。')
    if (!u || u.state_key!==op.state || (u.version_key||'')!==(version||'')) throw Error('本镜造型或版本回读不一致。')
  }
}

export const lookReviewLabel = {
  unreviewed: '未审核，仅作参考',
  in_review: '审核中，仅作参考',
  approved: '已审核',
  rejected: '已退回，请重新选择',
}

export function duplicateNames(cast: Iterable<DramaGlobal>) {
  const seen = new Set<string>(), duplicates = new Set<string>()
  for (const g of cast) {
    if (seen.has(g.name)) duplicates.add(g.name)
    seen.add(g.name)
  }
  return duplicates
}

export function shotLookDetails(body?: DramaBody, position?: Record<string, string>) {
  if (!body?.usages?.length || !position?.episode || !position.scene || !position.shot) return []
  const { episode, scene, shot } = position
  const target = body.episodes.find(e => e.key === episode)?.scenes.find(s => s.key === scene)
  if (!target?.shots.some(s => s.key === shot)) return []
  const cast = new Map(body.globals.filter(appearance).map(g => [g.key, g]))
  const duplicates = duplicateNames(cast.values())
  return shotUses(body, { episode, scene, shot }).flatMap(u => {
    const g = cast.get(u.global_key)
    if (!g) return []
    const state = g.states.find(s => s.key === u.state_key)
    const shared = followsDefault(u) ? defaultLookVersion(g,u.state_key!) : ''
    const version = g.versions.find(v => v.key === (u.version_key || shared) && v.state_key === state?.key)
    const name = duplicates.has(g.name) ? g.name + '（' + g.key + '）' : g.name
    const kind = g.kind === 'character' ? '人物' : '服装'
    const purpose = kind + ' ' + name + (u.segment?.label ? ' · ' + u.segment.label : '')
    const images = version && version.review.state !== 'rejected'
      ? (version.file_refs ?? []).filter(f => f.purpose === 'image') : []
    const summary = [kind, name, state?.name || '状态未指定',
      u.segment?.label, u.human && '本镜人工指定', shared && '默认造型', version?.label,
      version ? lookReviewLabel[version.review.state] : u.version_key ? '原版本待核对' : '无固定版本',
    ].filter(Boolean).join(' · ')
    return [{summary, purpose, images}]
  })
}

export function shotLookSummary(body?: DramaBody, position?: Record<string, string>) {
  return shotLookDetails(body,position).map(r=>r.summary).join('\n')
}
