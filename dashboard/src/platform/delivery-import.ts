import { accessStatus } from './client.ts'
import { commitID, type RecoveryStorage } from './asset-import.ts'
import type { AppSDK, Context, Json } from './types.ts'
import type { ContentRef, ProjectOpen, ProjectContent } from './project-content.ts'

export const outputKinds = {master:'成片',edit:'剪辑表',project:'后期工程',other:'其他原件'}
export type OutputKind=keyof typeof outputKinds
export type SavedUpload = {
  project_id:string; expected_revision_id:string; commit_id:string; write_id:string
  episode_key?:string; filename:string; kind:OutputKind; mime:string; size:number; sha256:string
  content_ref?:ContentRef
  media?:true; artifact_id?:string; conflict_revision_id?:string
}
const id=(s:unknown)=>typeof s==='string'&&/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(s)
const identity=(c:Readonly<Context>)=>[c.userId,c.organizationId,c.stationId,c.appId,c.installationId]
const key=(c:Readonly<Context>,project:string)=>'project.delivery.'+JSON.stringify([...identity(c),project])
const invalid=():never=>{throw Error('上传回执与原操作不一致，请核对原文件。')}
const validName=(name:string)=>typeof name==='string'&&!!name.trim()&&Array.from(name).length<=256&&!/[\\/:*?"<>|\u0000-\u001f\u007f]|[. ]$/u.test(name)&&!/^(?:\.vf$|con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³])(?:\.|$)/i.test(name)
function validRef(ref:ContentRef){return ref && id(ref.artifact_id)&&id(ref.store_id)&&id(ref.version_id)}
const mediaType=(mime:string)=>/^(image|video|audio|model)\//.test(mime)
const fixedID=(v:unknown):v is string=>typeof v==='string'&&v.startsWith('vfa1_')&&id(v.slice(5))
function check(r:SavedUpload,project:string) {
  if (!r || r.project_id!==project || ![project,r.expected_revision_id,r.commit_id,r.write_id].every(id) ||
    !Object.hasOwn(outputKinds,r.kind)||!validName(r.filename)||!Number.isSafeInteger(r.size)||r.size<1||r.size>64*1024*1024||
    !/^[a-f0-9]{64}$/.test(r.sha256)||!/^[a-z0-9!#$&^_.+-]+\/[a-z0-9!#$&^_.+-]+$/i.test(r.mime)||
    (r.media!==undefined&&(r.media!==true||!mediaType(r.mime)||r.content_ref!==undefined))||
    (r.artifact_id!==undefined&&(!r.media||!fixedID(r.artifact_id)))||
    (r.conflict_revision_id!==undefined&&(!id(r.conflict_revision_id)||(!r.content_ref&&!r.artifact_id)))||
    (r.episode_key!=null&&!/^[A-Za-z0-9_-]{1,64}$/.test(r.episode_key))||(r.content_ref&&!validRef(r.content_ref))) invalid()
}
export function outputKey(r:SavedUpload){return 'upload_'+r.commit_id.replaceAll('-','')}
export function verifyOutput(r:SavedUpload,p:ProjectOpen,c:ProjectContent){
  const entry=c.ai_short_drama?.deliverables.find(d=>d.key===outputKey(r))
  const f=p.manifest.files.find(v=>v.file_id===entry?.file_ids[0])
  if(p.project_id!==r.project_id||p.parent_revision_id!==r.expected_revision_id||!entry||entry.file_ids.length!==1||
     (entry.episode_key||'')!==(r.episode_key||'')||entry.title!==r.filename||!f||!validRef(f.content_ref)||
     f.path!=='deliverables/'+r.kind+'/'+r.commit_id+'/'+r.filename||f.role!=='deliverable'||
     (r.artifact_id ? r.artifact_id!=="vfa1_"+f.content_ref.version_id : !r.content_ref||
     f.content_ref.store_id!==r.content_ref.store_id||f.content_ref.artifact_id!==r.content_ref.artifact_id||
     f.content_ref.version_id!==r.content_ref.version_id)) invalid()
}
export function uploadAccessDenied(error:unknown) {
  return accessStatus(error)!==undefined
}
function denied():never {
  throw Object.assign(Error('当前会话或上传权限已变化，请重新打开项目。'),{code:'PERMISSION_DENIED'})
}
export function deliveryUploader(sdk:AppSDK,storage:RecoveryStorage,project:string,fetcher:typeof fetch=fetch,referenceObject?:string) {
  const ctx={...sdk.context.get()}, scope=key(ctx,project)+(referenceObject?':reference:'+referenceObject:''), controller=new AbortController(), signal=controller.signal
  let hidden=false, generation=0, revoked=false
  function suspend(){
    if(globalThis.document?.visibilityState==='hidden') generation++
  }
  function interrupted(start:number){
    return hidden || globalThis.document?.visibilityState==='hidden' || generation!==start
  }
  async function withAccess<T>(run:()=>Promise<T>){
    if(revoked) denied()
    try { return await run() }
    catch(error){
      if(!uploadAccessDenied(error)) throw error
      revoked=true
      denied()
    }
  }
  if(ctx.appId!=='project'||!id(project)) invalid()
  function live(){
    const next=sdk.context.get()
    if(signal.aborted||key(next,project)!==key(ctx,project)||next.contextRevision!==ctx.contextRevision) throw Error('项目会话已变化，请重新打开成果页。')
  }
  function pending():SavedUpload|undefined{
    live()
    const raw=storage.getItem(scope)
    if(!raw)return
    const r=JSON.parse(raw) as SavedUpload
    check(r,project)
    return r
  }
  function same(expected?:SavedUpload){
    if(JSON.stringify(pending())!==JSON.stringify(expected))throw Error('这笔上传已在其他页面变化，请重新核对。')
  }
  function persist(r:SavedUpload,previous?:SavedUpload){
    check(r,project)
    same(previous)
    storage.setItem(scope,JSON.stringify(r))
    same(r)
  }
  async function transfer(file:File,revision:string,kind:OutputKind,episode:string){
    const start=generation
    if(interrupted(start))throw Error('请回到成果页再上传。')
    const prior=pending()
    const filename=file.name.normalize('NFC')
    if(!validName(filename))throw Error('文件名无法用于项目，请调整后再选。')
    if(!file.size)throw Error('不能上传空文件。')
    const mime=/^[a-z0-9!#$&^_.+-]+\/[a-z0-9!#$&^_.+-]+$/i.test(file.type)?file.type.toLowerCase():'application/octet-stream'
    if(file.size>64*1024*1024)throw Error('网页单个文件上限为 64 MiB，请通过桌面端处理较大的原件。')
    if(/(?:\/|\+)json$/.test(mime)&&file.size>4*1024*1024)throw Error('网页 JSON 文件上限为 4 MiB。')
    if(prior && (prior.content_ref||prior.artifact_id||prior.expected_revision_id!==revision||prior.kind!==kind||prior.episode_key!==(episode||undefined)||prior.filename!==filename||prior.size!==file.size||prior.mime!==mime))throw Error('请重新选择上次上传的同一份原件。')
    const buffer=await file.arrayBuffer()
    const sha256=Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',buffer)),v=>v.toString(16).padStart(2,'0')).join('')
    if(prior&&prior.sha256!==sha256) throw Error('文件内容已变化，请重新选择原件。')
    const r:SavedUpload=prior??{...(mediaType(mime)?{media:true}:{}),project_id:project,expected_revision_id:revision,commit_id:commitID(),write_id:commitID(),kind,filename,size:file.size,mime,sha256,...(episode?{episode_key:episode}:{})}
    if(interrupted(start))throw Error('页面已切换，请返回后重新选择原件。')
    persist(r,prior)
    const intent={mode:r.media?'prepare_media':'prepare',write_id:r.write_id,source:{kind:'user_import',project_id:project},size:r.size,sha256,mime}
    const result=await sdk.capabilities.call('artifact.write',intent,{signal}) as Record<string,unknown>
    same(r)
    if(interrupted(start))throw Error('页面已切换，未传输原件。请重新选择原文件。')
    function acceptMedia(hit:Record<string,unknown>){
      if(!hit||Object.keys(hit).sort().join(',')!=='artifact_id,mime,sha256,size,status'||hit.status!=='hit'||
        !fixedID(hit.artifact_id)||hit.sha256!==sha256||hit.size!==file.size||hit.mime!==mime)return invalid()
      const done={...r,artifact_id:hit.artifact_id}
      persist(done,r)
      if(interrupted(start))throw Error('原件已上传，请返回成果页继续核对。')
      return done
    }
    if(r.media){
      if(result?.status==='hit')return acceptMedia(result)
      if(result?.status==='pending'||result?.status==='ambiguous')throw Error('原件尚未确认，请保留原操作并核对。')
      if(result?.status!=='prepared'||Object.keys(result).sort().join(',')!=='content_path,status')return invalid()
    }
    const u=result?.upload as Record<string,string>
    if(!r.media&&(!u||!id(u.upload_id)||!id(u.artifact_id)||!id(u.version_id)||!['prepared','committed'].includes(u.state)))return invalid()
    const path=r.media?result.content_path:u.content_path
    if(typeof path!=='string'||!/^\/studio\/dashboards\/[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\/uploads\/[a-f0-9-]{36}$/.test(path)||!path.endsWith('/'+r.write_id))return invalid()
    const response=await fetcher(path,{method:'PUT',credentials:'same-origin',redirect:'error',cache:'no-store',signal,
      headers:{'Content-Type':'application/octet-stream','X-Artifact-Metadata':JSON.stringify(intent)},body:buffer})
    if(uploadAccessDenied(response))denied()
    if(!response.ok||response.redirected||!response.body)throw Error('未收到上传回执，请重新选择同一文件。')
    const reader=response.body.getReader(), receipt=new Uint8Array(65536)
    let offset=0
    try{
      for(;;){
        const part=await reader.read()
        if(part.done) break
        if(offset+part.value.length>receipt.length){await reader.cancel();return invalid()}
        receipt.set(part.value,offset);offset+=part.value.length
      }
    }finally{reader.releaseLock()}
    const reply=JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(receipt.subarray(0,offset)))
    if(r.media)return acceptMedia(reply)
    const v=reply?.version
    if(!v||!validRef(v)||v.schema_version!==2||v.organization_id!==ctx.organizationId||v.created_by!==ctx.userId||
      v.artifact_id!==u.artifact_id||v.version_id!==u.version_id||v.size!==file.size||v.sha256!==sha256||v.mime!==mime||
      v.source?.kind!=='user_import'||v.source.project_id!==project||Object.keys(v.source).length!==2)return invalid()
    const done={...r,content_ref:{store_id:v.store_id,artifact_id:v.artifact_id,version_id:v.version_id}}
    persist(done,r)
    if(interrupted(start))throw Error('原件已上传，请返回成果页继续核对。')
    return done
  }
  async function register(r:SavedUpload){
    const start=generation
    if(interrupted(start))throw Error('原件已上传，请返回成果页继续核对。')
    same(r)
    if(!r.content_ref&&!r.artifact_id)return invalid()
    const body={project_id:r.project_id,expected_revision_id:r.expected_revision_id,commit_id:r.commit_id,filename:r.filename,kind:r.kind,
      ...(r.episode_key?{episode_key:r.episode_key}:{}),sha256:r.sha256,...(r.artifact_id?{artifact_id:r.artifact_id}:{content_ref:{store_id:r.content_ref!.store_id,artifact_id:r.content_ref!.artifact_id,version_id:r.content_ref!.version_id}})}
    const res=await sdk.app.request({method:'POST',path:'/api/v1/project/delivery_import',body:body as Json},{signal})
    same(r)
    const result=res.data as {project_id?:string;revision_id?:string;code?:string}
    if(uploadAccessDenied(res)||uploadAccessDenied(result))denied()
    if(interrupted(start))throw Error('登记结果待核对，请返回成果页继续核对。')
    if(res.status===409&&result?.code==='TARGET_MISMATCH'&&r.artifact_id&&r.kind==='master'&&r.episode_key){
      // A definitive mismatch cannot be retried with the same fixed original.
      same(r)
      storage.removeItem(scope)
      throw Error('这条原片未在本集选用。请选择本集已选用的原片，或上传剪辑后的成片。')
    }
    if(res.status===409&&result?.code==='REVISION_CONFLICT'){
      const current=(res.data as {details?:{current_revision_id?:string}}).details?.current_revision_id
      if(current&&id(current)&&current!==r.expected_revision_id)persist({...r,conflict_revision_id:current},r)
      throw Error('项目已更新。请刷新核对，原件未覆盖任何成果。')
    }
    if(res.status!==200||result?.project_id!==project||!id(result.revision_id))throw Error('尚未确认成果登记，请继续核对原提交。')
    return result.revision_id!
  }
  const stops=[sdk.context.subscribe(()=>{try{live()}catch{controller.abort()}}),sdk.lifecycle.subscribe(event=>{
    hidden=event==='hidden'
    if(hidden)generation++
    if(event==='dispose')controller.abort()
  })]
  globalThis.document?.addEventListener?.('visibilitychange',suspend)
  // Serialize writers from tabs sharing this recovery slot. The snapshot
  // checks still reject changes made by older clients outside the lock.
  async function exclusive<T>(run:()=>Promise<T>):Promise<T>{
    const locks=globalThis.navigator?.locks
    return locks?await locks.request(scope,{mode:'exclusive',ifAvailable:true},async lock=>{
      if(!lock)throw Error('这笔上传已在其他页面变化，请重新核对。')
      return run()
    }):run()
  }
  return {
    pending,
    resume(r:SavedUpload,revision:string){
      if(revoked)denied()
      same(r)
      if(!r.conflict_revision_id)return r
      if(revision!==r.conflict_revision_id)throw Error('请先核对冲突对应的项目修订。')
      const {conflict_revision_id,...prior}=r
      const next={...prior,expected_revision_id:revision,commit_id:commitID()}
      persist(next,r)
      return next
    },
    transfer:(...args:Parameters<typeof transfer>)=>withAccess(()=>exclusive(()=>transfer(...args))),
    register:(r:SavedUpload)=>withAccess(()=>exclusive(()=>register(r))),
    clear(r:SavedUpload){if(revoked)denied();same(r);storage.removeItem(scope)},
    dispose(){
      globalThis.document?.removeEventListener?.('visibilitychange',suspend)
      controller.abort()
      stops.forEach(stop=>stop())
    }
  }
}
