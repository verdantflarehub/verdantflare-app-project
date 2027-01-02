import type { ProjectContent, ProjectFile, ProjectOpen } from './project-content.ts'
import { stagePreview } from './drama-presentation.ts'
import { coverFile } from './cover-position.ts'
import { episodeProgress, importedOutputs, workMedia } from './production-board.ts'
import { linkedVideo, personalVideos, rejectedVideos, shotVideoChoices } from './shot-video.ts'
import { workbench } from './workbench.ts'

type Body = NonNullable<ProjectContent['ai_short_drama']>

// Count the same business objects as the panorama. No completion or
// delivery is inferred from a filename, a candidate or a successful run.
export function dramaProgress(body:Body|undefined, files:ProjectFile[]) {
  if (!body) return '尚未添加内容'
  const imports = importedOutputs(body.deliverables, files)
  const episodes = body.episodes.map(ep=>episodeProgress(ep,imports))
  const films = episodes.filter(e=>e.film).length
  if (films) return '成片 '+films+' / '+episodes.length+' 集'
  const edits = episodes.filter(e=>e.edit).length
  if (edits) return '剪辑与工程 '+edits+' 集'
  const selected = episodes.reduce((n,e)=>n+e.selected,0)
  const shots = episodes.reduce((n,e)=>n+e.total,0)
  if (selected) return '已选用 '+selected+' / '+shots+' 镜'
  const frames = episodes.reduce((n,e)=>n+e.frames,0)
  if (frames) return '已有分镜 '+frames+' / '+shots+' 镜'
  if (shots) return '计划 '+shots+' 镜'
  const assets = body.globals.filter(g=>g.kind!=='script' && (g.file_ids.length || g.selected_versions.length)).length
  if (assets) return '备料 '+assets+' 项'
  const deliveries = body.deliverables.filter(d=>d.file_ids.length || d.selected_version_key).length
  if (deliveries) return '成果 '+deliveries+' 项'
  if (body.episodes.length) return '已规划 '+body.episodes.length+' 集'
  if (body.script_file_id || body.globals.some(g=>g.kind==='script')) return '已有剧本'
  return body.globals.length ? '设定 '+body.globals.length+' 项' : '尚未添加内容'
}

// Use the declared shot scale, never a filename or an unreviewed candidate.
const detail = /特写|局部|三视图|细节图|道具小样|过程截图|遮罩|\b(?:extreme[ -])?close[ -]?up\b/i
const sceneView = /远景|全景|中景|双人|全身|群像|\b(?:wide shot|full body|two shot)\b/i
function representative<T>(items: T[], description: (item:T)=>string, picture:(item:T)=>string|null|undefined) {
  let fallback: string | undefined
  for (const item of items) {
    const text = description(item)
    if (detail.test(text)) continue
    const file = picture(item)
    if (!file) continue
    if (sceneView.test(text)) return file
    fallback ??= file
  }
  return fallback
}

export function dramaPoster(content:ProjectContent|null|undefined, files:ProjectFile[]) {
  const cover=coverFile(content)
  if (cover || content?.cover_placeholder || !content) return {file:cover, source:''}
  const pictures=new Map(files.filter(f=>workMedia(f.path)==='image' && !f.path.startsWith('workbench/mask/')).map(f=>[f.file_id,f.path]))
  const picture = (id?:string|null) => id && pictures.has(id) ? id : undefined
  if (!content.ai_short_drama) {
    const works=content.image?.works || []
    const outputs=(selected:boolean)=>works.flatMap(work=>work.versions
      .filter(v=>!selected || v.key===work.display_version_key)
      .flatMap(v=>v.file_refs.filter(r=>r.purpose==='output').map(r=>r.file_id)))
    const frame = representative(content.video?.storyboards || [], s=>[s.title,s.overview].join(' '), s=>picture(s.image_file_id))
    const candidates=[
      ...outputs(true),...outputs(false),
      ...(content.creative_video?.shots.map(s=>s.storyboard_file_id) || []),
      frame,
      ...(content.music?.songs.map(s=>s.image_file_id) || []),
    ]
    return {file:candidates.find(picture) || null, source:''}
  }
  const body=content.ai_short_drama
  for (const item of body.deliverables) {
    if (!item.selected_version_key || item.review?.state==='rejected') continue
    const selected=item.versions.find(v=>v.key===item.selected_version_key)
    if (!selected || selected.review?.state==='rejected') continue
    const file=selected.file_refs.find(r=>picture(r.file_id) && (r.purpose==='poster' ||
      (r.purpose==='image' && /海报|剧照|主视觉|封面/.test(item.title))))
    if (file) return {file:file.file_id,source:'已选素材'}
  }
  const shots=body.episodes.flatMap(ep=>ep.scenes.flatMap(scene=>scene.shots))
  const frame=representative(shots, s=>[s.title,s.overview].join(' '), shot=>{
    if (shot.review?.state==='rejected') return
    const boards=(shot.versions||[]).filter(v=>v.purpose==='storyboard' || v.purpose==='keyframe')
    const versions=boards.filter(v=>v.review?.state!=='rejected' && !detail.test(v.label) &&
      (v.review?.state==='approved' || shot.selected_versions?.some(sel=>sel.version_key===v.key))).map(v=>({
      ...v,file_refs:v.file_refs.filter(r=>['image','storyboard','keyframe','preview'].includes(r.purpose))
    }))
    // Older projects indexed the current shot image in storyboard versions
    // without a separate selection. A preview or a pending review is not that original.
    const indexed=boards.filter(v=>v.file_refs.some(f=>f.file_id===shot.image_file_id))
    const original=indexed.every(v=>v.purpose==='storyboard' && v.review?.state==='unreviewed' &&
      !detail.test(v.label) && v.file_refs.some(f=>f.file_id===shot.image_file_id && f.purpose==='storyboard'))
    const preview=stagePreview({...shot,versions,image_file_id:original ? shot.image_file_id : null},'boards',id=>pictures.get(id))
    return preview.fileId
  })
  if (frame) return {file:frame,source:'分镜'}
  for (const asset of body.globals) {
    if (asset.kind!=='location' || asset.review?.state==='rejected') continue
    for (const selection of asset.selected_versions) {
      const selected=asset.versions.find(v=>v.key===selection.version_key && v.review?.state!=='rejected' &&
        (!selection.state_key || selection.state_key===v.state_key))
      const image=selected?.file_refs.find(f=>pictures.has(f.file_id) && ['image','preview'].includes(f.purpose))
      if (image) return {file:image.file_id, source:'已选素材'}
    }
  }
  return {file:null,source:''}
}

export function dramaSectionCount(body:Body, kind:string) {
  if (kind==='script') return body.episodes.length ? body.episodes.length+' 集' : body.script_file_id ? '全剧原稿' : '待补充'
  if (kind==='continuity') return body.continuity.length+' 项'
  const count=body.globals.filter(g=>g.kind===kind).length
  if (kind==='location') return count+' 处 · '+body.episodes.reduce((n,e)=>n+e.scenes.length,0)+' 场'
  return count+({character:' 人',wardrobe:' 套',prop:' 件',sound:' 项',music:' 首'} as Record<string,string>)[kind]
}

export type RecentTask = { project: string; revision: string; run: string }
export type CardMovie = { key: string; label: string }

// A visible card has a fixed revision, not a task feed. Reuse the same
// evidence as the desk without asking the producer about each shot.
export function cardMovie(body: Body | undefined, project: ProjectOpen, recent?: RecentTask): CardMovie | undefined {
  if (!body || project.manifest.category !== 'ai_short_drama' || project.revision_id !== project.head_revision_id) return
  const hint = recent?.project === project.project_id && recent.revision === project.revision_id ? recent.run : undefined
  const files = new Map(project.manifest.files.map(f => [f.file_id, f]))
  const board = workbench(project)
  const rejected = rejectedVideos({ai_short_drama:body}, files)
  let attached: CardMovie | undefined, task: CardMovie | undefined
  const runs = new Set<string>()
  for (const [i, ep] of body.episodes.entries()) for (const scene of ep.scenes) for (const shot of scene.shots) {
    const key = ['shot', ep.key, scene.key, shot.key].join('/')
    const text = ' · 第 ' + (i + 1) + ' 集 · ' + shot.title
    if (shot.run_ref?.service_id === 'video') {
      runs.add(key)
      if (hint && shot.run_ref.run_id === hint && linkedVideo(project, shot) === hint) {
        if (task || shot.review?.state === 'rejected') return
        task = {key, label: '最新视频' + text}
      }
    }
    const {ids} = shotVideoChoices(shot, files)
    const own = personalVideos(project, key, board, files, rejected.get(key))
    if (!ids.length && !own.current.length && !own.originals.length) continue
    if (attached || shot.review?.state === 'rejected') return
    const versions = new Set([...ids, ...own.current].map(id => files.get(id)?.content_ref?.version_id))
    if (versions.has(undefined)) return
    const title = runs.has(key) ? '本镜视频' : !versions.size ? '导入原片' : versions.size === 1 ? '最新视频' : '本镜视频'
    attached = {key, label: title + text}
  }
  // Imports and attached results have no cross-shot production clock.
  if (attached && runs.size && !(runs.size === 1 && runs.has(attached.key))) return
  return attached ?? task
}
