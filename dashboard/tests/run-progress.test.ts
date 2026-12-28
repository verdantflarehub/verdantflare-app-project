import test from 'node:test'
import { createHash } from 'node:crypto'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'
import { canonicalRoute } from '../src/platform/route-links.ts'
import { dramaBrowserTarget } from '../src/platform/drama-route.ts'
import { selectedRun, serviceLabel, shotRunLink } from '../src/platform/production-runs.ts'

const refs = Array.from({length:7},(_,i)=>({service_id:'video',run_id:'native-task-'+i}))
const project = {project_id:'movie',revision_id:'fixed',manifest:{category:'ai_short_drama',run_refs:refs,files:[],asset_refs:[]}}
const shots = [
  {title:'推开窗',run_ref:refs[6],result_file_ids:['frame'],selected_result_file_id:'frame'},
  {title:'回头',run_ref:refs[6],result_file_ids:[],selected_result_file_id:null},
  {title:'不相关',run_ref:{...refs[6],service_id:'image'},result_file_ids:[]}
]
const drama = {episodes:[{title:'雾散',scenes:[{title:'河岸',shots}]}]}
const props = { project, drama, to:()=>'/runs' }
function response(offset:number,state='completed'){
  return {status:200,data:{project_id:'movie',revision_id:'fixed',offset,total:refs.length,items:refs.slice(offset,offset+6).map(row=>({...row,state}))}}
}

test('a shared run identifies all matching shots without treating completion as selection',async()=>{
 const view=renderer({request:async()=>response(6)})
 const ui=await view.mount('components/ProjectRuns.vue',{...props,selected:refs[6]})
 try {
   const text=ui.html().replace(/<[^>]*>/g,'')
   assert.match(text,/雾散 · 河岸/)
   assert.match(text,/推开窗/)
   assert.match(text,/回头/)
   assert.match(text,/镜头已选用成果/)
   assert.match(text,/镜头未选用成果/)
   assert.match(text,/已完成/)
   assert.doesNotMatch(text,/不相关|native-task|下一页/)
 }finally{ui.unmount()}
})

test('an expired or ambiguous run locator never opens another task',async()=>{
 assert.equal(selectedRun([refs[0],refs[0]],'video:native-task-0'),undefined)
 assert.equal(serviceLabel('constructor'),'制作任务')
 let requests=0
 const view=renderer({request:async()=>{requests++;return response(0)}})
 const ui=await view.mount('components/ProjectShared.vue',{reader:{project,content:null},tab:'runs'},'/projects?run=video:expired')
 try {
   assert.match(ui.html(),/无法定位/)
   assert.equal(requests,0)
   assert.doesNotMatch(ui.html(),/打开原任务/)
 }finally{ui.unmount()}
})

function environment(t:test.TestContext){
 const events=new EventTarget()
 const doc=Object.assign(new EventTarget(),{visibilityState:'visible'})
 const network={onLine:true}
 for(const [name,value] of Object.entries({window:events,document:doc,navigator:network})){
   const previous=Object.getOwnPropertyDescriptor(globalThis,name)
   Object.defineProperty(globalThis,name,{configurable:true,value})
   t.after(()=>{if(previous)Object.defineProperty(globalThis,name,previous);else Reflect.deleteProperty(globalThis,name)})
 }
 return {events,doc,network}
}

test('offline and hidden pause reads, restored page keeps its offset and access loss stops reads',async t=>{
 const {events,doc,network}=environment(t)
 let deny=false
 const offsets:number[]=[]
 const view=renderer({request:async raw=>{
   const {path,body}=raw as {path:string,body:{offset:number}}
   assert.equal(path,'/api/v1/project/run_status')
   assert.deepEqual(body,{project_id:'movie',revision_id:'fixed',offset:body.offset})
   offsets.push(body.offset)
   return deny?{status:403}:response(body.offset)
 }})
 const ui=await view.mount('components/ProjectRuns.vue',props)
 try {
   await ui.click('next-runs')
   assert.match(ui.html(),/推开窗/)
   network.onLine=false
   events.dispatchEvent(new Event('offline'))
   await ui.settle()
   assert.doesNotMatch(ui.html(),/已完成/)
   assert.match(ui.html(),/连接中断/)
   doc.visibilityState='hidden'
   doc.dispatchEvent(new Event('visibilitychange'))
   network.onLine=true
   events.dispatchEvent(new Event('online'))
   assert.deepEqual(offsets,[0,6])
   doc.visibilityState='visible'
   doc.dispatchEvent(new Event('visibilitychange'))
   await ui.settle()
   assert.deepEqual(offsets,[0,6,6])
   deny=true
   events.dispatchEvent(new Event('online'))
   await ui.settle()
   assert.match(ui.html(),/无法继续查看/)
   assert.doesNotMatch(ui.html(),/推开窗|已完成/)
   events.dispatchEvent(new Event('online'))
   assert.deepEqual(offsets,[0,6,6,6])
 }finally{ui.unmount()}
 events.dispatchEvent(new Event('online'))
 assert.equal(offsets.length,4)
})

test('a slow success from a hidden page cannot overwrite the restored status',async t=>{
 const {doc}=environment(t)
 let resolve!:(value:unknown)=>void
 const wait=new Promise(r=>{resolve=r})
 let count=0
 const ui=await renderer({request:async()=>++count===1?wait:response(0,'running')}).mount('components/ProjectRuns.vue',props)
 try{
  doc.visibilityState='hidden';doc.dispatchEvent(new Event('visibilitychange'))
  doc.visibilityState='visible';doc.dispatchEvent(new Event('visibilitychange'))
  resolve(response(0))
  await ui.settle()
  assert.match(ui.html(),/进行中/)
  assert.doesNotMatch(ui.html(),/已完成/)
 }finally{ui.unmount()}
})

const projectID = '01900000-0000-7000-8000-000000000001'
const base='/ai_short_drama/'+projectID
const detail=base+'/runs?run=video:native-task-6'
const namedShots = shots.map((shot,i)=>({...shot,key:'sh'+i,versions:[],segments:[],definition_refs:[],continuity_keys:[]}))
function boundReader(items=namedShots){
 return {project:{...project,project_id:projectID},content:{ai_short_drama:{
   episodes:[{key:'ep',title:'雾散',scenes:[{key:'river',title:'河岸',shots:items}]}],
   globals:[],usages:[]
 }}}
}
function boundResponse(offset:number) {
 const result=response(offset)
 result.data.project_id=projectID
 return result
}
test('host restore keeps the original job, file filters or candidate only in its own view',()=>{
 const legacy='/projects?category=ai_short_drama&project='+projectID
 for(const [tab,params] of [['runs','run=video%3Anative-task-6'],['files','q=take&file=f1&fileType=video'],['references','candidate=person']]){
   const restored=base+'/'+tab+'?'+params
   assert.equal(canonicalRoute('project',restored),restored)
   assert.equal(canonicalRoute('project',legacy+'&tab='+tab+'&'+params),restored)
   assert.deepEqual(dramaBrowserTarget(restored,{tab:'production',q:undefined}),{path:base+'/production/shots',query:{}})
 }
 assert.equal(canonicalRoute('project',base+'/files?find=take&file=f1'),base+'/files?q=take&file=f1')
 assert.throws(()=>canonicalRoute('project',detail+'&run=video:other'))
})

test('verified job lists distinct shot paths and each shot links to the original task',async()=>{
 const reader=boundReader()
 const view=renderer({request:async()=>boundResponse(6)})
 const ui=await view.mount('components/ProjectShared.vue',{reader,tab:'runs'},canonicalRoute('project',detail))
 try {
   for (const shot of ['sh0','sh1']) assert.ok(ui.html().includes(base+'/production/shots/ep/river/'+shot))
   assert.doesNotMatch(ui.html(),/river\/sh2|href="[^"]*\/runs/)
   const values:Record<string,string>={episode:'ep',scene:'river',shot:'sh0'}
   const target=await view.render('components/drama/DramaShotDetail.vue',{reader,q:(k:string)=>values[k]||'',link:()=>base,materialLink:()=>base,target:'shot'})
   assert.match(target,/查看关联任务/)
   assert.ok(decodeURIComponent(target).includes(detail))
   assert.equal(shotRunLink(projectID,refs,{...refs[6],service_id:'image'}),undefined)
 }finally{ui.unmount()}
})

test('opening a stage shows its own visual without changing the selected version',async()=>{
 const files=[{file_id:'board',path:'board.png'},{file_id:'film',path:'film.mp4'}]
 const versions=files.map(({file_id},i)=>({key:file_id,label:i?'选用成片':'分镜草图',purpose:i?'shot_video':'storyboard',
   file_refs:[{file_id,purpose:i?'video':'image'}],review:{state:'unreviewed'},generation_record_file_ids:[]}))
 const render=async(view:string,changes={})=>{
   const shot={...namedShots[0],versions,selected_versions:[{purpose:'shot_video',version_key:'film'}],
     result_file_ids:['film'],selected_result_file_id:'film',...changes}
   const source=boundReader([shot])
   const reader={...source,project:{...source.project,manifest:{...source.project.manifest,files}},file:(key:string)=>files.find(f=>f.file_id===key)}
   const values:Record<string,string>={episode:'ep',scene:'river',shot:'sh0',view}
   return renderer().render('components/drama/DramaShotDetail.vue',{reader,q:(k:string)=>values[k]||'',link:()=>base,materialLink:()=>base,target:'shot'})
 }
 const board=await render('boards')
 assert.match(board,/分镜草图 <span[^>]*>未选用候选/)
 assert.match(board,/title="board.png"/)
 assert.doesNotMatch(board,/title="film.mp4"/)
 const quality=await render('quality')
 assert.match(quality,/选用成片 <span[^>]*>项目选用/)
 assert.match(quality,/data-testid="shot-playback"/)
 assert.doesNotMatch(quality,/video-open-badge|当前查看版本/)
 assert.doesNotMatch(quality,/title="board.png"/)
 const legacy={versions:[],selected_versions:[],image_file_id:'board'}
 assert.match(await render('boards',legacy),/<h2[^>]*>分镜图/)
 assert.match(await render('quality',legacy),/<h2[^>]*>整镜已选用/)
 const absent=await render('quality',{...legacy,result_file_ids:[],selected_result_file_id:null})
 assert.match(absent,/尚无镜头结果/)
 assert.doesNotMatch(absent,/分镜图|选用成片/)
})
test('ambiguous shots never route to the first of two identical production addresses',async()=>{
 const reader=boundReader([namedShots[0],namedShots[0]])
 const ui=await renderer({request:async()=>boundResponse(6)}).mount('components/ProjectShared.vue',{reader,tab:'runs'},detail)
 try{
   assert.match(ui.html(),/推开窗/)
   assert.doesNotMatch(ui.html(),/production\/shots/)
 }finally{ui.unmount()}
})

test('native navigation cancels on change and late errors cannot appear in the new job',async()=>{
 let cancel!:(err:Error)=>void
 const pending=new Promise((_r,reject)=>{cancel=reject})
 const opened:{name:string,target:unknown,signal:AbortSignal}[]=[]
 const offsets:number[]=[]
 const view=renderer({
   request:async raw=>{const {offset}=(raw as any).body;offsets.push(offset);return boundResponse(offset)},
   capability:async(name,target,{signal})=>{opened.push({name,target,signal});return pending}
 })
 const ui=await view.mount('components/ProjectShared.vue',{reader:boundReader(),tab:'runs'},detail)
 try{
   await ui.click('open-native-run')
   await ui.click('open-native-run')
   assert.equal(opened.length,1)
   assert.equal(opened[0].name,'navigation.openApp')
   assert.deepEqual(opened[0].target,{appId:'video-mcp',path:'/dashboard/tasks/native-task-6'})
   await ui.navigate(base+'/runs')
   assert.equal(opened[0].signal.aborted,true)
   assert.deepEqual(offsets,[6,6])
   assert.match(ui.html(),/7–7/)
   await ui.navigate(base+'/runs?run=video:native-task-0')
   cancel(Error('previous request'))
   await ui.settle()
   assert.deepEqual(offsets,[6,6,0])
   assert.doesNotMatch(ui.html(),/正在打开原任务|无法打开原任务|推开窗/)
   assert.match(ui.html(),/打开原任务/)
 }finally{ui.unmount()}
})

test('denied or mismatched replies disable both native and shot navigation across locator changes',async()=>{
 let count=0
 const view=renderer({request:async()=>++count===1?response(6):{status:403}})
 const ui=await view.mount('components/ProjectShared.vue',{reader:boundReader(),tab:'runs'},detail)
 try{
   assert.match(ui.html(),/暂时无法核对/)
   assert.doesNotMatch(ui.html(),/打开原任务|production\/shots/)
   await ui.navigate(base+'/runs?run=video:native-task-0')
   await ui.navigate(base+'/runs?run=video:expired')
   await ui.navigate(detail)
   assert.equal(count,2)
   assert.match(ui.html(),/无法继续查看/)
   assert.doesNotMatch(ui.html(),/打开原任务|推开窗/)
 }finally{ui.unmount()}
})

test('a missing producer receipt blocks the external task only, recovery reuses the same run',async()=>{
 const states=['unknown','completed','unknown']
 const signals:AbortSignal[]=[]
 const view=renderer({
   request:async()=>{
     const data=boundResponse(6)
     data.data.items[0].state=states.shift()!
     return data
   },
   capability:async(_name,_target,{signal})=>{
     signals.push(signal)
     return new Promise<void>(resolve=>signal.addEventListener('abort',()=>resolve()))
   }
 })
 const ui=await view.mount('components/ProjectShared.vue',{reader:boundReader(),tab:'runs'},detail)
 try{
   assert.match(ui.html(),/暂时无法核对原任务/)
   assert.ok(ui.html().includes(base+'/production/shots/ep/river/sh0'))
   assert.doesNotMatch(ui.html(),/open-native-run/)
   await ui.click('refresh-runs')
   await ui.click('open-native-run')
   assert.equal(signals.length,1)
   await ui.click('refresh-runs')
   assert.ok(signals[0].aborted)
   assert.doesNotMatch(ui.html(),/open-native-run|已完成/)
   assert.equal(ui.router.currentRoute.value.fullPath,detail)
 }finally{ui.unmount()}
})

test('the player, take record and task change together without adopting or leaking a late response', async t=>{
 const videos=['first','second'].map((file_id,i)=>({file_id,path:file_id+'.mp4',role:'video',
   content_ref:{version_id:projectID.slice(0,-1)+(i+1)}}))
 const records=videos.map(f=>({file_id:'record-'+f.file_id,path:'Candidates/'+f.content_ref.version_id+'.json',role:'record'}))
 const versions=videos.map(({file_id,content_ref},i)=>({key:'take-'+content_ref.version_id,label:'原片 '+(i+1),
   purpose:'shot_video',basis_revision_id:projectID,change_note:'记录 '+file_id,change_record_file_id:records[i].file_id,
   file_refs:[{file_id,content_ref,purpose:'video'}],review:{state:i?'unreviewed':'approved'},generation_record_file_ids:[]}))
 const shot={...namedShots[0],versions,selected_versions:[{purpose:'shot_video',version_key:versions[0].key}],
   result_file_ids:videos.map(f=>f.file_id),selected_result_file_id:'first',run_ref:refs[0]}
 const source=boundReader([shot])
 const files=[...videos,...records]
 const delayed=Promise.withResolvers<void>()
 const raw=(i:number)=>({episode_key:'ep',scene_key:'river',shot_key:'sh0',version_id:videos[i].content_ref.version_id,
   run_ref:refs[i],sha256:'a'.repeat(64),size:41,input_revision_id:projectID})
 let reads=0,broken=false
 const reader={...source,project:{...source.project,manifest:{...source.project.manifest,files}},
   file:(key:string)=>files.find(f=>f.file_id===key),media:async(id:string)=>'blob:'+id,
   download:async(id:string)=>({version:{...videos.find(f=>f.file_id===id)?.content_ref,mime:'video/mp4',size:41,sha256:'a'.repeat(64)}}),
   document:async(id:string)=>{
     const index=records.findIndex(r=>r.file_id===id)
     if(!reads++) await delayed.promise
     return {mime:'application/json',text:JSON.stringify({...raw(index),...(broken?{scene_key:'another'}:{})})}
   }}
 const values:Record<string,string>={episode:'ep',scene:'river',shot:'sh0',view:'quality'}
 const view=await renderer().mount('components/drama/DramaShotDetail.vue',{reader,q:(k:string)=>values[k]||'',link:()=>base,materialLink:()=>base,target:'shot'})
 t.after(view.unmount)
 assert.match(view.html(),/blob:first/)
 await view.change('review-take','second')
 delayed.resolve()
 await view.settle()
 const html=decodeURIComponent(view.html())
 assert.match(html,/blob:second/)
 assert.match(html,/原片 2 <span[^>]*>未选用候选/)
 assert.match(html,/run=video:native-task-1/)
 assert.doesNotMatch(html,/run=video:native-task-0|当前查看版本|video-open-badge|查看本版制作依据/)
 assert.match(html,/回片记录/)
 await view.click('switch-take')
 assert.match(decodeURIComponent(view.html()),/run=video:native-task-0/)
 assert.match(view.html(),/原片 1 <span[^>]*>项目选用/)
 const path=shotRunLink(projectID, refs, refs[1], versions[1].key)!
 const back=await renderer({request:async()=>boundResponse(0)}).mount('components/ProjectShared.vue',{reader,tab:'runs'},path)
 t.after(back.unmount)
 assert.ok(back.html().includes('/production/quality/ep/river/sh0?version='+versions[1].key))
 assert.match(back.html(),/此版未选用/)
 await back.navigate(shotRunLink(projectID, refs, refs[0], versions[1].key)!)
 assert.doesNotMatch(back.html(),/production\/|此版已选用/)
 broken=true
 await view.change('review-take','second')
 await view.settle()
 assert.doesNotMatch(view.html(),/查看关联任务/)
 assert.equal(shot.selected_result_file_id,'first')
})

test('production progress resolves only this page of archived takes, including a restored run without a version', async t=>{
 const first=refs[1],second=refs[6]
 const records=[first,second].map((r,i)=>({file_id:'log'+i,role:'record',
   path:'Candidates/video/'+createHash('sha256').update(r.run_id).digest('hex')+'.json'}))
 const versions=records.map((r,i)=>({key:'take-v'+i,purpose:'shot_video',label:'原片 '+(i+1),basis_revision_id:projectID,
   change_record_file_id:r.file_id,file_refs:[{file_id:'file'+i,purpose:'video',content_ref:{version_id:'v'+i}}]}))
 const source=boundReader([{...namedShots[0],versions,run_ref:first,result_file_ids:['file0','file1'],
   selected_result_file_id:'file1',selected_versions:[{purpose:'shot_video',version_key:'take-v1'}]}])
 const reads:string[]=[]
 const waiting=Promise.withResolvers<void>()
 let mismatch=false
 const reader={...source,project:{...source.project,manifest:{...source.project.manifest,files:records}},
   file:(id:string)=>records.find(r=>r.file_id===id),
   download:async(id:string)=>({version:{version_id:'v'+id.at(-1),mime:'video/mp4',sha256:'b'.repeat(64),size:41}}),
   document:async(id:string)=>{
     reads.push(id)
     if (reads.length===1) await waiting.promise
     const i=Number(id.at(-1))
     return {mime:'application/json',text:JSON.stringify({run_ref:mismatch?first:[first,second][i],
       version_id:'v'+i,episode_key:'ep',scene_key:'river',shot_key:'sh0',input_revision_id:projectID,sha256:'b'.repeat(64),size:41})}
   }}
 const ui=await renderer({request:async({body}:any)=>boundResponse(body.offset)})
   .mount('components/ProjectShared.vue',{reader,tab:'runs'},base+'/runs')
 t.after(ui.unmount)
 assert.deepEqual(reads,['log0'])
 assert.doesNotMatch(ui.html(),/推开窗/)
 waiting.resolve()
 await ui.settle()
 assert.match(ui.html(),/推开窗 · 原片 1/)
 await ui.click('next-runs')
 assert.deepEqual(reads,['log0','log1'])
 assert.match(ui.html(),/推开窗 · 原片 2/)
 assert.match(ui.html(),/version=take-v1/)
 await ui.navigate(detail)
 assert.match(ui.html(),/quality\/ep\/river\/sh0\?version=take-v1/)
 assert.match(ui.html(),/此版已选用/)
 await ui.navigate(base+'/runs?run=video:native-task-1')
 assert.match(ui.html(),/此版未选用/)
 assert.doesNotMatch(ui.html(),/此版已选用|镜头已选用成果/)
 mismatch=true
 await ui.navigate(detail)
 assert.doesNotMatch(ui.html(),/quality\/|推开窗|此版已选用/)
 assert.match(ui.html(),/已完成/)
})

const selectedRange={kind:'crew',task_id:'range',generation:'g',phase:'selected',stage:'shooting',
 target_kind:'shot_range',target_key:'sh0',shot_keys:['sh0','sh1'],episode_key:'ep',scene_key:'river',
 input_revision_id:'fixed',production_revision_id:'fixed',input_count:1,input_files:[{file_id:'ref',version_id:'ref-v'}],
 selected_event_id:'take',selection_event_id:'decision',selected_file:{file_id:'combined',version_id:'combined-v'}}
const rangeFiles=['ref','combined'].map(file_id=>({file_id,path:file_id+(file_id==='ref'?'.png':'.mp4'),content_ref:{version_id:file_id+'-v'}}))

test('a task for a retained single take distinguishes a combined selection from a restored one', async t=>{
 const run=refs[6]
 const log={file_id:'log',role:'record',path:'Candidates/video/'+createHash('sha256').update(run.run_id).digest('hex')+'.json'}
 const version={key:'take-single',purpose:'shot_video',label:'原片',basis_revision_id:projectID,change_record_file_id:'log',
  file_refs:[{file_id:'one',purpose:'video',content_ref:{version_id:'single'}}]}
 const source=boundReader([{...namedShots[0],versions:[version],result_file_ids:['one'],selected_result_file_id:'one',
   selected_versions:[{purpose:'shot_video',version_key:version.key}]},namedShots[1]])
 const reader={...source,project:{...source.project,can_write:true,head_revision_id:'fixed',manifest:{...project.manifest,files:[log,...rangeFiles]}},
   file:()=>log,download:async()=>({version:{version_id:'single',mime:'video/mp4',sha256:'b'.repeat(64),size:41}}),
   document:async()=>({mime:'application/json',text:JSON.stringify({run_ref:run,version_id:'single',episode_key:'ep',scene_key:'river',
    shot_key:'sh0',input_revision_id:projectID,sha256:'b'.repeat(64),size:41})})}
 let items=[selectedRange]
 const ui=await renderer({request:async({body}:any)=>boundResponse(body.offset),read:async()=>({project_id:projectID,head_revision_id:'fixed',items})})
   .mount('components/ProjectShared.vue',{reader,tab:'runs'},detail)
 t.after(ui.unmount)
 assert.match(ui.html(),/原分镜 · 恢复后使用/)
 assert.doesNotMatch(ui.html(),/此版已选用/)
 items=[]
 await ui.click('refresh-runs')
 await ui.settle()
 assert.match(ui.html(),/此版已选用/)
 assert.doesNotMatch(ui.html(),/恢复后使用/)
})

test('fixed take reflects live shooting decisions only at the current revision', async t=>{
 const files=['one','two'].map(file_id=>({file_id,path:file_id+'.mp4',content_ref:{version_id:file_id+'-v'}}))
 const versions=files.map(({file_id,content_ref})=>({key:'take-'+file_id,label:'原片 '+file_id,purpose:'shot_video',
   file_refs:[{purpose:'video',file_id,content_ref}],change_note:'拍摄交回，待审看',review:{state:'unreviewed'},generation_record_file_ids:[]}))
 const shot={...namedShots[0],versions,selected_versions:[],result_file_ids:['one','two'],selected_result_file_id:null}
 const source=boundReader([shot])
 const row={kind:'crew',task_id:'one',generation:'g',input_count:0,phase:'selected',stage:'shooting',target_kind:'shot',
  target_key:'sh0',episode_key:'ep',scene_key:'river',input_revision_id:'fixed',production_revision_id:'fixed',
  selected_event_id:'chosen',selected_file:{file_id:'one',version_id:'one-v'}}
 let reads=0
 async function status(items:unknown[],head='fixed',response='fixed'){
   const reader={...source,project:{...source.project,can_write:true,head_revision_id:head,manifest:{...project.manifest,files}},
     media:async(id:string)=>'blob:'+id}
   const q:Record<string,string>={episode:'ep',scene:'river',shot:'sh0',view:'quality',version:'take-one'}
   const view=await renderer({read:async(name)=>{
     reads++
     assert.equal(name,'project.crew_task_list')
     return {project_id:projectID,head_revision_id:response,items}
   }}).mount('components/drama/DramaShotDetail.vue',{reader,q:(k:string)=>q[k]||'',link:()=>base,materialLink:()=>base,target:'shot'},base+'/production/quality/ep/river/sh0?version=take-one')
   t.after(view.unmount)
   return view.html()
 }
 const live=await status([row])
 assert.match(live,/原片 one <span[^>]*>项目选用/)
 assert.match(live,/收片时记录/)
 assert.match(live,/尚无正式审核记录/)
 assert.match(await status([{...row,scene_key:'other'}]),/未选用候选/)
 assert.match(await status([{...row,selected_file:{file_id:'one',version_id:'wrong'}}]),/未选用候选/)
 assert.match(await status([row,{...row,task_id:'two',selected_file:{file_id:'two',version_id:'two-v'}}]),/有不同选用记录/)
 assert.match(await status([row],'fixed','moved'),/选用待核对/)
 assert.match(await status([row],'moved'),/未选用候选/)
 assert.equal(reads,5)
 files.push(...rangeFiles)
 source.content.ai_short_drama.episodes[0].scenes[0].shots.push(namedShots[1])
 const prior=await status([row,selectedRange])
 assert.match(prior,/原分镜 · 恢复后使用/)
 assert.doesNotMatch(prior,/项目选用/)
 assert.match(await status([selectedRange]),/未选用候选/)
 assert.match(await status([row,{...selectedRange,selected_file:{file_id:'combined',version_id:'old'}}]),/选用待核对/)
 assert.match(await status([row,{...selectedRange,scene_key:'else'}]),/项目选用/)
 assert.deepEqual(shot.selected_versions,[])
})

test('quality detail does not call a shot empty when its range is under review',async t=>{
 const sh={...namedShots[0],selected_versions:[],result_file_ids:[],selected_result_file_id:null}
 const reader=boundReader([sh])
 const q:Record<string,string>={episode:'ep',scene:'river',shot:'sh0',view:'quality'}
 for(const hasRangeReview of [false,true]){
   const view=await renderer().mount('components/drama/DramaShotDetail.vue',{reader,hasRangeReview,q:(k:string)=>q[k]||'',
     link:()=>base,materialLink:()=>base,target:'shot'},base+'/production/quality/ep/river/sh0')
   t.after(view.unmount)
   assert.equal(view.html().includes('尚无镜头结果'),!hasRangeReview)
   assert.doesNotMatch(view.html(),/尚无制作候选/)
   assert.match(view.html(),/镜头说明/)
 }
})

test('shooting and quality walls read selections once per page, keeping scenes and revisions separate',async t=>{
 const observer=globalThis.IntersectionObserver
 t.after(()=>{globalThis.IntersectionObserver=observer})
 globalThis.IntersectionObserver=class {
   cb:Function
   constructor(cb:Function){this.cb=cb}
   observe(target:unknown){this.cb([{target,isIntersecting:true,intersectionRect:{width:100,height:100}}])}
   unobserve(){}
   disconnect(){}
 } as any
 const files=['one','two'].map(file_id=>({file_id,path:file_id+'.mp4',content_ref:{version_id:file_id+'-v'}}))
 const versions=files.map(({file_id,content_ref})=>({key:'take-'+file_id,label:'原片 '+file_id,purpose:'shot_video',
   file_refs:[{purpose:'video',file_id,content_ref}]}))
 const shot={...namedShots[0],versions,selected_versions:[],result_file_ids:['one','two'],selected_result_file_id:null}
 const source=boundReader([shot])
 source.content.ai_short_drama.episodes[0].scenes.push({key:'else',title:'另一场',shots:[{...shot}]})
 const row={kind:'crew',task_id:'one',generation:'g',input_count:0,phase:'selected',stage:'shooting',target_kind:'shot',
  target_key:'sh0',episode_key:'ep',scene_key:'river',input_revision_id:'fixed',production_revision_id:'fixed',
  selected_event_id:'chosen',selected_file:{file_id:'one',version_id:'one-v'}}
 let reads=0
 async function wall(view:string,items:unknown[],head='fixed',response='fixed'){
   const reader={...source,project:{...source.project,can_write:true,head_revision_id:head,manifest:{...project.manifest,files}},
     poster:async(id:string)=>'blob:'+id,media:async(id:string)=>'blob:'+id}
   const q:Record<string,string>={episode:'ep',view}
   const page=await renderer({read:async(name,args)=>{
     reads++
     assert.equal(name,'project.crew_task_list')
     return {project_id:projectID,head_revision_id:response,...(args.cursor?{items}:{items:[{...row,task_id:'other',scene_key:'missing'}],next_cursor:'second'})}
   }}).mount('components/drama/DramaProductionView.vue',{reader,q:(k:string)=>q[k]||'',link:()=>base,materialLink:()=>base,shotLink:()=>base})
   t.after(page.unmount)
   return page.html()
 }
 for(const stage of ['quality','']){
   const html=await wall(stage,[row])
   assert.equal(html.match(/整镜已选用/g)?.length,1)
   assert.match(html,/blob:one[^]*另一场[^]*blob:two/)
 }
 assert.equal(reads,4)
 assert.doesNotMatch(await wall('quality',[row],'past'),/整镜已选用/)
 assert.equal(reads,4)
 assert.match(await wall('quality',[row],'fixed','changed'),/选用待核对/)
 assert.match(await wall('quality',[row,{...row,task_id:'other-take',selected_file:{file_id:'two',version_id:'two-v'}}]),/选用待核对/)
 assert.doesNotMatch(await wall('quality',[{...row,timed_out:true}]),/整镜已选用/)
 const range={...row,target_kind:'shot_range',shot_keys:['sh0','sh1'],selection_event_id:'group',
   input_count:1,input_files:[{file_id:'two',version_id:'two-v'}]}
 source.content.ai_short_drama.episodes[0].scenes[0].shots.push({...shot,key:'sh1'})
 const single={...row,task_id:'single',selected_file:{file_id:'two',version_id:'two-v'}}
 const candidate={...range,phase:'waiting_human',selected_event_id:undefined,selection_event_id:undefined,
   selected_file:undefined,candidate_event_id:'qc',candidate_file:range.selected_file}
 const chosen=await wall('quality',[range,single])
 assert.equal(chosen.match(/合拍已选用/g)?.length,2)
 assert.equal(chosen.match(/原镜 /g)?.length,2)
 assert.doesNotMatch(chosen,/整镜已选用/)
 assert.match(chosen,/blob:one[^]*blob:one[^]*另一场[^]*blob:two/)
 const restored=await wall('quality',[candidate,single])
 assert.equal(restored.match(/合拍待选/g)?.length,1)
 assert.match(restored,/整镜已选用[^]*合拍待选/)
 assert.equal((await wall('quality',[{...range,inputs_changed:true}])).match(/原合拍已选用 · 参考已改/g)?.length,2)
 assert.equal((await wall('quality',[{...range,selected_file:{file_id:'one',version_id:'old'}},single])).match(/合拍待核对/g)?.length,2)
 assert.doesNotMatch(await wall('quality',[candidate,{...candidate,task_id:'other-take'}]),/合拍待选/)
 assert.doesNotMatch(await wall('quality',[{...candidate,inputs_changed:true}]),/合拍待选/)
 for(const scene of source.content.ai_short_drama.episodes[0].scenes)
   for(const sh of scene.shots) Object.assign(sh,{versions:[],result_file_ids:[]})
 for(const stage of ['quality','']){
   assert.equal((await wall(stage,[candidate])).match(/合拍待选/g)?.length,2)
   assert.equal((await wall(stage,[range])).match(/合拍已选用/g)?.length,2)
 }
 assert.match(await wall('quality',[range],'fixed','changed'),/选用待核对/)
 const before=reads
 assert.doesNotMatch(await wall('boards',[range]),/合拍已选用/)
 assert.doesNotMatch(await wall('quality',[range],'past'),/合拍已选用/)
 assert.equal(reads,before)
})

test('an archived order keeps its shot locator but opens only the verified video task', async t=>{
 const order='video_order_'+ 'a'.repeat(32), task='video_task_'+ 'b'.repeat(32)
 const ref={service_id:'video',run_id:order}
 const source=boundReader([{...namedShots[0],run_ref:ref}])
 const reader={...source,project:{...source.project,manifest:{...project.manifest,run_refs:[ref]}}}
 const opened:unknown[]=[]
 let mapped:string|undefined=task
 const ui=await renderer({
   request:async()=>({status:200,data:{project_id:projectID,revision_id:'fixed',offset:0,total:1,
      items:[{...ref,state:'completed',task_id:mapped}]}}),
   capability:async(_,target)=>{opened.push(target)}
 }).mount('components/ProjectShared.vue',{reader,tab:'runs'},base+'/runs?run=video:'+order)
 t.after(ui.unmount)
 assert.match(ui.html(),/推开窗/)
 await ui.click('open-native-run')
 assert.deepEqual(opened,[{appId:'video-mcp',path:'/dashboard/tasks/'+task}])
 for(mapped of [undefined,order,'../another','video_task_wrong']){
   await ui.click('refresh-runs')
   assert.doesNotMatch(ui.html(),/打开原任务|已完成/)
   assert.match(ui.html(),/暂时无法核对原任务/)
   assert.match(ui.html(),/production\/shots\/ep\/river\/sh0/)
 }
 mapped=task
 await ui.click('refresh-runs')
 assert.match(ui.html(),/打开原任务/)
})
