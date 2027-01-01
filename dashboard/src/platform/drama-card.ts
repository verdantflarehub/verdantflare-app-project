import type { ProjectContent, ProjectFile } from './project-content.ts'
import { stagePreview } from './drama-presentation.ts'
import { coverFile } from './cover-position.ts'
import { episodeProgress, importedOutputs, workMedia } from './production-board.ts'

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

export function dramaPoster(content:ProjectContent|null|undefined, files:ProjectFile[]) {
  const cover=coverFile(content)
  if (cover || content?.cover_placeholder || !content) return {file:cover, source:''}
  const pictures=new Map(files.filter(f=>workMedia(f.path)==='image' && !f.path.startsWith('workbench/mask/')).map(f=>[f.file_id,f.path]))
  if (!content.ai_short_drama) {
    const works=content.image?.works || []
    const outputs=(selected:boolean)=>works.flatMap(work=>work.versions
      .filter(v=>!selected || v.key===work.display_version_key)
      .flatMap(v=>v.file_refs.filter(r=>r.purpose==='output').map(r=>r.file_id)))
    const candidates=[
      ...outputs(true),...outputs(false),
      ...(content.creative_video?.shots.map(s=>s.storyboard_file_id) || []),
      ...(content.video?.storyboards.map(s=>s.image_file_id) || []),
      ...(content.music?.songs.map(s=>s.image_file_id) || []),
    ]
    return {file:candidates.find(id=>id && pictures.has(id)) || null, source:''}
  }
  const body=content.ai_short_drama
  for (const ep of body.episodes) for (const scene of ep.scenes) for (const shot of scene.shots) {
    if (shot.image_file_id && pictures.has(shot.image_file_id)) return {file:shot.image_file_id,source:'分镜'}
    const versions=(shot.versions||[]).filter(v=>v.review?.state!=='rejected').map(v=>({
      ...v,file_refs:v.file_refs.filter(r=>['image','storyboard','keyframe','preview'].includes(r.purpose))
    }))
    const frame=stagePreview({...shot,versions},'boards',id=>pictures.get(id))
    if (frame.fileId) return {file:frame.fileId,source:'分镜'}
  }
  for (const asset of body.globals) {
    if (asset.kind!=='location') continue
    for (const selection of asset.selected_versions) {
      const selected=asset.versions.find(v=>v.key===selection.version_key &&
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
