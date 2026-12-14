import type { DramaBody,DramaChoice,DramaTarget } from './drama-edit.ts'
import type { ProjectOpen } from './project-content.ts'

export function isManuscript(target:DramaTarget){
  return ['screenplay','episode_script','biography'].includes(target.kind)
}
// Build once per displayed revision, even for a hundred episodes.
export function manuscriptIndex(body:DramaBody, project:ProjectOpen) {
  const m = project.manifest
  const blocked = new Set(m.domain_documents.map(d=>d.file_id))
  if (m.entry_document_id) blocked.add(m.entry_document_id)
  const roles = new Map<string,string | undefined>()
  for (const f of m.files) {
    if (roles.has(f.file_id)) blocked.add(f.file_id)
    roles.set(f.file_id,f.role)
  }
  function pin(owner:Pick<DramaBody['globals'][number],'versions'>) {
    for (const v of owner.versions ?? []) for (const ref of v.file_refs) blocked.add(ref.file_id)
  }
  const episodes = new Map<string,string | null>()
  const used = new Set<string>(), shared = new Set<string>()
  for (const ep of body.episodes) {
    episodes.set(ep.key,episodes.has(ep.key) ? null : ep.script_file_id)
    if (ep.script_file_id) {
      if (used.has(ep.script_file_id)) shared.add(ep.script_file_id)
      used.add(ep.script_file_id)
    }
    for (const scene of ep.scenes ?? []) for (const shot of scene.shots) pin(shot)
  }
  for (const item of body.deliverables ?? []) pin(item)
  for (const item of body.globals) pin(item)

  function resolve(target:DramaTarget) {
    let id:string|null|undefined
    if(target.kind==='screenplay'&&target.key==='full')id=body.script_file_id
    if(target.kind==='episode_script'){
      id=episodes.get(target.key)
      if(!id||id===body.script_file_id||shared.has(id))return
    }
    if(target.kind==='biography'){
      const owners=body.globals.filter(g=>g.key===target.key)
      const refs=owners[0]?.definition_refs
      if(owners.length!==1||owners[0].kind!=='character'||refs?.length!==1||refs[0].anchor)return
      id=refs[0].file_id
      if(body.globals.some(g=>g.key!==target.key&&g.definition_refs.some(r=>r.file_id===id)))return
    }
    if(id&&!blocked.has(id)&&roles.get(id)===(target.kind==='biography'?'character_bio':'script'))return id
  }
  function choice(target:DramaTarget,label:string):DramaChoice[]{
    const documentId=resolve(target)
    return documentId?[{target,label,documentId,original:''}]:[]
  }
  return {resolve,choice}
}
export function manuscriptID(body:DramaBody,project:ProjectOpen,target:DramaTarget){
  return manuscriptIndex(body,project).resolve(target)
}
export function manuscriptText(doc:{mime:string;text:string}){
  if(!['text/plain','text/markdown'].includes(doc.mime)||doc.text.includes('\0'))throw Error('当前原稿格式仅支持阅读。')
  if(new TextEncoder().encode(doc.text).length>128*1024)throw Error('这份原稿超过 128 KiB，请在原文件中编辑。')
  return doc.text
}
