import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {resolve} from 'node:path'
import {renderer} from './vue-render.ts'
import {createHash} from 'node:crypto'
import {manuscriptID, manuscriptText} from '../src/platform/manuscript.ts'
import {verifyEditReadback} from '../src/platform/project-edit.ts'
const id=(n:number)=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
const project_id=id(1),revision_id=id(2)
const files=[10,11,12,13,14,15].map(n=>({file_id:id(n),path:n+'.md',role:n===14?'character_bio':'script',content_ref:{store_id:id(100),artifact_id:id(n+20),version_id:id(n+21)}}))
const project={project_id,revision_id,head_revision_id:revision_id,can_write:true,manifest:{name:'测试剧本',category:'ai_short_drama',files,domain_documents:[{document_type:'project-content',file_id:id(15)}],asset_refs:[],run_refs:[]}}
const target={kind:'episode_script',key:'one'}
test('local manuscripts require a uniquely bound source and a supported format',()=>{
 const ep={key:'one',script_file_id:id(11)}
 const bio={key:'hero',kind:'character',definition_refs:[{file_id:id(14)}]}
 const body={script_file_id:id(10),episodes:[ep],globals:[bio]}
 assert.equal(manuscriptID(body,project,target),id(11))
 const frozen={versions:[{file_refs:[{file_id:id(11)}]}]}
 assert.equal(manuscriptID({...body,deliverables:[frozen]},project,target),undefined)
 assert.equal(manuscriptID(body,project,{kind:'screenplay',key:'full'}),id(10))
 assert.equal(manuscriptID(body,project,{kind:'biography',key:'hero'}),id(14))
 assert.equal(manuscriptID({...body,episodes:[ep,{...ep,key:'two'}]},project,target),undefined)
 assert.equal(manuscriptID({...body,script_file_id:id(11)},project,target),undefined)
 assert.equal(manuscriptID({...body,globals:[bio,{...bio,key:'other'}]},project,{kind:'biography',key:'hero'}),undefined)
 assert.throws(()=>manuscriptText({mime:'application/json',text:'{}'}))
 assert.throws(()=>manuscriptText({mime:'text/plain',text:'稿'.repeat(50000)}))
})
test('readback verifies the saved manuscript itself, not the unchanged overview',async()=>{
 const root=process.env.VERDANTFLARE_DESIGN_ROOT||'../..'
 const raw=JSON.parse(readFileSync(resolve(root,'docs/design/contracts/drafts/examples/ai-short-drama-globals.json'),'utf8'))
 raw.ai_short_drama.script_file_id=id(13)
 const fresh={...project,parent_revision_id:revision_id,revision_id:id(50)}
 const request={project_id,expected_revision_id:revision_id,commit_id:id(20),changes:{set_drama_text:{kind:'screenplay',key:'full',text:'已修改'}}}
 const verify=(text:string,source=id(13))=>verifyEditReadback(request,fresh,async file=>({text:file===id(15)?JSON.stringify(raw):text}),source)
 await verify('已修改')
 await assert.rejects(verify('已修改',id(12)),/原稿不匹配/)
 await assert.rejects(verify('原稿'),/原稿不匹配/)
})
test('document loading is lazy, previous chapter cannot overwrite a selection, and original text is never sent for preview',async t=>{
 const data=new Map<string,string>()
 const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
 for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null}})){
  const old=Object.getOwnPropertyDescriptor(globalThis,key)
  Object.defineProperty(globalThis,key,{configurable:true,value})
  t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
 }
 const calls:any[]=[],reads:string[]=[]
 const view=renderer({request:async args=>{
  calls.push(args)
  if(args.path.endsWith('/edit'))return {status:403,data:{code:'PERMISSION_DENIED'}}
  return {status:200,data:{project_id,revision_id,available:true}}
 }})
 let finish!:()=>void
 const first=new Promise<void>(resolve=>{finish=resolve})
 const panel=await view.mount('components/drama/DramaEditPanel.vue',{
  reader:{project,document:async(file:string)=>{
   reads.push(file)
   if(file===id(11))await first
   return {text:file===id(11)?'旧集正文':'本集对白',mime:'text/markdown'}
  }},
  shotDetail:false,choices:[{target,label:'第一集',documentId:id(11),original:''},{target:{...target,key:'two'},label:'第二集',documentId:id(12),original:''}]
 })
 await panel.click('toggle-text')
 assert.deepEqual(reads,[])
 await panel.fill('edit-object','0')
 await panel.fill('edit-object','1')
 finish();await panel.settle()
 await panel.fill('request-draft','自由润色')
 await panel.click('preview-text')
 assert.equal(calls.length,1)
 await panel.fill('request-draft','把「对白」改为「台词」')
 await panel.click('preview-text')
 assert.match(panel.html(),/本集台词/)
 assert.doesNotMatch(panel.html(),/旧集正文/)
 assert.equal(calls.length,1)
 await panel.click('adopt-text')
 assert.equal(calls.length,2)
 assert.deepEqual(calls[1].body.changes,{set_drama_text:{kind:'episode_script',key:'two',text:'本集台词'}})
 assert.match(panel.html(),/没有保存权限/)
 panel.unmount()
})

test('a writer adopts a screenplay locally, reads the fixed revision and original file back, and needs no second approval',async t=>{
 const data=new Map<string,string>()
 const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
 const root=process.env.VERDANTFLARE_DESIGN_ROOT||'../..'
 const raw=JSON.parse(readFileSync(resolve(root,'docs/design/contracts/drafts/examples/ai-short-drama-globals.json'),'utf8'))
 raw.ai_short_drama.script_file_id=id(13)
 const next=id(50), original='原句', replacement='改后正文'
 const fresh={...project,parent_revision_id:revision_id,revision_id:next,head_revision_id:next,can_delete:false}
 const content=new Map<string,string>()
 const fetchLocal=async(path:string)=>{
  if(!content.has(path))throw Error('unexpected file')
  return new Response(content.get(path))
 }
 for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null},location:{origin:'https://example.invalid'},fetch:fetchLocal})){
  const old=Object.getOwnPropertyDescriptor(globalThis,key)
  Object.defineProperty(globalThis,key,{configurable:true,value})
  t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
 }
 const calls:any[]=[],reads:any[]=[]
 const view=renderer({
  request:async args=>{
   calls.push(args)
   if(args.path.endsWith('/drama_rewrite_available'))return {status:200,data:{project_id,revision_id,available:false}}
   if(args.path.endsWith('/edit'))return {status:200,data:{project_id,revision_id:next,manifest:{project_id}}}
   throw Error('unexpected request')
  },
  read:async(name,args)=>{
   reads.push({name,args})
   if(name==='project.open')return fresh
   if(name!=='artifact.read')throw Error('unexpected tool')
   const ref=args.content_ref
   const text=ref.artifact_id===id(35)?JSON.stringify(raw):replacement
   const sha256=createHash('sha256').update(text).digest('hex')
   const path='/studio/media/'+sha256+'/'+sha256+'/original-v1'
   content.set(path,text)
   return {content_path:path,version:{...ref,size:Buffer.byteLength(text),sha256,mime:'text/plain'}}
  }
 })
 let saved=0
 const panel=await view.mount('components/drama/DramaEditPanel.vue',{
  reader:{project,document:async()=>({text:original,mime:'text/plain'})},shotDetail:false,
  choices:[{target:{kind:'screenplay',key:'full'},label:'全剧剧本',documentId:id(13),original:''}],
  onSaved:()=>{saved++}
 })
 t.after(()=>panel.unmount())
 await panel.click('toggle-text')
 await panel.click('direct-text')
 await panel.fill('manual-draft',replacement)
 await panel.click('preview-text')
 assert.equal(calls.length,1)
 assert.deepEqual(calls[0].body,{project_id,revision_id})
 assert.equal(saved,0)
 await panel.click('adopt-text')
 assert.deepEqual(calls.map(r=>r.path),['/api/v1/project/drama_rewrite_available','/api/v1/project/edit'])
 assert.deepEqual(calls[1].body.changes,{set_drama_text:{kind:'screenplay',key:'full',text:replacement}})
 assert.deepEqual(reads.map(r=>r.name),['project.open','artifact.read','artifact.read'])
 assert.deepEqual(reads[0].args,{project_id,revision_id:next})
 assert.deepEqual(reads.slice(1).map(r=>r.args.content_ref.artifact_id),[id(35),id(33)])
 assert.equal(saved,1)
})

test('hundred-episode index preserves ownership with shared and pinned documents',async()=>{
  const {manuscriptIndex}=await import('../src/platform/manuscript.ts')
  const episodes=Array.from({length:100},(_,i)=>({key:'e'+i,script_file_id:id(i+200),scenes:[]}))
  const catalog=episodes.map(e=>({role:'script',file_id:e.script_file_id}))
  episodes[88].script_file_id=episodes[5].script_file_id
  const body={episodes,globals:[],deliverables:[{versions:[{file_refs:[{file_id:id(238)}]}]}]}
  const index=manuscriptIndex(body,{...project,manifest:{...project.manifest,files:catalog}})
  for(const [i,ep] of episodes.entries()){
    const match=index.choice({kind:'episode_script',key:ep.key},ep.key)
    if([5,38,88].includes(i))assert.equal(match.length,0)
    else assert.equal(match[0].documentId,id(i+200))
  }
})
test('long manuscript shows the first change without cutting surrogate pairs or modifying the full request',async()=>{
  const {textComparison,orderedDramaEdit}=await import('../src/platform/drama-edit.ts')
  const prefix='🏔黎明\n'.repeat(6000)
  const before=prefix+'🌞晨光。', after=prefix+'🌙月光。'
  const result=textComparison(before,after)
  assert.equal(result.shortened,true)
  assert.match(result.before,/🌞晨光。/)
  assert.match(result.after,/🌙月光。/)
  assert.doesNotMatch(result.after,/[\ud800-\udfff]/u)
  assert.ok(result.after.length<200)
  assert.equal(orderedDramaEdit({...target,text:after}).text,after)
})
