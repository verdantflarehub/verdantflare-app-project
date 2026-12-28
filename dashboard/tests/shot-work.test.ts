import test from 'node:test'
import assert from 'node:assert/strict'
import {shotPreviewOptions} from '../src/platform/shot-preview-options.ts'
import {inspectFrame,shotFrames,firstFrameRequest,shotIntent,shotAt,readShotRun} from '../src/platform/shot-work.ts'
import {renderer} from './vue-render.ts'

const id=(n:number)=>'019abcde-0000-7000-8000-'+String(n).padStart(12,'0')
const project_id=id(1),revision_id=id(2)
const target={kind:'shot',episode:'e1',scene:'room',key:'door'}
const files=[3,4,5].map(n=>({file_id:id(n),path:'still/'+n+'.jpg',content_ref:{store_id:id(6),artifact_id:id(7),version_id:id(n+10)}}))
const versions=files.map((file,i)=>({key:'v'+i,label:'画面'+i,purpose:'keyframe',file_refs:[{file_id:file.file_id,content_ref:file.content_ref,purpose:'image'}],review:{state:'approved'}}))
const run_refs=Array.from({length:9},(_,i)=>({service_id:'image',run_id:'run'+i}))
const shot={key:target.key,title:'进门',image_file_id:id(5),selected_versions:[{purpose:'keyframe',version_key:'v0'}],versions,run_ref:run_refs[7],result_file_ids:[]}
const project={project_id,revision_id,manifest:{name:'项目样例',files,run_refs}}
const body={episodes:['e1','e2'].map(key=>({key,scenes:[{key:'room',shots:[{...shot,title:key}]}]}))}
const receipt={project_id,revision_id,total:9,offset:6,items:run_refs.slice(6).map((ref,i)=>({...ref,state:i===1?'completed':'failed'}))}
test('frame lookup binds the entire shot path and selects pinned image before latest',()=>{
 assert.equal(shotAt(body,target)?.title,'e1')
 assert.equal(shotAt(body,{...target,episode:'e2'})?.title,'e2')
 assert.equal(shotAt({...body,episodes:[...body.episodes,body.episodes[0]]},target),undefined)
 assert.equal(shotFrames(shot,files)[0].file,id(3))
 assert.equal(shotFrames({...shot,selected_versions:[]},files)[0].file,id(5))
 assert.deepEqual(shotFrames(shot,files.slice(1)),[])
 assert.deepEqual(shotFrames(shot,[{...files[0],content_ref:files[1].content_ref},...files.slice(1)]),[])
 assert.deepEqual(shotFrames({...shot,versions:[...versions,versions[0]]},files),[])
})
test('selected segments retain their own names and file bindings',()=>{
 const segments=[{key:'a',label:'进门'},{key:'b',label:'出门'}]
 const grouped={...shot,segments,versions:segments.map((s,i)=>({...versions[i],segment_key:s.key})),selected_versions:segments.map((s,i)=>({version_key:'v'+i,segment_key:s.key,purpose:'keyframe'}))}
 assert.deepEqual(shotFrames(grouped,files).map(f=>f.label),['进门 · 关键帧 · 画面0','出门 · 关键帧 · 画面1'])
})
test('only scoped queries read the current shot; explicit text edits stay verbatim',()=>{
 assert.equal(shotIntent('请查看当前画面。'),'frame')
 assert.equal(shotIntent('给我看这镜目前采用的图'),'frame')
 assert.equal(shotIntent('帮我看看本镜头选用的关键帧'),'frame')
 assert.equal(shotIntent('重画选区'),'produce')
 assert.equal(shotIntent('用 B 作首帧，缓慢推近'),'firstFrame')
 assert.equal(shotIntent('追加：用 B 作首帧'),'edit')
 assert.equal(shotIntent('把「门前」用作视频首帧，推近'),'firstFrame')
 assert.equal(shotIntent('请 把 「甲：生成视频\n乙：首帧」 改成 「乙：出发」'),'edit')
 assert.equal(shotIntent('将「用 B 作首帧」改为「用 A 作首帧」'),'edit')
 assert.deepEqual(firstFrameRequest('请用「开门」作首帧，停留 2 秒再推近，时长 4.5 秒。'),{title:'开门',text:'停留 2 秒再推近',seconds:'4.5'})
 assert.deepEqual(firstFrameRequest('把这张图用作视频首帧，慢慢摇到窗外'),{title:'',text:'慢慢摇到窗外',seconds:''})
 assert.deepEqual(firstFrameRequest('用 B 作首帧，停留 2 秒'),{title:'B',text:'停留 2 秒',seconds:''})
 assert.equal(shotIntent('帮我查看制作进度'),'status')
 assert.equal(shotIntent('把人物的脸调亮一点，保留夜景。先出一张让我看，满意再做视频。'),'produce')
 assert.equal(shotIntent('把「调亮」改为「暗下来」'),'edit')
 assert.equal(shotIntent('追加：查看当前画面'),'edit')
})
test('read only the registered run, reject repeated, replaced or wrong revision results',async()=>{
 const signal=new AbortController().signal
 let count=0
 const sdk={app:{request:async()=>{count++;return {status:200,data:{...receipt,revision_id:id(20)}}}}}
 await assert.rejects(readShotRun(sdk,project,{service_id:'video',run_id:'run7'},signal))
 await assert.rejects(readShotRun(sdk,{...project,manifest:{run_refs:[...run_refs,shot.run_ref]}},shot.run_ref,signal))
 assert.equal(count,0)
 await assert.rejects(readShotRun(sdk,project,shot.run_ref,signal))
 assert.equal(count,1)
})
async function setup(t:test.TestContext,runResponse=async()=>({status:200,data:receipt})){
 const calls:any[]=[],data=new Map<string,string>()
 const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
 for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null,addEventListener(){},removeEventListener(){}}})){
  const old=Object.getOwnPropertyDescriptor(globalThis,key)
  Object.defineProperty(globalThis,key,{configurable:true,value})
  t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
 }
 const view=renderer({read:async()=>({items:[]}),request:async args=>{
   calls.push(args)
   if(args.path==='/api/v1/project/shot_input')return {status:200,data:{target:args.body,input_state:'single'}}
   if(args.path==='/api/v1/project/run_status')return runResponse()
   return {status:200,data:{project_id,revision_id,available:false}}
 }})
 async function mount(episode='e1',scope=body){
  const panel=await view.mount('components/drama/DramaEditPanel.vue',{reader:{project,content:{ai_short_drama:scope}},shotDetail:true,choices:[{target:{...target,episode},label:'进门',original:'进门'}]})
  await panel.click('toggle-text')
  return panel
 }
 return {view,mount,calls}
}
test('shot progress follows the bound task, suppresses late status and stops on completion or closed dialog',async t=>{
 let finish!:()=>void, count=0
 const wait=new Promise<void>(resolve=>{finish=resolve})
 const {mount,calls,view}=await setup(t,async()=>{
  const n=++count
  if(n===2)await wait
  if(n===5)throw Object.assign(Error(),{code:'SESSION_REVOKED'})
  const items=receipt.items.map(item=>({...item,state:n===1?'queued':n===2?'failed':n===3?'running':'completed'}))
  return {status:200,data:{...receipt,items}}
 })
 const network=new EventTarget()
 Object.assign(window,{addEventListener:network.addEventListener.bind(network),removeEventListener:network.removeEventListener.bind(network)})
 t.mock.timers.enable({apis:['setInterval']})
 const ui=await mount()
 const tick=async()=>{t.mock.timers.tick(30000);await ui.settle()}
 try{
  assert.match(ui.html(),/图像制作 · 排队中/)
  await tick()
  await tick()
  assert.equal(count,2)
  network.dispatchEvent(new Event('offline'))
  await tick()
  assert.equal(count,2)
  assert.doesNotMatch(ui.html(),/排队中|未成功/)
  view.lifecycle('hidden')
  network.dispatchEvent(new Event('online'))
  await tick()
  assert.equal(count,2)
  view.lifecycle('active')
  await ui.settle()
  finish()
  await ui.settle()
  assert.equal(count,3)
  assert.match(ui.html(),/图像制作 · 进行中/)
  assert.doesNotMatch(ui.html(),/未成功/)
  await tick()
  assert.match(ui.html(),/图像制作 · 已完成/)
  await tick()
  assert.equal(count,4)
  await ui.click('toggle-text')
  await tick()
  assert.equal(count,4)
  await ui.click('toggle-text')
  await tick()
  assert.equal(count,5)
  assert.doesNotMatch(ui.html(),/MCP 对话|已完成/)
  assert.match(ui.html(),/权限已变化/)
  for(const req of calls){
    assert.match(req.path,/\/(run_status|drama_rewrite_available)$/)
    if(req.path.endsWith('run_status'))assert.deepEqual(req.body,{project_id,revision_id,offset:6})
  }
 }finally{finish();ui.unmount()}
})
test('a late refusal for the previous episode cannot close the current shot',async t=>{
 let finish!:()=>void, count=0
 const wait=new Promise<void>(resolve=>{finish=resolve})
 const {mount}=await setup(t,async()=>{
  if(++count===1){await wait;throw Object.assign(Error(),{code:'SESSION_REVOKED'})}
  return {status:200,data:receipt}
 })
 const previous=await mount()
 assert.match(previous.html(),/正在核对原任务/)
 previous.unmount()
 const current=await mount('e2')
 try{
  assert.match(current.html(),/图像制作 · 已完成/)
  finish()
  await current.settle()
  assert.match(current.html(),/图像制作 · 已完成/)
  assert.doesNotMatch(current.html(),/权限已变化/)
  assert.equal(count,2)
 }finally{finish();current.unmount()}
})
test('pausing drops the frame and blocks both preview paths while keeping production drafts local',async t=>{
 const {mount,calls,view}=await setup(t)
 const network=new EventTarget()
 Object.assign(window,{addEventListener:network.addEventListener.bind(network),removeEventListener:network.removeEventListener.bind(network)})
 const panel=await mount()
 try{
  await panel.click('shot-frame')
  assert.match(panel.html(),/画面已在作品区展开/)
  const before=calls.length
  network.dispatchEvent(new Event('offline'))
  await panel.settle()
  assert.doesNotMatch(panel.html(),/当前镜头作品|画面已在作品区展开/)
  assert.match(panel.html(),/data-testid="shot-frame"[^>]*disabled/)
  for(const text of ['查看当前画面','查看制作进度']){
   await panel.fill('request-draft',text)
   assert.match(panel.html(),/<button(?=[^>]*data-testid="preview-text")(?=[^>]*disabled)/)
   await panel.click('preview-text')
  }
  await panel.fill('request-draft','调亮人物，保留背景')
  await panel.click('preview-text')
  assert.match(panel.html(),/制作草稿 · 尚未提交/)
  assert.doesNotMatch(panel.html(),/当前镜头作品|画面已在作品区展开/)
  assert.equal(calls.length,before)
  view.lifecycle('hidden')
  network.dispatchEvent(new Event('online'))
  await panel.settle()
  assert.equal(calls.length,before)
  view.lifecycle('active')
  await panel.settle()
  assert.match(panel.html(),/图像制作 · 已完成/)
  assert.doesNotMatch(panel.html(),/当前镜头作品|画面已在作品区展开/)
  assert.deepEqual(calls.slice(before).map(c=>c.path.split('/').pop()).sort(),['drama_rewrite_available','run_status','shot_input'])
  assert.deepEqual(calls.find(c=>c.path.endsWith('/shot_input')).body,{project_id,revision_id,episode:'e1',scene:'room',shot:'door',file_id:id(3),version_id:id(13)})
  assert.doesNotMatch(JSON.stringify(calls),/调亮人物/)
  await panel.click('shot-frame')
  assert.match(panel.html(),/当前镜头作品/)
  view.lifecycle('hidden')
  await panel.settle()
  assert.doesNotMatch(panel.html(),/当前镜头作品|画面已在作品区展开/)
 }finally{panel.unmount()}
})
test('current frame is outside the text dialog; progress uses the original page without leaking the request',async t=>{
 const {mount,calls}=await setup(t)
 const panel=await mount()
 try {
 assert.match(panel.html(),/图像制作 · 已完成。本镜头尚未登记选用成片/)
 assert.deepEqual(calls[0].body,{project_id,revision_id,offset:6})
 await panel.fill('request-draft','查看当前画面')
 await panel.click('preview-text')
 assert.match(panel.html(),/当前镜头作品.*画面0/)
 assert.doesNotMatch(panel.html().split('<aside')[1],/<img|<video/)
 await panel.fill('request-draft','查看制作进度')
 await panel.click('preview-text')
 assert.deepEqual(calls[0],calls.at(-1))
 assert.equal(calls.length,3)
 } finally { panel.unmount() }
})
test('media request stays local and isolated by episode after leaving the page',async t=>{
 const {mount,calls}=await setup(t)
 const request='调亮人脸，先出一张让我审'
 let panel=await mount()
 await panel.fill('request-draft',request)
 await panel.click('preview-text')
 assert.match(panel.html(),/制作草稿 · 尚未提交/)
 assert.doesNotMatch(panel.html(),/采用到当前对象/)
 panel.unmount()
 panel=await mount('e2')
 assert.doesNotMatch(panel.html(),/调亮人脸/)
 panel.unmount()
 panel=await mount()
 assert.match(panel.html(),/调亮人脸/)
 assert.doesNotMatch(JSON.stringify(calls),/调亮人脸/)
 const checks=calls.filter(c=>c.path==='/api/v1/project/shot_input')
 assert.equal(calls.length,7)
 assert.equal(checks.length,1)
 assert.deepEqual(checks[0].body,{project_id,revision_id,episode:'e1',scene:'room',shot:'door',file_id:id(3),version_id:id(13)})
 panel.unmount()
})
test('selected shot result is opened before a newer unselected version',async t=>{
 const {view}=await setup(t)
 const html=await view.render('components/drama/DramaVersions.vue',{reader:{project},versions:versions.map(v=>({...v,file_refs:[]})),selections:shot.selected_versions})
 assert.match(html,/<h3[^>]*>画面0 /)
 assert.doesNotMatch(html,/<h3[^>]*>画面2 /)
})

test('a production draft keeps its original segment until explicitly rebound',async t=>{
 const {mount,calls}=await setup(t)
 const selected_versions=[0,1].map(i=>({purpose:'keyframe',version_key:'v'+i}))
 const scope={episodes:[{key:'e1',scenes:[{key:'room',shots:[{...shot,selected_versions}]}]}]}
 let page=await mount('e1',scope)
 await page.fill('request-draft','调亮人物')
 await page.click('preview-text')
 assert.match(page.html(),/草稿暂未指定画面/)
 await page.click('frame-0')
 await page.click('bind-work')
 await page.click('frame-1')
 assert.equal(calls.filter(c=>c.path.endsWith('/shot_input')).length,1)
 assert.match(page.html(),/画面格式和大小符合导入条件/)
 assert.match(page.html(),/草稿画面 · 关键帧 · 画面0/)
 assert.match(page.html(),/使用当前画面 · 关键帧 · 画面1/)
 page.unmount()
 page=await mount('e1',scope)
 assert.match(page.html(),/草稿画面 · 关键帧 · 画面0/)
 await page.click('restore-work')
 assert.doesNotMatch(page.html(),/使用当前画面/)
 await page.click('frame-1')
 await page.click('bind-work')
 assert.match(page.html(),/草稿画面 · 关键帧 · 画面1/)
 assert.doesNotMatch(JSON.stringify(calls),/调亮人物/)
 page.unmount()
})
test('the prototype status phrase checks the existing job and never rewrites text',async t=>{
 const {mount,calls}=await setup(t)
 const page=await mount()
 const n=calls.length
 await page.fill('request-draft','现在到哪一步？')
 await page.click('preview-text')
 assert.equal(calls.length,n+1)
 assert.equal(calls[n].path,'/api/v1/project/run_status')
 assert.doesNotMatch(JSON.stringify(calls),/现在到哪一步/)
 page.unmount()
})

test('image readiness is bound to the entire shot, and cannot be mistaken for generation',async()=>{
  const call=async(status:number,patch:object={},input_state='chunked')=>inspectFrame({app:{request:async({body})=>({status,data:{target:{...body,...patch},input_state}})}},project,target,files[0],new AbortController().signal)
  assert.match(await call(200),/分段/)
  assert.match(await call(200,{},'unsupported'),/不支持/)
  for (const k of ['project_id','revision_id','episode','scene','shot','file_id','version_id']){
    assert.match(await call(200,{[k]:'other'}),/暂时无法/)
  }
  assert.match(await call(200,{},'submitted'),/暂时无法/)
  assert.match(await call(503),/暂时无法/)
  await assert.rejects(call(403),{name:'ProjectAccessChanged'})
  await assert.rejects(call(409),{name:'ProjectRevisionChanged'})
})

test('shot preview checks episode, scene, version and fixed original independently of the shooting input',()=>{
  const owner = {...project,manifest:{...project.manifest,category:'ai_short_drama'}}
  const current = {key:'shot/e2/room/door',files:[],name:'夜景',position:{episode:'e2',scene:'room',shot:'door'}}
  const item = {...shot,reference_file_ids:[],image_file_id:null,versions:versions.slice(0,2)}
  const content = {ai_short_drama:{episodes:[
    body.episodes[0],{key:'e2',scenes:[{key:'room',shots:[item]}]},
  ]}}
  const opts = (project=owner,board={})=>[...shotPreviewOptions(project,content,current,board)!.values()]
  assert.deepEqual(opts().map(v=>[v.version,v.file,v.selected]),[['v0',id(3),true],['v1',id(4),false]])
  for(const change of ['store_id','artifact_id','version_id']){
    const changed = structuredClone(owner)
    changed.manifest.files[1].content_ref[change]=id(97)
    assert.deepEqual(opts(changed).map(o=>o.version),['v0'])
  }
  const pinned = (n:number)=>({[current.key]:{reference:{value:id(5),file_version:id(n),human:true}}})
  assert.equal(opts(owner,pinned(15)).length,3)
  assert.equal(opts(owner,pinned(16)).length,2)
  assert.equal(shotFrames(item,files)[0].file,id(3))
  assert.equal(shotPreviewOptions(owner,content,{...current,position:{...current.position,scene:'other'}},{}).size,0)
  assert.equal(shotPreviewOptions({...owner,manifest:{...owner.manifest,category:'creative_video'}},content,current,{}),undefined)
})

test('manual frame stays separate from versions sharing the image and never follows a replaced file',()=>{
 const owner={...project,manifest:{...project.manifest,category:'ai_short_drama'}}
 const current={key:'shot/e1/room/door',files:[],name:'门',position:{episode:'e1',scene:'room',shot:'door'}}
 const item={...shot,reference_file_ids:[],selected_versions:[],versions:[versions[2]]}
 const content={ai_short_drama:{episodes:[{key:'e1',scenes:[{key:'room',shots:[item]}]}]}}
 const choice={value:id(5),file_version:id(15),version:id(21),human:true}
 const options=pin=>shotPreviewOptions(owner,content,current,{'frame/e1/room/door':{adopted:pin}})
 const visible=[...options(choice)!.values()]
 assert.equal(visible.length,2)
 assert.equal(visible[0].selected,false)
 assert.equal(visible[1].selected,true)
 assert.equal(visible[1].version,undefined)
 const alsoReference={ai_short_drama:{episodes:[{key:'e1',scenes:[{key:'room',shots:[{...item,versions:[],reference_file_ids:[id(5)]}]}]}]}}
 const both=shotPreviewOptions(owner,alsoReference,current,{'frame/e1/room/door':{adopted:choice}})
 assert.equal(both?.get(id(5))?.selected,true)
 assert.equal(shotFrames(item,files,choice)[0].file,id(5))
 for(const pin of [{...choice,value:id(3)},{...choice,file_version:id(101)}]){
   assert.equal([...options(pin)!.values()].some(v=>v.selected),false)
   assert.deepEqual(shotFrames(item,files,pin),[])
 }
 assert.equal([...options({...choice,human:false})!.values()].some(v=>v.selected),false)
})

test('verified take progress follows the player and ignores late responses and shot-level fallbacks',async t=>{
 const {shallowReactive}=await import('vue')
 const first={service_id:'video',run_id:'a'},second={service_id:'video',run_id:'b'}
 const wait=Promise.withResolvers<void>()
 const refs=[first,...run_refs.slice(1,6),second,shot.run_ref]
 const offsets:number[]=[]
 await setup(t)
 const files=['a','b'].map(file_id=>({file_id,path:file_id+'.mp4',content_ref:{version_id:'v-'+file_id}}))
 const item={...shot,versions:[],result_file_ids:['a','b'],selected_result_file_id:null}
 const owner={...project,manifest:{...project.manifest,files,run_refs:refs}}
 const reader={project:owner,content:{ai_short_drama:{episodes:[{key:'e1',scenes:[{key:'room',shots:[item]}]}]}}}
 const row={kind:'crew',task_id:'chosen',generation:'1',input_count:0,phase:'selected',stage:'shooting',target_kind:'shot',
   target_key:'door',episode_key:'e1',scene_key:'room',input_revision_id:revision_id,production_revision_id:revision_id,
   selected_event_id:'ok',selected_file:{file_id:'b',version_id:'v-b'}}
 const host=renderer({read:async()=>({project_id,head_revision_id:revision_id,items:[row]}),request:async({path,body}:any)=>{
   if(!path.endsWith('/run_status'))return {status:200,data:{project_id,revision_id,available:false}}
   const {offset}=body
   offsets.push(offset)
   if(offset===0)await wait.promise
   return {status:200,data:{project_id,revision_id,offset,total:refs.length,
     items:refs.slice(offset,offset+6).map(r=>({...r,state:r===second?'completed':'failed'}))}}
 }})
 const props=shallowReactive({reader,shotDetail:true,playingTake:'a',playingRun:first as typeof first|null,choices:[{target,label:'门',original:'门'}]})
 const panel=await host.mount('components/drama/DramaEditPanel.vue',props)
 try {
   await panel.click('toggle-text')
   assert.deepEqual(offsets,[0])
   props.playingTake='b'
   props.playingRun=second
   await panel.settle()
   wait.resolve()
   await panel.settle()
   assert.match(panel.html(),/视频制作 · 已完成。此条已选用/)
   assert.doesNotMatch(panel.html(),/未成功/)
   props.playingRun=null
   await panel.settle()
   await panel.click('shot-status')
   assert.match(panel.html(),/无法核对当前条次的原任务/)
   assert.doesNotMatch(panel.html(),/已完成/)
   assert.deepEqual(offsets,[0,6])
 } finally {panel.unmount()}
})

test('a shot opens its main output before previews and references without losing attachments', async () => {
  const {shotPreview, stagePreview} = await import('../src/platform/drama-presentation.ts')
  const current = {key:'shot/e1/room/door',position:{episode:'e1',scene:'room',shot:'door'}}
  for (const [purpose, main] of [['storyboard','storyboard'],['keyframe','image'],['shot_video','video']]) {
    const outputs = files.map((f,i) => ({...f, path:i===2 && main==='video' ? 'take.mp4' : f.path}))
    const refs = outputs.map(({file_id,content_ref},i) => ({file_id,content_ref,purpose:['portrait','preview',main][i]}))
    const version = {...versions[0],purpose,file_refs:refs}
    const item = {...shot,versions:[version],image_file_id:null,reference_file_ids:[],selected_versions:[{purpose,version_key:version.key}]}
    const owner = {...project,manifest:{...project.manifest,category:'ai_short_drama',files:outputs}}
    const content = {ai_short_drama:{episodes:[{key:'e1',scenes:[{key:'room',shots:[item]}]}]}}
    const path = (key:string) => outputs.find(f=>f.file_id===key)?.path
    const check = (expected:string) => {
      const before=JSON.stringify(item)
      const options=[...shotPreviewOptions(owner,content,current,{})!.values()]
      assert.equal(options[0].file,expected)
      assert.equal(options.length,refs.length)
      assert.equal(shotPreview(item,path).fileId,expected)
      assert.equal(stagePreview(item,main==='video'?'quality':'boards',path).fileId,expected)
      assert.equal(JSON.stringify(item),before)
    }
    check(id(5))
    refs[0].purpose = purpose==='storyboard' ? 'image' : purpose==='shot_video' ? 'shot_video' : 'portrait'
    check(id(5))
    refs[0].purpose='portrait'
    refs.reverse()
    check(id(5))
    if(main!=='video') {
      refs.shift()
      refs.reverse()
      check(id(4))
    }
  }
})
