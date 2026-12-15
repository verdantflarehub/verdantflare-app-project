import type { AppSDK,Json } from './types.ts'
import { isLiteralEdit, orderedDramaEdit, proposeText, type DramaChoice } from './drama-edit.ts'
import { accessStatus } from './client.ts'
import { commitID } from './asset-import.ts'

export function literalProposal(original:string,instruction:string):string|undefined {
  // Quoted substitutions and explicit verbatim text must not fall back to a
  // paid service on an ambiguous match. Free-form directions are instructions.
  if (isLiteralEdit(instruction)) {
    return proposeText(original,instruction)
  }
}
export interface RewriteDraft {instruction:string;operation:string;proposal?:string}
export function draftOf(storage:Pick<Storage,'getItem'>,key:string,instruction:string):RewriteDraft|undefined {
  try {
    const draft=JSON.parse(storage.getItem(key)||'null')
    if (draft?.instruction!==instruction || !/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(draft.operation)) return
    if(draft.proposal!=null && typeof draft.proposal!=='string')return
    return draft
  }catch{return}
}
// A failed or outdated capability lookup always leaves the editor local.
// No user text or business target is needed to check availability.
export async function rewriteAvailable(sdk:AppSDK,project:string,revision:string,signal:AbortSignal) {
  return (await checkEditAccess(sdk,project,revision,signal))?.available===true
}
// An authorized editor can work locally even without a text model. A failed
// lookup cannot establish that the editor is still authorized.
export async function checkEditAccess(sdk:AppSDK,project:string,revision:string,signal:AbortSignal) {
  try {
    const response=await sdk.app.request({method:'POST',path:'/api/v1/project/drama_rewrite_available',body:{project_id:project,revision_id:revision}},{signal})
    const data=response.data as Record<string,unknown>|null
    if (!signal.aborted && (accessStatus(response) || accessStatus(data))) throw accessError()
    if(!signal.aborted && response.status===409) throw Object.assign(Error('项目已有更新，请读取最新项目。'),{name:'ProjectRevisionChanged'})
    if (!signal.aborted && response.status===200 && data?.project_id===project && data.revision_id===revision && typeof data.available==='boolean')
      return {available:data.available}
  } catch (error) {
    if (signal.aborted) return
    if (accessStatus(error)) throw accessError()
    if (error instanceof Error && ['ProjectAccessChanged','ProjectRevisionChanged'].includes(error.name)) throw error
  }
}
function accessError() {
  return Object.assign(Error('项目编辑权已变化，请重新打开项目。'),{name:'ProjectAccessChanged'})
}
export function allowsRewrite(choice: DramaChoice) {
  return !choice.documentId && ['shot', 'material', 'deliverable'].includes(choice.target.kind)
}

export async function previewChange(sdk:AppSDK,storage:Storage|undefined,key:string,project:string,revision:string,choice:DramaChoice,instruction:string,signal:AbortSignal,enabled=false){
  if (choice.target.kind === 'new_look' && !/^(?:请)?(?:改为|改成|替换为)[：:]/.test(instruction.trim()))
    return orderedDramaEdit({...choice.target,text:instruction.trim()}).text
  const literal=literalProposal(choice.original,instruction)
  if (literal!==undefined) return orderedDramaEdit({...choice.target,text:literal}).text
  if (!allowsRewrite(choice)) throw Error('此处支持直接编辑或指定替换，请输入“改为：新内容”。')
  const prior=storage && draftOf(storage,key,instruction)
  if (prior?.proposal) return orderedDramaEdit({...choice.target,text:prior.proposal}).text
  if (!enabled || signal.aborted) throw Error('智能改稿未接入。可直接编辑正文，或使用“把「原话」改为「新台词」”。')
  if (!storage) throw Error('浏览器无法暂存请求，请使用直接编辑。')
  const draft=prior??{instruction,operation:commitID()}
  const raw=JSON.stringify(draft)
  storage.setItem(key,raw)
  if (storage.getItem(key)!==raw)throw Error('请允许浏览器保留原请求，避免重复执行。')
  const body={project_id:project,expected_revision_id:revision,operation_id:draft.operation,target:choice.target,instruction}
  const response=await sdk.app.request({method:'POST',path:'/api/v1/project/drama_rewrite',body:body as Json},{signal}).catch(error=>{
    if(accessStatus(error)) throw accessError()
    throw Error('暂未取得改稿，请核对原请求。')
  })
  if (signal.aborted || storage.getItem(key)!==raw)throw Error('请求上下文已变化。')
  const data=response.data as Record<string,unknown>|null
  if(accessStatus(response)||accessStatus(data))throw accessError()
  if (response.status!==200) {
    if(data?.code==='CONTENT_NOT_READY'||response.status===404)throw Object.assign(Error('当前工作站尚未配置文本改稿服务。要求已保留，可直接编辑或指定替换。'),{name:'RewriteUnavailable'})
    if(response.status===409)throw Error('原稿已经更新，请先核对最新内容。')
    throw Error('暂未取得改稿，请重试原请求。')
  }
  const target=data?.target as Record<string,unknown>|undefined
  if(data?.project_id!==project||data.revision_id!==revision||data.operation_id!==draft.operation||
     !target||Object.keys(target).length!==Object.keys(choice.target).length||
     Object.entries(choice.target).some(([k,v])=>target[k]!==v)||typeof data.text!=='string')throw Error('返回的改稿与当前对象不匹配。')
  const proposal=orderedDramaEdit({...choice.target,text:data.text}).text
  storage.setItem(key,JSON.stringify({...draft,proposal}))
  return proposal
}
