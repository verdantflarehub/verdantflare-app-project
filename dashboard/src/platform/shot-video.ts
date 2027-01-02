import type {DramaShot,ProjectContent,ProjectFile,ProjectOpen} from './project-content.ts'
import {mediaKind,shotOriginals,dramaDocumentVersion,previewInputsFor,type Workbench,type WorkField} from './workbench.ts'

// Creative deliveries can include both landscape and portrait versions.
// Only one unambiguous ratio can seed a new storyboard or shot.
export function projectAspect(content?:ProjectContent|null) {
  const explicit=content?.ai_short_drama?.aspect ?? content?.video?.aspect
  if(explicit){
    const match=/^(\d{1,5}(?:\.\d{1,4})?)\s*[:：∶]\s*(\d{1,5}(?:\.\d{1,4})?)$/.exec(explicit.trim())
    if(match && Number(match[1])>0 && Number(match[2])>0)return Number(match[1])+':'+Number(match[2])
    return
  }
  let ratio:string|undefined
  for(const {width,height} of content?.creative_video?.delivery_variants ?? []){
    if(!Number.isSafeInteger(width) || !Number.isSafeInteger(height) || width<=0 || height<=0)return
    let a=width,b=height
    while(b)[a,b]=[b,a%b]
    const next=width/a+':'+height/a
    if(ratio && ratio!==next)return
    ratio=next
  }
  return ratio
}

// Follow the producer's lineage. A review or re-import never makes an older take newer.
export function shotVideoChoices(shot:DramaShot,files:Map<string,ProjectFile>,current?:string) {
  const versions=(shot.versions||[]).filter(v=>v.purpose==='shot_video')
  const parents=new Map(versions.map(v=>[v.key,v.parent_version_key]))
  const superseded=new Set<string>()
  const eligible:[string,string][]=[]
  const registered=new Set<string>(),playable=new Set<string>(),heads=new Set<string>()
  for(const v of versions)for(const r of v.file_refs) {
    if(r.purpose!=='video')continue
    registered.add(r.file_id)
    const file=files.get(r.file_id)
    if(!file || mediaKind(file.path)!=='video' || v.review?.state==='rejected' ||
       !r.content_ref?.version_id || r.content_ref.version_id!==file.content_ref.version_id ||
       r.content_ref.artifact_id!==file.content_ref.artifact_id || r.content_ref.store_id!==file.content_ref.store_id)continue
    playable.add(file.file_id)
    eligible.push([v.key,file.file_id])
    // Only playable descendants supersede a take. A failed final revision
    // leaves the previous cut playable, including across a rejected middle step.
    let parent=v.parent_version_key
    while (parent && !superseded.has(parent)) {
      superseded.add(parent)
      parent=parents.get(parent) ?? null
    }
  }
  for (const [key,id] of eligible) if (!superseded.has(key)) heads.add(id)
  for(const id of shot.result_file_ids||[])if(!registered.has(id) && mediaKind(files.get(id)?.path||'')==='video'){
    playable.add(id)
    heads.add(id)
  }
  const fallback = heads.size===1 ? [...heads][0] : [current,shot.selected_result_file_id,...[...playable].reverse()].find(id=>!!id && playable.has(id)) || undefined
  return {fallback, ids:[...playable]}
}

export function shotVideo(shot:DramaShot,files:Map<string,ProjectFile>,current?:string) {
  return shotVideoChoices(shot,files,current).fallback
}

export function linkedVideo(project:ProjectOpen,shot?:DramaShot){
  const run=shot?.run_ref
  if(!run || run.service_id!=='video' || !/^(video_(?:task|order)_[0-9a-f]{32}|vec-[0-9]{14}-[0-9]{4,})$/.test(run.run_id))return
  if(project.manifest.run_refs?.filter(r=>r.service_id==='video' && r.run_id===run.run_id).length===1)return run.run_id
}

// The overview and shooting desk must resolve the same clip. Only a take
// explicitly listed by its shot is eligible, never a project-wide reference.
export function filmCandidates(content: ProjectContent | null, files: Map<string, ProjectFile>) {
  const clips = new Map<string, string[]>()
  const video = (id: string) => mediaKind(files.get(id)?.path || '') === 'video'
  for (const board of content?.video?.storyboards || []) {
    const ids = board.result_file_ids?.filter(video)
    if (ids?.length) clips.set('board/' + board.key, [...new Set(ids)])
  }
  const film = content?.creative_video
  if (film) {
    const takes = new Map((film.takes||[]).map(t => [t.key, t]))
    for (const shot of film.shots || []) {
      const key = 'shot/' + shot.key
      const ids: string[] = []
      for (const id of shot.take_keys || []) {
        const take = takes.get(id)
        if (take?.shot_key !== shot.key || !take.file_id || !video(take.file_id) ||
            !['selected','candidate','approved'].includes(take.status)) continue
        if (take.status === 'selected') ids.unshift(take.file_id)
        else ids.push(take.file_id)
      }
      if (ids.length) clips.set(key,[...new Set(ids)])
    }
  }
  return clips
}

export function filmClips(content: ProjectContent | null, files: Map<string, ProjectFile>) {
  return new Map([...filmCandidates(content, files)].map(([key, ids]) => [key, ids[0]]))
}

// Match Project's source revision, exact shot, adoption and picture version.
export function shotInputs(project:ProjectOpen, object:string, row:Record<string,WorkField>, pin:WorkField) {
  return [previewInputsFor(project,row),object,dramaDocumentVersion(project),pin.version,pin.file_version].join('|')
}

// An uploaded comparison has no producer timestamp. Keep it out of the
// receipt comparison and use it only when there is no playable result.
export function filmPreviews(takes:string[]|undefined, current:string[], originals:string[] = []) {
  const ids = [...new Set([...current,...(takes ?? [])])]
  return ids.length ? ids : originals.slice(0,1)
}

export function originalLabel(index:number) {
  return index === 0 ? '最近导入的原片' : '历史原片 ' + index
}

// A workbench receipt or an import can point to the same original as a
// rejected take. Keep that decision local to its shot, even across file aliases.
export function rejectedVideos(content: Pick<ProjectContent,'creative_video'|'ai_short_drama'> | null, files:Map<string,ProjectFile>) {
  const rejected = new Map<string,Set<string>>()
  function exclude(key:string, id:string) {
    const version = files.get(id)?.content_ref.version_id
    if (!version) return
    const ids = rejected.get(key) ?? new Set<string>()
    ids.add(version)
    rejected.set(key,ids)
  }
  for (const take of content?.creative_video?.takes ?? []) {
    if (take.file_id && (take.status==='rejected' || take.status==='failed')) exclude('shot/'+take.shot_key,take.file_id)
  }
  for (const ep of content?.ai_short_drama?.episodes ?? []) for (const scene of ep.scenes) for (const shot of scene.shots) {
    for (const v of shot.versions ?? []) {
      if (v.purpose!=='shot_video' || v.review?.state!=='rejected') continue
      for (const ref of v.file_refs) if (ref.purpose==='video') exclude(['shot',ep.key,scene.key,shot.key].join('/'),ref.file_id)
    }
  }
  return rejected
}

export function personalVideos(project:ProjectOpen, object:string, board:Workbench, files:Map<string,ProjectFile>, rejected?:ReadonlySet<string>) {
  const row=board[object]
  const inputs=row?.generation?.candidate_inputs
  const pin=board[object.replace(/^[^/]+\//,'frame/')]?.adopted
  const originals=shotOriginals(row).flatMap(([id,version])=>{
    const file=files.get(id)
    return file && !rejected?.has(version) && file.content_ref.version_id===version && /[.]mp4$/i.test(file.path) ? [id] : []
  })
  const history:string[]=[], current:string[]=[]
  if (!inputs || !row.generation.human) return {history,current,originals,previous:undefined}
  let previous:string | undefined
  const stamp=pin?.human && files.get(pin.value)?.content_ref.version_id===pin.file_version &&
    shotInputs(project,object,row,pin)
  // Every board edit replaces the shared document. For playback only, compare
  // the shot key, adoption commit and fixed image separately from that document.
  const sameBoard=stamp && '|'+pin.version+'|'+pin.file_version
  let previousLabel: string | undefined
  for (const file of files.values()) {
    const source=inputs[file.content_ref.version_id]
    if (!source || source.split('|').at(-4)!==object || mediaKind(file.path)!=='video') continue
    history.push(file.file_id)
    if (rejected?.has(file.content_ref.version_id)) continue
    // An edit or an in-flight retake may leave only the last take. Show it
    // for comparison if the storyboard itself is unchanged, never as input.
    if (sameBoard && source!==stamp && row.candidate?.human && row.candidate.value===file.file_id &&
        row.candidate.file_version===file.content_ref.version_id && source.endsWith(sameBoard)) {
      previous=file.file_id
      previousLabel=source.split('|').at(-3)===dramaDocumentVersion(project)
        ? '上一版视频 · 拍摄要求已修改' : '上一版视频'
    }
    if (stamp===source) {
      if (row.candidate?.value===file.file_id && row.candidate.file_version===file.content_ref.version_id) current.unshift(file.file_id)
      else current.push(file.file_id)
    }
  }
  return {history,current,originals,previous,previousLabel}
}
