export type ObjectText = {
  kind:'board'|'cast'|'overview'|'brief'|'song'|'mv'
  key:string
  title:string
  before:string
}

export function updateObjectText(doc:Record<string,any>, target:ObjectText, proposal:string){
  const {kind,key,before}=target
  const fields={
    board:[doc.video?.storyboards,'overview'],cast:[doc.video?.cast,'name'],
    song:[doc.music?.songs,'overview'],mv:[doc.music?.mvs,'overview'],
    brief:[[doc.creative_video?.brief],'goal'],overview:[[doc],'overview']
  } as const
  const [items,field]=fields[kind]
  const matches=items?.filter((item?:Record<string,unknown>)=>item && (kind==='overview'? doc.category==='video':item.key===key))
  if(matches?.length!==1 || (matches[0][field]??'')!==before)throw Error('当前对象已变化，请刷新作品。')
  if(!proposal.trim() || proposal===before)throw Error('请填写新的内容。')
  matches[0][field]=proposal
}
