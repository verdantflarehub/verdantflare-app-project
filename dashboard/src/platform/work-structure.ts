import type { DramaEpisode } from './project-content.ts'

export function singleFilm(format:unknown, episodes:DramaEpisode[]){
  return (format==='film'||format==='short_film') && episodes.length<=1
}

// Only use a season explicitly present in the display title. Preserve the original order and key.
export function seasonOf(title:string){
  return title.match(/^(?:第[〇零一二三四五六七八九十百0-9]+季|S[0-9]+(?=E|[ ._-]))/i)?.[0] || ''
}

export function episodeMatches(title:string, index:number, search:string){
  const term=search.trim().toLocaleLowerCase()
  return !term || (/^\d+$/.test(term) ? index+1===Number(term) || title.match(/第\s*(\d+)\s*集|E(\d+)/i)?.slice(1).some(n=>Number(n)===Number(term)) : title.toLocaleLowerCase().includes(term))
}

const emptyVideoStages:Record<string,string>={
  brief:'尚未填写创作任务书。',
  cast:'还没有登记拍摄物料或授权资料。',
  storyboards:'还没有安排分镜。',
  shots:'还没有拍摄素材。',
  quality:'暂时没有可供选用的镜头。',
  edit:'还没有剪辑方案。',
  delivery:'还没有导出的成片。'
}
export const emptyStage=(stage?:string)=>emptyVideoStages[stage||'']||'暂时没有相关成果。'
