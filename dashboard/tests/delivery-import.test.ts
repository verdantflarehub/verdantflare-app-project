import test from 'node:test'
import assert from 'node:assert/strict'
import {renderer} from './vue-render.ts'
import {deliveryUploader,verifyOutput,outputKey} from '../src/platform/delivery-import.ts'
const id=(i:number)=>'01900000-0000-7000-8000-'+String(i).padStart(12,'0')
const sample=(text='example')=>new File([text],'剪辑工程.xml',{type:'application/xml'})
function fixture(){
 const user={appId:'project',userId:id(1),organizationId:id(2),stationId:id(3),contextRevision:'one',installationId:id(4)}
 const map=new Map<string,string>(),store={getItem:(k:string)=>map.get(k)??null,setItem:(k:string,v:string)=>map.set(k,v),removeItem:(k:string)=>map.delete(k)}
 const writes:any[]=[],imports:any[]=[]
 const f={media:'prepared',conflict:false,denial:'',puts:0,afterPrepare:()=>{},afterPut:()=>{},offsite:false,wrongUser:false,lostTransfer:false,lostSave:false,hidden:()=>{},active:()=>{},store,writes,imports,user}
 const hit=(v:any)=>({status:'hit',artifact_id:'vfa1_'+id(6),size:v.size,mime:v.mime,sha256:v.sha256})
 const sdk={
  context:{get:()=>({...user}),subscribe:()=>()=>{}},
  lifecycle:{subscribe:cb=>{f.hidden=()=>cb('hidden');f.active=()=>cb('active');return ()=>{}}},
  capabilities:{call:async(name,intent)=>{
   assert.equal(name,'artifact.write')
   writes.push(intent)
   f.afterPrepare()
   if(f.denial==='prepare')throw Object.assign(Error(),{code:'CONTENT_DENIED'})
   if(intent.mode==='prepare_media'){
    if(f.media==='hit')return hit(intent)
    if(f.media!=='prepared')return {status:f.media}
    return {status:'prepared',content_path:'/studio/dashboards/01900000-0000-4000-8000-000000000000/uploads/'+intent.write_id}
   }
   return {upload:{state:'prepared',upload_id:id(5),version_id:id(6),artifact_id:id(7),content_path:(f.offsite?'https://example.invalid':'')+'/studio/dashboards/01900000-0000-4000-8000-000000000000/uploads/'+intent.write_id}}
  }},
  app:{request:async req=>{
   imports.push(req)
   if(f.denial==='scope')return {status:409,data:{code:'TARGET_MISMATCH'}}
   if(f.conflict)return {status:409,data:{code:'REVISION_CONFLICT',details:{current_revision_id:id(12)}}}
   if(f.denial==='register')return {status:403,data:{code:'PERMISSION_DENIED'}}
   if(f.lostSave)throw Error('lost')
   return {status:200,data:{project_id:id(8),revision_id:id(11)}}
  }},
 }
 const transfer=async (path,init)=>{
  assert.match(path,/^\/studio\/dashboards\//)
  assert.equal(init.redirect,'error')
  f.puts++
  f.afterPut()
  if(f.denial==='transfer')return new Response(null,{status:401})
  if(f.lostTransfer)throw Error('lost')
  const intent=writes.at(-1)
  if(intent.mode==='prepare_media')return Response.json(hit(intent))
  return Response.json({version:{...intent,created_by:f.wrongUser?id(3):user.userId,schema_version:2,organization_id:user.organizationId,artifact_id:id(7),version_id:id(6),store_id:id(9)}})
 }
 return Object.assign(f,{client:()=>deliveryUploader(sdk,store,id(8),transfer)})
}
test('leaving and returning during preparation stops transfer, after transfer preserves just its receipt',async()=>{
 for(const phase of ['afterPrepare','afterPut'] as const){
  const f=fixture(),client=f.client()
  f[phase]=()=>{f.hidden();f.active()}
  await assert.rejects(client.transfer(sample(),id(10),'project',''),/切换|返回成果页/)
  const pending=client.pending()!
  assert.equal(f.puts,phase==='afterPrepare'?0:1)
  assert.equal(!!pending.content_ref,phase==='afterPut')
  assert.equal(f.imports.length,0)
  f[phase]=()=>{}
  const restored=pending.content_ref?pending:await client.transfer(sample(),id(10),'project','')
  assert.equal(await client.register(restored),id(11))
  assert.equal(f.puts,1)
  assert.equal(f.imports[0].body.commit_id,pending.commit_id)
  client.dispose()
 }
})
test('denied prepare, transfer or registration blocks retries and preserves the original operation',async()=>{
 for(const phase of ['prepare','transfer','register']){
  const f=fixture(),c=f.client()
  f.denial=phase
  const upload=()=>c.transfer(sample(),id(10),'master','')
  if(phase==='register') await upload()
  await assert.rejects(phase==='register'?c.register(c.pending()!):upload(),/权限已变化/)
  const r=c.pending()!
  assert.ok(r.write_id)
  assert.equal(!!r.content_ref,phase==='register')
  f.denial=''
  await assert.rejects(upload(),/权限已变化/)
  await assert.rejects(c.register(r),/权限已变化/)
  assert.throws(()=>c.clear(r),/权限已变化/)
  assert.deepEqual(c.pending(),r)
  assert.equal(f.writes.length,1)
  assert.equal(f.puts,phase==='prepare'?0:1)
  assert.equal(f.imports.length,phase==='register'?1:0)
  c.dispose()
 }
})
test('denial during registration or readback closes upload controls without discarding the receipt',async t=>{
 const f=fixture()
 const saved=await f.client().transfer(sample(),id(10),'project','')
 const before=JSON.stringify(saved)
 const storage={getItem:()=>before,setItem:()=>assert.fail(),removeItem:()=>assert.fail()}
 const old=Object.getOwnPropertyDescriptor(globalThis,'window')
 Object.defineProperty(globalThis,'window',{configurable:true,value:{localStorage:storage}})
 t.after(()=>{if(old)Object.defineProperty(globalThis,'window',old);else Reflect.deleteProperty(globalThis,'window')})
 for(const denied of ['register','readback']){
  let attempts=0,reads=0
  const view=renderer({request:async()=>{
   attempts++
   if(denied==='register')return {status:403,data:{code:'PERMISSION_DENIED'}}
   return {status:200,data:{project_id:id(8),revision_id:id(12)}}
  },read:async()=>{reads++;throw Object.assign(Error(),{code:'CONTENT_DENIED'})}})
  const panel=await view.mount('components/drama/DeliveryImport.vue',{reader:{
   project:{project_id:id(8),revision_id:id(10),head_revision_id:id(10),can_write:true},
   content:{ai_short_drama:{episodes:[]}}
  }})
  try{
   await panel.click('resume-delivery')
   assert.match(panel.html(),/原记录已保留/)
   assert.doesNotMatch(panel.html(),/选择文件上传|继续核对|清除本地记录|剪辑工程|已登记为项目成果/)
   assert.equal(attempts,1)
   assert.equal(reads,denied==='register'?0:1)
  }finally{panel.unmount()}
 }
})

test('fixed project upload and registration resume with their original IDs after lost responses',async()=>{
 const f=fixture()
 f.lostTransfer=true
 await assert.rejects(f.client().transfer(sample(),id(10),'edit','ep01'),/lost/)
 f.lostTransfer=false
 await assert.rejects(f.client().transfer(sample('changed'),id(10),'edit','ep01'),/文件内容/)
 const client=f.client(),r=await client.transfer(sample(),id(10),'edit','ep01')
 assert.deepEqual(f.writes[0],f.writes[1])
 assert.deepEqual(f.writes[0].source,{kind:'user_import',project_id:id(8)})
 f.lostSave=true
 await assert.rejects(client.register(r),/lost/)
 f.lostSave=false
 const recovered=f.client()
 assert.equal(await recovered.register(recovered.pending()!),id(11))
 assert.deepEqual(f.imports[0],f.imports[1])
 assert.equal(f.imports[0].path,'/api/v1/project/delivery_import')
 assert.equal(f.imports[0].body.episode_key,'ep01')
 assert.equal(f.imports[0].body.expected_revision_id,id(10))
 assert.equal(f.imports[0].body.review,undefined)
 assert.equal(f.writes.length,2)
 const file={file_id:id(13),path:'deliverables/edit/'+r.commit_id+'/'+r.filename,role:'deliverable',content_ref:r.content_ref}
 const project={project_id:id(8),parent_revision_id:id(10),manifest:{files:[file]}}
 const data={ai_short_drama:{deliverables:[{key:outputKey(r),title:r.filename,episode_key:'ep01',file_ids:[id(13)]}]}}
 verifyOutput(r,project,data)
 data.ai_short_drama.deliverables[0].episode_key='ep02'
 assert.throws(()=>verifyOutput(r,project,data))
 recovered.clear(r)
 assert.equal(client.pending(),undefined)
})
test('rejects external upload paths, unrelated receipts, changed sessions and hidden windows',async()=>{
 for (const bad of ['offsite','wrongUser','hidden','actor']){
  const f=fixture(),client=f.client()
  if(bad==='hidden')f.hidden()
  else if(bad==='actor') f.user.userId=id(9)
  else f[bad]=true
  await assert.rejects(client.transfer(sample(),id(10),'master',''))
  assert.equal(f.imports.length,0)
  if(bad==='hidden'||bad==='actor')assert.equal(f.writes.length,0)
 }
})
test('invalid filenames, oversized or empty files and unavailable storage do not start a write',async()=>{
 const f=fixture(),client=f.client()
 for(const file of [new File(['x'],'../nested'),sample(''),{name:'large.mov',size:64*1024*1024+1}]){
  await assert.rejects(client.transfer(file,id(10),'other',''))
 }
 f.store.setItem=()=>{throw Error('denied')}
 await assert.rejects(client.transfer(sample(),id(10),'project',''))
 assert.equal(f.writes.length,0)
})

test('hidden project keeps its original receipt but cannot register until active',async()=>{
 const f=fixture(),client=f.client()
 const r=await client.transfer(sample(),id(10),'other','')
 f.hidden()
 await assert.rejects(client.register(r),/返回成果页/)
 assert.equal(f.imports.length,0)
 f.active()
 assert.equal(await client.register(client.pending()!),id(11))
 assert.equal(f.writes.length,1)
})

const picture=(name='shot.png')=>new File(['same image'],name,{type:'image/png'})
test('fixed receipt survives a lost PUT and rename without another transfer',async()=>{
 const f=fixture(),c=f.client()
 f.lostTransfer=true
 await assert.rejects(c.transfer(picture(),id(10),'master',''),/lost/)
 const original=c.pending()!
 f.lostTransfer=false;f.media='hit'
 const done=await c.transfer(picture(),id(10),'master','')
 assert.equal(done.commit_id,original.commit_id)
 assert.equal(done.write_id,original.write_id)
 assert.equal(done.artifact_id,'vfa1_'+id(6))
 assert.equal(done.content_ref,undefined)
 await c.register(done)
 assert.equal(f.imports[0].body.artifact_id,done.artifact_id)
 assert.equal(Object.hasOwn(f.imports[0].body,'content_ref'),false)
 c.clear(done)
 const renamed=await c.transfer(picture('another.png'),id(11),'other','')
 assert.notEqual(renamed.commit_id,done.commit_id)
 assert.equal(renamed.artifact_id,done.artifact_id)
 assert.equal(f.puts,1)
})
test('confirmed conflict retries only the association on the checked revision',async()=>{
 const f=fixture(),c=f.client()
 const saved=await c.transfer(picture(),id(10),'other','')
 f.conflict=true
 await assert.rejects(c.register(saved),/项目已更新/)
 const conflict=c.pending()!
 assert.throws(()=>c.resume(conflict,id(13)))
 const retry=c.resume(conflict,id(12))
 assert.equal(retry.artifact_id,saved.artifact_id)
 assert.equal(retry.write_id,saved.write_id)
 assert.notEqual(retry.commit_id,saved.commit_id)
 assert.throws(()=>f.client().resume(conflict,id(12)),/其他页面/)
 f.conflict=false
 await c.register(retry)
 assert.equal(f.imports[1].body.expected_revision_id,id(12))
 assert.equal(f.writes.length,1);assert.equal(f.puts,1)
 assert.deepEqual(c.pending(),retry)
})
test('no file transfer on unknown or unresolved media states',async()=>{
 for(const state of ['pending','ambiguous','ready','miss']){
  const f=fixture(),c=f.client()
  f.media=state
  await assert.rejects(c.transfer(picture(),id(10),'other',''))
  assert.equal(f.puts,0);assert.equal(f.imports.length,0)
  assert.equal(c.pending()?.artifact_id,undefined)
 }
})
test('a stale tab cannot replace a fixed receipt',async()=>{
 const f=fixture(),c=f.client()
 let other
 f.afterPut=()=>{
  const key='project.delivery.'+JSON.stringify([id(1),id(2),id(3),'project',id(4),id(8)])
  other={...c.pending(),artifact_id:'vfa1_'+id(14)}
  f.store.setItem(key,JSON.stringify(other))
 }
 await assert.rejects(c.transfer(picture(),id(10),'other',''),/其他页面/)
 assert.deepEqual(c.pending(),other)
})

test('another tab holding the recovery lock prevents a second prepare',async t=>{
 const old=Object.getOwnPropertyDescriptor(globalThis.navigator,'locks')
 Object.defineProperty(globalThis.navigator,'locks',{configurable:true,value:{request:async(_key,options,run)=>{
  assert.equal(options.ifAvailable,true)
  return run(null)
 }}})
 t.after(()=>{if(old)Object.defineProperty(globalThis.navigator,'locks',old);else Reflect.deleteProperty(globalThis.navigator,'locks')})
 const f=fixture(),c=f.client()
 await assert.rejects(c.transfer(picture(),id(10),'other',''),/其他页面/)
 assert.equal(f.writes.length,0);assert.equal(f.puts,0)
})

test('a rejected episode original lets the user pick a different file without replaying the same receipt',async()=>{
 const f=fixture(),c=f.client()
 f.media='hit'
 const record=await c.transfer(new File(['old'],'原件.mp4',{type:'video/mp4'}),id(10),'master','E1')
 f.denial='scope'
 await assert.rejects(c.register(record),/本集已选用/)
 assert.equal(c.pending(),undefined)
 f.denial=''
 f.media='prepared'
 const next=await c.transfer(new File(['new'],'外剪.mp4',{type:'video/mp4'}),id(10),'master','E1')
 assert.notEqual(next.commit_id,record.commit_id)
 assert.equal(await c.register(next),id(11))
 assert.equal(f.puts,1)
 c.dispose()
})
