import test from 'node:test'
import assert from 'node:assert/strict'
import { ProjectReader } from '../src/platform/project-reader.ts'
import { connectHost, disconnectHost } from '../src/platform/host.ts'

test('media descriptors stay in one installation and revision, temporary handles never persist', async t=>{
 const id=(n:number)=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
 const ref={store_id:id(1),artifact_id:id(2),version_id:id(3)}
 let installationId=id(4),temporary=false,denied=false
 const calls:string[]=[]
 const sdk={
  version:'1.1.0', context:{get:()=>({appId:'project',installationId}),subscribe:()=>()=>{}},
  theme:{subscribe:()=>()=>{}},navigation:{subscribe:()=>()=>{}},lifecycle:{subscribe:()=>()=>{}},
  capabilities:{call:async(_name:string,args:any)=>{
   calls.push(args.access.project_revision_id)
   if(denied)throw Object.assign(Error(),{code:'CONTENT_DENIED'})
   const handle='01900000-0000-4000-8000-000000000009'
   const content_path=temporary?'/studio/dashboards/'+handle+'/content/'+handle:'/studio/media/'+'a'.repeat(64)+'/'+'b'.repeat(64)+'/original-v1'
   return {version:{...ref,mime:'image/png',size:1,sha256:'a'.repeat(64)},content_path}
  }}
 }
 const storage={getItem(k:string){return this[k]??null},setItem(k:string,v:string){this[k]=v},removeItem(k:string){delete this[k]}}
 for(const [key,value] of Object.entries({localStorage:storage,window:{$wujie:{props:{appSDK:sdk,dashboardHost:{ready(){},resize(){}}}}},location:{origin:'https://studio.test'}})){
  const old=Object.getOwnPropertyDescriptor(globalThis,key)
  Object.defineProperty(globalThis,key,{configurable:true,value})
  t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
 }
 async function download(rev:string){
  const reader=new ProjectReader(id(5),rev)
  reader.project={project_id:id(5),revision_id:rev,manifest:{name:'sample',category:'ai_short_drama',domain_documents:[],files:[{file_id:id(6),path:'image.png',content_ref:ref}]}}
  try{await reader.download(id(6))}finally{reader.dispose()}
 }
 connectHost('project')
 try {
  await download(id(7))
  await download(id(7))
  await download(id(8))
  disconnectHost()
  installationId=id(9)
  connectHost('project')
  await download(id(8))
  temporary=true
  await download(id(10))
  await download(id(10))
  assert.deepEqual(calls,[id(7),id(8),id(8),id(10),id(10)])
  assert.doesNotMatch(JSON.stringify(storage),/dashboards/)
  const preview=new ProjectReader(id(5),id(8))
  preview.project={project_id:id(5),revision_id:id(8),manifest:{name:'sample',category:'ai_short_drama',domain_documents:[],files:[{file_id:id(6),path:'image.png',content_ref:ref}]}}
  await preview.download(id(6))
  assert.equal(calls.length,5)
  await assert.rejects(preview.downloadOriginal(id(6),AbortSignal.abort()),{name:'AbortError'})
  assert.equal(calls.length,5)
  denied=true
  await assert.rejects(preview.downloadOriginal(id(6)),{status:403})
  assert.equal(calls.length,6)
  preview.dispose()
 }finally{disconnectHost()}
})

test('an evicted stable descriptor is rebuilt once and the original still passes its fixed hash', async () => {
 const saved = new Map(['window','location','fetch'].map(key => [key,Object.getOwnPropertyDescriptor(globalThis,key)]))
 const id = (n: number) => `00000000-0000-7000-8000-${String(n).padStart(12,'0')}`
 const content_ref = {store_id:id(3),artifact_id:id(4),version_id:id(5)}
 const bytes = new TextEncoder().encode('image bytes'), hash = [...new Uint8Array(await crypto.subtle.digest('SHA-256',bytes))].map(x=>x.toString(16).padStart(2,'0')).join('')
 let descriptions=0, requests=0
 const sdk = {
  version:'1.1.0', context:{get:()=>({appId:'project'}),subscribe:()=>()=>{}},theme:{subscribe:()=>()=>{}},navigation:{subscribe:()=>()=>{}},lifecycle:{subscribe:()=>()=>{}},
  capabilities:{call:async()=>{descriptions++;return {version:{...content_ref,mime:'image/png',size:bytes.length,sha256:hash},content_path:`/studio/media/${'a'.repeat(64)}/${'b'.repeat(64)}/original-v1`}}},
 }
 Object.defineProperty(globalThis,'window',{configurable:true,value:{$wujie:{props:{appSDK:sdk,dashboardHost:{ready(){},resize(){}}}}}})
 Object.defineProperty(globalThis,'location',{configurable:true,value:{origin:'https://studio.test'}})
 globalThis.fetch=async (_path,options)=>{
   assert.equal(options?.cache,'default');requests++
   return requests===1?new Response('',{status:404}):new Response(bytes,{headers:{'Content-Type':'image/png'}})
 }
 const reader=new ProjectReader(id(1),id(2))
 reader.project={project_id:id(1),revision_id:id(2),manifest:{name:'Fixed',category:'ai_short_drama',domain_documents:[],files:[{file_id:id(6),path:'image.png',content_ref}]}}
 try {
   connectHost('project')
   const first=await reader.media(id(6),'image')
   assert.equal(await reader.media(id(6),'image'),first)
   assert.equal(descriptions,2);assert.equal(requests,2)
 } finally {
   reader.dispose();disconnectHost()
   for(const [key,value] of saved) {if(value)Object.defineProperty(globalThis,key,value);else Reflect.deleteProperty(globalThis,key)}
 }
})
