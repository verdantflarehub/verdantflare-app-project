import type { ProjectContent,ProjectFile,AssetRef } from './project-content.ts'

export function sourceTargets(content:ProjectContent|null,files:ProjectFile[]){
  const entries:{key:string;label:string}[]=[]
  const add=(key:string,label:string)=>entries.push({key,label})
  for(const g of content?.ai_short_drama?.globals||[]){
    add('material/'+g.key,g.name)
    for(const state of g.states)add('material/'+g.key+'/'+state.key,g.name+' · '+state.name)
  }
  for(const c of content?.video?.cast||[])add('cast/'+c.key,'人物 · '+c.name)
  for(const board of content?.video?.storyboards||[])add('board/'+board.key,'分镜 · '+board.title)
  content?.creative_video?.shots.forEach((shot,i)=>add('shot/'+shot.key,'第 '+(i+1)+' 镜'))
  for(const song of content?.music?.songs||[])add('song/'+song.key,'歌曲 · '+song.title)
  for(const mv of content?.music?.mvs||[])add('mv/'+mv.key,'MV · '+mv.title)
  for(const file of files)if(!['metadata','domain','domain_document','review','entry'].includes(file.role||''))
    add('file/'+file.file_id,'文件 · '+file.path.split('/').slice(-2).join('/'))
  return entries
}
export function unassignedSources(content:ProjectContent|null,refs:AssetRef[]){
  const used = new Set<string>()
  for(const item of [...content?.ai_short_drama?.globals||[],...content?.ai_short_drama?.continuity||[]]){
    if(item.asset_id && item.asset_version_id)used.add(item.asset_id+'/'+item.asset_version_id)
  }
  const work=content?.creative_video
  for(const source of [work?.music_source,...(work?.edits||[]).map(e=>e.music_source)]){
    if(source?.kind==='world_asset')used.add(source.asset_id+'/'+source.asset_version_id)
  }
  return refs.filter(r=>!r.target&&!used.has(r.asset_id+'/'+r.asset_version_id))
}
