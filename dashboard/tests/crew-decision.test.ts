import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'
import { newDecision, restoreDecision, reviewScope, type Decision } from '../src/platform/crew-decision.ts'
import { dramaHref } from '../src/platform/drama-route.ts'

const id=(i:number)=>'01900000-0000-7000-8000-'+String(i).padStart(12,'0')
const project_id=id(1),revision_id=id(2)
const target={kind:'shot',episode:'e1',scene:'c',key:'s'}
const inputRef={file_id:id(14),version_id:id(15)}
const files=[{path:'input.png',file_id:inputRef.file_id,content_ref:{version_id:inputRef.version_id}},{path:'review.mp4',file_id:id(3),content_ref:{version_id:id(4)}}]
const row={task_id:id(5),generation:id(6),input_revision_id:id(10),production_revision_id:revision_id,
  candidate_event_id:id(7),candidate_file:{file_id:id(3),version_id:id(4)},target_kind:'shot',target_key:'s',
  kind:'crew',brief:'开门',phase:'working',episode_key:'e1',scene_key:'c',input_count:1,input_files:[inputRef],stage:'shooting',specialists:['camera']}
const episodes=['e1','e2'].map(key=>({key,title:key,scenes:[{key:'c',title:'室内',shots:[{key:'s',title:'开门'}]}]}))
const next={...row,generation:id(8),candidate_event_id:id(9),brief:'关门'}
function setup(t:test.TestContext,blocked=false) {
  const data=new Map<string,string>()
  const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>{if(blocked)throw Error();data.set(k,v)},removeItem:(k:string)=>data.delete(k)}
  for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null,addEventListener(){},removeEventListener(){}}})){
    const old=Object.getOwnPropertyDescriptor(globalThis,key)
    Object.defineProperty(globalThis,key,{configurable:true,value})
    t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
  }
  const sent:Decision[]=[]
  const state={items:[row],status:200,reads:0,head:revision_id,denyRead:false,decisionDelay:undefined as Promise<void>|undefined,delay:undefined as Promise<void>|undefined,
    accessDelay:undefined as Promise<void>|undefined,accessStatus:200,decisionError:'',decisionCode:''}
  const view=renderer({read:async name=>{assert.equal(name,'project.crew_task_list')
      state.reads++
      const response={project_id,head_revision_id:state.head,items:state.items}
      if(state.delay)await state.delay
      if(state.denyRead)throw new (view.module('platform/client.ts').MCPRequestError)('denied',403)
      return response},
    request:async args=>{
      const {path,body}=args as {path:string;body:Decision}
      if(path==='/api/v1/project/drama_rewrite_available'){
        if(state.accessDelay)await state.accessDelay
        return {status:state.accessStatus,data:{project_id,revision_id,available:false}}
      }
      assert.equal(path,'/api/v1/project/crew_task')
      sent.push(body)
      if(state.decisionDelay)await state.decisionDelay
      if(state.decisionError)throw {code:state.decisionError}
      if(state.decisionCode)return {status:state.status,data:{code:state.decisionCode}}
      if(!state.status) throw Error('offline')
      return {status:state.status,data:{event_id:body.event_id,generation:body.generation,phase:body.action==='restore_shots'?'waiting_human':body.action==='select'?'selected':'working'}}
    }})
  const mount=async(media?: (file:string,kind:string)=>Promise<string>,projectFiles=files,open=true,bodyEpisodes=episodes)=>{
    const panel=await view.mount('components/drama/DramaEditPanel.vue',{
      reader:{media,project:{project_id,revision_id,manifest:{name:'样例',files:projectFiles}},content:{ai_short_drama:{episodes:bodyEpisodes}}},
      choices:[{label:'镜头',target,original:'开门'}],shotDetail:true
    })
    if(open)await panel.click('toggle-text')
    return panel
  }
  return {mount,state,sent,data,view}
}
test('panorama separates running, external, human and review phases by episode',async t=>{
  const pending={...row,candidate_event_id:undefined,candidate_file:undefined}
  const items=[
    {...row,phase:'waiting_human'},
    {...pending,task_id:id(51),phase:'waiting_human'},
    {...pending,task_id:id(52),phase:'waiting_external',episode_key:'e2'},
    {...pending,task_id:id(53),phase:'working',specialists:['camera','lighting']},
    {...pending,task_id:id(54),phase:'waiting_human',timed_out:true},
  ]
  const view=renderer({read:async()=>({project_id,head_revision_id:revision_id,items})})
  const board=await view.mount('components/drama/ProductionBoard.vue',{
    reader:{project:{manifest:{files}}},projectId:project_id,revision:revision_id,authorized:true,files,body:{episodes,deliverables:[],globals:[]},
    link:(change:Record<string,string>)=>dramaHref({projectId:project_id,tab:'overview',query:{},...change})
  })
  t.after(()=>board.unmount())
  assert.match(board.html(),/1 项进行中.*1 项待决定.*1 项待人工处理.*1 项等待服务结果/)
  assert.match(board.html(),/已超时/)
  await board.click('episode-tab')
  await board.click('episode-e2')
  assert.match(board.html(),/0 项进行中.*1 项等待服务结果/)
  assert.doesNotMatch(board.html(),/待决定|待人工处理|待核对|review-select/)
})

test('panorama identifies matching shot names in different episodes before opening either task',async t=>{
  const items=[row,{...row,task_id:id(52),episode_key:'e2'}]
  const view=renderer({read:async()=>({project_id,head_revision_id:revision_id,items})})
  const board=await view.mount('components/drama/ProductionBoard.vue',{
    reader:{project:{manifest:{files}}},projectId:project_id,revision:revision_id,authorized:true,files,
    body:{episodes,deliverables:[],globals:[]},link:()=>'/'
  })
  t.after(()=>board.unmount())
  const html=board.html()
  const summaries=html.match(/<summary[^>]*>.*?<\/summary>/gs)??[]
  assert.equal(summaries.length,2)
  for(const ep of episodes){
    const label=ep.title+' · 室内 · 开门'
    assert.equal(summaries.filter(summary=>summary.includes(label)).length,1)
    assert.ok(html.includes('aria-label="待决定 · '+label+' · 开门"'))
  }
  assert.doesNotMatch(html,/01900000-0000-7000-/)
})

test('an overdue service is separate from a failed job and only links to the matching project run',async t=>{
 const run={service_id:'video',run_id:'task_123456789010'}
 const waiting={...row,phase:'waiting_external',wait_overdue:true,waiting_run:run,candidate_event_id:undefined,candidate_file:undefined}
 const view=renderer({read:async name=>{
  assert.equal(name,'project.crew_task_list')
  return {project_id,head_revision_id:revision_id,items:[waiting]}
 }})
 for(const refs of [[run],[],[run,run],[{...run,service_id:'image'}]]){
  const project={project_id,revision_id,manifest:{files,run_refs:refs}}
  const board=await view.mount('components/drama/ProductionBoard.vue',{
   reader:{project},projectId:project_id,revision:revision_id,authorized:true,files,body:{episodes,deliverables:[],globals:[]},
   link:(change:Record<string,string>)=>dramaHref({projectId:project_id,tab:'overview',query:{},...change})
  })
  try{
   await board.click('work-detail')
   assert.match(board.html(),/1 项等待超时/)
   assert.match(board.html(),/请核对原任务结果/)
   assert.doesNotMatch(board.html(),/项等待服务结果|已失败|重新生成/)
   if(refs.length===1 && refs[0].service_id==='video'){
    assert.match(board.html(),/查看视频制作进度/)
    assert.match(board.html(),/run=video(%3A|:)task_123456789010/)
   }else assert.doesNotMatch(board.html(),/wait-run/)
  }finally{board.unmount()}
 }
})
test('review belongs to its shot candidate and works without opening the text dialog',async t=>{
  const {mount,state,sent}=setup(t)
  state.items.push({...next,task_id:id(12)})
  const panel=await mount(undefined,files,false)
  try {
    const html=panel.html()
    assert.doesNotMatch(html,/<aside/)
    assert.equal(html.match(/data-testid="review-select"/g)?.length,2)
    for(const label of ['开门','关门']){
      const card=html.split('待审作品 · '+label)[1].split('</section>')[0]
      assert.match(card,/review-note/)
      assert.match(card,/review-select/)
      assert.match(card,/review-revise/)
    }
    await panel.fill('review-note','保留开门动作，缩短停顿')
    await panel.click('review-revise')
    assert.equal(sent.length,1)
    assert.equal(sent[0].submission.candidate_event_id,row.candidate_event_id)
    assert.equal(sent[0].submission.note,'保留开门动作，缩短停顿')
    assert.match(panel.html(),/已退回原任务继续返修/)
    assert.doesNotMatch(panel.html(),/<aside|待审作品 · 开门/)
    await panel.click('toggle-text')
    assert.doesNotMatch(panel.html().split('<aside')[1],/review-select|review-note/)
  } finally { panel.unmount() }
})
test('inline selection verifies access and never posts a replacement or an outdated shot',async t=>{
  const {mount,state,sent,tick}=follow(t)
  const panel=await mount(undefined,files,false)
  try {
    let done!:()=>void
    state.accessDelay=new Promise<void>(resolve=>{done=resolve})
    await panel.click('review-select')
    state.items=[next]
    tick()
    await panel.settle()
    done()
    await panel.settle()
    assert.equal(sent.length,0)
    assert.match(panel.html(),/待审作品 · 关门/)
    state.accessStatus=409
    await panel.click('review-select')
    assert.equal(sent.length,0)
    assert.match(panel.html(),/项目已有更新/)
    assert.doesNotMatch(panel.html(),/review-select|待审作品/)
  } finally { panel.unmount() }
})
test('inline selection recovers the exact original event without an open dialog',async t=>{
  const {mount,state,sent}=setup(t)
  state.status=0
  const first=await mount(undefined,files,false)
  try {
    await first.click('review-select')
    assert.equal(sent.length,1)
  } finally { first.unmount() }
  state.status=200
  state.items=[next]
  const panel=await mount(undefined,files,false)
  try {
    assert.match(panel.html(),/上次采用尚未确认/)
    assert.equal(sent.length,1)
    await panel.click('retry-decision')
    assert.deepEqual(sent,[sent[0],sent[0]])
    assert.doesNotMatch(panel.html(),/<aside|retry-decision/)
  } finally { panel.unmount() }
})

test('pending saves and permission changes prevent direct review submissions',async t=>{
  const {mount,state,data,sent}=setup(t)
  const panel=await mount(undefined,files,false)
  try {
    const key='project.edit.v1:'+JSON.stringify(['test-user','test-org','test-station','test-installation',project_id])
    data.set(key,'pending')
    await panel.click('review-select')
    assert.match(panel.html(),/保存结果待确认/)
    assert.equal(sent.length,0)
    data.delete(key)
    state.accessStatus=403
    await panel.click('review-select')
    assert.match(panel.html(),/项目编辑权已变化/)
    assert.doesNotMatch(panel.html(),/review-select|待审作品/)
    assert.equal(sent.length,0)
  } finally { panel.unmount() }
})
test('selection omits blank note and clears only the decided item',async t=>{
  const {mount,sent,state}=setup(t)
  state.items.push({...next,task_id:id(12)})
  const panel=await mount()
  await panel.click('review-select')
  assert.equal(sent.length,1)
  assert.deepEqual(sent[0].submission,{kind:'selection',candidate_event_id:id(7)})
  assert.match(panel.html(),/已采用原候选/)
  assert.match(panel.html(),/待审 · 关门/)
  panel.unmount()
})
test('recovery after offline revise never posts to the replacement candidate',async t=>{
  const {mount,state,sent}=setup(t)
  state.status=0
  let panel=await mount()
  await panel.click('review-revise')
  assert.match(panel.html(),/请填写返修意见/)
  assert.equal(sent.length,0)
  await panel.fill('review-note',' 收短片尾 ')
  panel.unmount()
  panel=await mount()
  await panel.click('review-revise')
  assert.equal(sent[0].submission.note,'收短片尾')
  assert.match(panel.html(),/回执未确认/)
  panel.unmount()
  state.items=[next]
  state.status=200
  panel=await mount()
  assert.match(panel.html(),/上次返修尚未确认/)
  assert.equal(sent.length,1)
  await panel.click('retry-decision')
  assert.deepEqual(sent,[sent[0],sent[0]])
  assert.match(panel.html(),/待审 · 关门/)
  await panel.click('review-revise')
  assert.match(panel.html(),/请填写返修意见/)
  assert.equal(sent.length,2)
  panel.unmount()
})
test('retry after original disappeared and no current candidates',async t=>{
  const {mount,state,sent}=setup(t)
  state.status=503
  let panel=await mount()
  await panel.click('review-select')
  panel.unmount()
  state.items=[]
  state.status=200
  panel=await mount()
  await panel.click('retry-decision')
  assert.deepEqual(sent,[sent[0],sent[0]])
  assert.match(panel.html(),/已采用原候选/)
  panel.unmount()
})
test('recovery storage denied leaves the decision unsent',async t=>{
  const {mount,sent}=setup(t,true)
  const panel=await mount()
  await panel.click('review-select')
  assert.equal(sent.length,0)
  assert.match(panel.html(),/本次未提交/)
  panel.unmount()
})
test('conflict reloads current candidate, withdrawal removes actions',async t=>{
  const {mount,state}=setup(t)
  state.status=409
  const panel=await mount()
  await panel.click('review-select')
  assert.match(panel.html(),/候选已变化/)
  state.items=[next]
  await panel.click('reload-reviews')
  assert.match(panel.html(),/待审 · 关门/)
  state.status=403
  await panel.click('review-select')
  assert.match(panel.html(),/已无审核权限/)
  assert.doesNotMatch(panel.html(),/review-select|retry-decision|MCP 对话/)
  panel.unmount()
})
test('stored decisions bind account, installation, project revision and shot',()=>{
  const c={userId:'u',organizationId:'o',stationId:'s',appId:'project',installationId:'i',projectId:project_id,contextRevision:'1'}
  const key=reviewScope(c,project_id,revision_id,target)
  for (const field of ['userId','organizationId','stationId','installationId','appId']){
    assert.notEqual(key,reviewScope({...c,[field]:'new'},project_id,revision_id,target))
  }
  assert.notEqual(key,reviewScope(c,project_id,revision_id,{...target,episode:'e2'}))
  const req=newDecision(project_id,revision_id,row,'select','')
  assert.throws(()=>restoreDecision(JSON.stringify(req),project_id,id(12)))
  assert.throws(()=>restoreDecision(JSON.stringify({...req,extra:42}),project_id,revision_id))
})
test('panorama counts parallel work only in selected episode and links to shot',async t=>{
  const other={...next,task_id:id(11),episode_key:'e2',candidate_event_id:undefined,candidate_file:undefined}
  const view=renderer({read:async()=>({project_id,head_revision_id:revision_id,items:[row,other]})})
  const board=await view.mount('components/drama/ProductionBoard.vue',{
    reader:{project:{manifest:{files}}},projectId:project_id,revision:revision_id,authorized:true,files,body:{episodes,deliverables:[],globals:[]},
    link:(change:Record<string,string>)=>dramaHref({projectId:project_id,tab:'overview',query:{},...change})
  })
  t.after(()=>board.unmount())
  assert.match(board.html(),/1 项进行中.*1 项待决定/)
  assert.match(board.html(),/production\/shots\/e1\/c\/s/)
  assert.doesNotMatch(board.html(),/MCP 对话/)
  await board.click('episode-tab')
  await board.click('episode-e1')
  assert.match(board.html(),/0 项进行中.*1 项待决定/)
  await board.click('episode-e2')
  assert.match(board.html(),/1 项进行中/)
  assert.doesNotMatch(board.html(),/待决定/)
})
test('reopening the selected work shows only its authorized version outside the dialog',async t=>{
 const {mount,state}=setup(t)
 const selected={...row,phase:'selected',selected_event_id:row.candidate_event_id,selected_file:row.candidate_file,candidate_event_id:undefined,candidate_file:undefined}
 const first=await mount()
 state.items=[selected]
 await first.click('review-select')
 assert.match(first.html(),/已采用作品 · 开门/)
 assert.doesNotMatch(first.html(),/尚未从当前修订|review-select/)
 first.unmount()
 const reopened=await mount()
 assert.match(reopened.html(),/已采用作品 · 开门/)
 assert.doesNotMatch(reopened.html().split('<aside')[1],/已采用作品|review-select/)
 reopened.unmount()
 state.items=[{...selected,selected_file:{...selected.selected_file,version_id:id(30)}}]
 const stale=await mount()
 assert.doesNotMatch(stale.html(),/已采用作品|review-select/)
 stale.unmount()
})

test('production progress restores the exact episode and decision without exposing the specialist input list',async t=>{
  const {data}=setup(t)
  const input={file_id:id(35),version_id:id(36)}
  const catalog=[...files,{file_id:input.file_id,path:'inputs/original.png',content_ref:{version_id:input.version_id}}]
  const task={...row,input_files:[input]}
  let current=task,denied=false,reads=0
  const view=renderer({read:async name=>{
    assert.equal(name,'project.crew_task_list')
    reads++
    if(denied)throw new (view.module('platform/client.ts').MCPRequestError)('denied',403)
    return {project_id,head_revision_id:revision_id,items:[current]}
  }})
  const mount=()=>view.mount('components/drama/ProductionBoard.vue',{
    reader:{project:{manifest:{files:catalog}}},projectId:project_id,revision:revision_id,authorized:true,
    files:catalog,body:{episodes,deliverables:[],globals:[]},
    link:(change:Record<string,string>)=>dramaHref({projectId:project_id,tab:'overview',query:{},...change})
  })
  const first=await mount()
  assert.doesNotMatch(first.html(),/待决定作品|本次输入/)
  await first.click('episode-tab')
  await first.click('episode-e1')
  await first.click('work-detail')
  assert.match(first.html(),/拍摄 · /)
  assert.doesNotMatch(first.html(),/拍摄 · 摄影|制作阶段与专员/)
  assert.match(first.html(),/待决定作品/)
  assert.doesNotMatch(first.html(),/本次输入/)
  assert.doesNotMatch(first.html(),/MCP 对话|采用到当前对象/)
  first.unmount()
  assert.doesNotMatch(JSON.stringify([...data.values()]),/original.png|开门|review.mp4/)
  const back=await mount()
  assert.equal(reads,2)
  assert.match(back.html(),/待决定作品/)
  assert.doesNotMatch(back.html(),/本次输入/)
  back.unmount()
  current={...task,generation:id(37)}
  const changed=await mount()
  assert.doesNotMatch(changed.html(),/待决定作品|本次输入/)
  await changed.click('work-detail')
  changed.unmount()
  denied=true
  const locked=await mount()
  assert.match(locked.html(),/已无制作任务访问权限/)
  assert.doesNotMatch(locked.html(),/待决定作品|本次输入|开门/)
  assert.equal(data.size,0)
  locked.unmount()
})

test('background task results cannot replace a changed project and the refresh action reloads the project',async t=>{
  setup(t)
  const events=new EventTarget()
  Object.assign(document,{visibilityState:'visible',addEventListener:events.addEventListener.bind(events),removeEventListener:events.removeEventListener.bind(events)})
  let refresh=0,count=0
  let finish!:()=>void
  const pending=new Promise<void>(resolve=>{finish=resolve})
  const view=renderer({read:async()=>{
    const turn=++count
    if(turn===2)await pending
    return {project_id,head_revision_id:turn===3?id(81):revision_id,items:[row]}
  }})
  const board=await view.mount('components/drama/ProductionBoard.vue',{
    reader:{project:{manifest:{files}}},projectId:project_id,revision:revision_id,authorized:true,
    files,body:{episodes,deliverables:[],globals:[]},onRefresh:()=>{refresh++},
    link:(change:Record<string,string>)=>dramaHref({projectId:project_id,tab:'overview',query:{},...change})
  })
  t.after(()=>board.unmount())
  await board.click('work-detail')
  assert.match(board.html(),/待决定作品/)
  const visibility=async (state:string)=>{Object.assign(document,{visibilityState:state});events.dispatchEvent(new Event('visibilitychange'));await board.settle(3)}
  await visibility('hidden')
  assert.doesNotMatch(board.html(),/待决定作品/)
  await visibility('visible')
  await visibility('hidden')
  await visibility('visible')
  finish()
  await board.settle()
  assert.doesNotMatch(board.html(),/待决定作品/)
  assert.match(board.html(),/项目已更新/)
  await board.click('reopen-project')
  assert.equal(refresh,1)
})

function follow(t:test.TestContext) {
  const fixture=setup(t)
  const network=new EventTarget(), visibility=new EventTarget()
  for(const [host,bus] of [[window,network],[document,visibility]] as const){
    Object.assign(host,{addEventListener:bus.addEventListener.bind(bus),removeEventListener:bus.removeEventListener.bind(bus)})
  }
  Object.assign(document,{visibilityState:'visible'})
  t.mock.timers.enable({apis:['setInterval']})
  return {...fixture,
    tick:()=>t.mock.timers.tick(30000),
    visible:(show:boolean)=>{
      Object.assign(document,{visibilityState:show?'visible':'hidden'})
      visibility.dispatchEvent(new Event('visibilitychange'))
    },
    online:(yes:boolean)=>network.dispatchEvent(new Event(yes?'online':'offline'))}
}
test('a desktop submission appears on the open shot, switches feedback scope and never submits on reconnect',async t=>{
  const {mount,state,sent,online,tick}=follow(t)
  state.items=[]
  const panel=await mount()
  t.after(()=>panel.unmount())
  assert.doesNotMatch(panel.html(),/review-select/)
  state.items=[row]
  tick()
  await panel.settle()
  assert.match(panel.html(),/待审 · 开门/)
  await panel.fill('review-note','按原画面返修')
  online(false)
  await panel.settle()
  assert.match(panel.html(),/网络已断开/)
  assert.doesNotMatch(panel.html(),/review-select|待审作品/)
  tick()
  assert.equal(state.reads,2)
  state.items=[next]
  online(true)
  await panel.settle()
  assert.match(panel.html(),/待审 · 关门/)
  await panel.click('review-revise')
  assert.match(panel.html(),/请填写返修意见/)
  assert.equal(sent.length,0)
  state.items=[row]
  tick()
  await panel.settle()
  await panel.click('review-revise')
  assert.equal(sent.length,1)
  assert.equal(sent[0].submission.note,'按原画面返修')
  assert.equal(sent[0].submission.candidate_event_id,row.candidate_event_id)
})
test('late review reads are discarded on hide and active permission loss stops all further polling',async t=>{
  const {mount,state,sent,visible,tick}=follow(t)
  const panel=await mount()
  t.after(()=>panel.unmount())
  let done!:()=>void
  state.delay=new Promise<void>(resolve=>{done=resolve})
  tick()
  await panel.settle(2)
  await panel.click('review-select')
  assert.equal(sent.length,0)
  visible(false)
  tick()
  await panel.settle()
  assert.equal(state.reads,2)
  assert.doesNotMatch(panel.html(),/review-select/)
  state.delay=undefined
  state.items=[next]
  visible(true)
  await panel.settle()
  done()
  await panel.settle()
  assert.match(panel.html(),/待审 · 关门/)
  assert.doesNotMatch(panel.html(),/待审 · 开门/)
  state.denyRead=true
  tick()
  await panel.settle()
  assert.match(panel.html(),/已无审核权限/)
  assert.doesNotMatch(panel.html(),/MCP 对话|review-select|关门/)
  tick()
  assert.equal(state.reads,4)
  assert.equal(sent.length,0)
})
test('reconnecting while a reply is pending refreshes immediately after a lost reply, without replay',async t=>{
  const {mount,state,sent,online}=follow(t)
  let finish!:()=>void
  state.decisionDelay=new Promise<void>(resolve=>{finish=resolve})
  state.status=0
  const panel=await mount()
  await panel.click('review-select')
  online(false)
  await panel.settle()
  state.items=[next]
  online(true)
  await panel.settle()
  assert.equal(state.reads,1)
  finish()
  await panel.settle()
  assert.equal(state.reads,2)
  assert.equal(sent.length,1)
  assert.match(panel.html(),/待审 · 关门/)
  assert.match(panel.html(),/上次采用尚未确认/)
  assert.doesNotMatch(panel.html(),/待审 · 开门/)
  panel.unmount()
})
test('a delayed receipt cannot remove a newer local decision or send the former retry',async t=>{
  const {mount,state,data,sent}=setup(t)
  let finish!:()=>void
  state.decisionDelay=new Promise<void>(resolve=>{finish=resolve})
  const panel=await mount()
  await panel.click('review-select')
  const key=[...data.keys()].find(k=>k.startsWith('project.review.v1.') && data.get(k)===JSON.stringify(sent[0]))!
  assert.ok(key)
  const replacement=newDecision(project_id,revision_id,next,'revise','请按新画面返修')
  data.set(key,JSON.stringify(replacement))
  state.items=[next]
  finish()
  await panel.settle()
  assert.equal(data.get(key),JSON.stringify(replacement))
  assert.match(panel.html(),/上次返修尚未确认/)
  assert.doesNotMatch(panel.html(),/已采用原候选/)
  data.delete(key)
  await panel.click('retry-decision')
  assert.equal(sent.length,1)
  assert.doesNotMatch(panel.html(),/上次返修尚未确认/)
  panel.unmount()
})

test('unconfirmed decisions never replay automatically while polling or after reconnect',async t=>{
  const {mount,state,sent,online,tick}=follow(t)
  state.status=503
  const panel=await mount()
  t.after(()=>panel.unmount())
  await panel.click('review-select')
  online(false)
  online(true)
  await panel.settle()
  tick()
  await panel.settle()
  assert.equal(sent.length,1)
  assert.match(panel.html(),/上次采用尚未确认/)
  state.head=id(81)
  tick()
  await panel.settle()
  assert.match(panel.html(),/读取最新项目/)
  assert.doesNotMatch(panel.html(),/MCP 对话|review-select/)
  assert.equal(sent.length,1)
})

const imageFiles = [files[0],{...files[1],path:'review.png'}]
test('compare uses only bound inputs in the work area and never posts a decision',async t=>{
 const {mount,state,sent}=setup(t)
 const extra={file_id:id(88),version_id:id(89)}
 state.items=[{...row,input_count:2,input_files:[inputRef,extra]}]
 const reads:string[]=[]
 const ui=await mount(async (file,kind)=>{
   assert.equal(kind,'image')
   reads.push(file)
   return 'blob:'+file
 },[...imageFiles,{path:'second.webp',file_id:extra.file_id,content_ref:{version_id:extra.version_id}}])
 try{
  assert.deepEqual(reads,[])
  await ui.click('compare-original')
  assert.deepEqual(reads,[inputRef.file_id,id(3)])
  assert.match(ui.html(),/原图与待审作品分界/)
  assert.doesNotMatch(ui.html().split('<aside')[1],/blob:|<img|对照原图/)
  await ui.change('compare-source','1')
  assert.deepEqual(reads.slice(2),[extra.file_id,id(3)])
  assert.ok(!ui.html().includes('blob:'+inputRef.file_id))
  assert.ok(ui.html().includes('blob:'+extra.file_id))
  await ui.click('exit-compare')
  assert.doesNotMatch(ui.html(),/blob:|原图与待审作品分界/)
  assert.deepEqual(sent,[])
 }finally{ui.unmount()}
})

test('no comparison is offered for a stale original, a candidate as its own source or video',async t=>{
 const {mount,state}=setup(t)
 for(const [ref,manifest] of [[{...inputRef,version_id:id(99)},imageFiles],[row.candidate_file,imageFiles],[inputRef,files]] as const){
  state.items=[{...row,input_revision_id:revision_id,input_files:[ref]}]
  const ui=await mount(undefined,manifest)
  try{
   assert.match(ui.html(),/待审作品/)
   assert.doesNotMatch(ui.html(),/对照原图/)
  }finally{ui.unmount()}
 }
})

test('comparison failure can be retried, closing suppresses stale images and loss of permission closes review',async t=>{
 const {mount,view,sent}=setup(t)
 let resolve!:(value:string)=>void
 const pending=new Promise<string>(r=>{resolve=r})
 let mode='fail'
 const ui=await mount(async file=>{
   if(mode==='fail')throw Error()
   if(mode==='slow')return pending
   if(mode==='denied')throw new (view.module('platform/client.ts').MCPRequestError)('denied',403)
   return 'blob:'+file
 },imageFiles)
 try{
   await ui.click('compare-original')
   assert.match(ui.html(),/暂时无法对照/)
   mode='slow'
   await ui.click('retry-compare')
   await ui.click('exit-compare')
   resolve('blob:expired')
   await ui.settle()
   assert.doesNotMatch(ui.html(),/blob:expired/)
   mode='denied'
   await ui.click('compare-original')
   assert.match(ui.html(),/无法继续查看审核画面/)
   assert.doesNotMatch(ui.html(),/MCP 对话|review-select|对照原图/)
   assert.deepEqual(sent,[])
 }finally{ui.unmount()}
})

test('a late denial for an old comparison does not dismiss the replacement candidate',async t=>{
  const {mount,state,sent,tick}=follow(t)
  let reject!:(reason:unknown)=>void
  const waiting=new Promise<string>((_,fail)=>{reject=fail})
  const ui=await mount(async file=>file===inputRef.file_id?waiting:'blob:example',imageFiles)
  try{
    await ui.click('compare-original')
    state.items=[next]
    tick()
    await ui.settle()
    reject({code:'CONTENT_DENIED'})
    await ui.settle()
    assert.match(ui.html(),/待审 · 关门/)
    assert.doesNotMatch(ui.html(),/无法继续查看|待审 · 开门/)
    assert.deepEqual(sent,[])
  }finally{ui.unmount()}
})
test('a temporary failure of one comparison image cannot mask denial of the other',async t=>{
  const {mount,sent}=setup(t)
  let reject!:(reason:unknown)=>void
  const waiting=new Promise<string>((_,fail)=>{reject=fail})
  const ui=await mount(async file=>{
    if(file===inputRef.file_id)throw Error('unavailable')
    return waiting
  },imageFiles)
  try{
    await ui.click('compare-original')
    reject({code:'CONTENT_DENIED'})
    await ui.settle()
    assert.match(ui.html(),/无法继续查看审核画面/)
    assert.doesNotMatch(ui.html(),/review-select|当前对象对话|MCP 对话|对照原图/)
    assert.deepEqual(sent,[])
  }finally{ui.unmount()}
})
test('host hiding a still visible tab clears comparison and rechecks once on return',async t=>{
  const {mount,state,sent,view,tick,online}=follow(t)
  const ui=await mount(async file=>'blob:'+file,imageFiles)
  try{
    await ui.click('compare-original')
    assert.match(ui.html(),/原图与待审作品分界/)
    view.lifecycle('hidden')
    online(false)
    online(true)
    tick()
    await ui.settle()
    assert.equal(state.reads,1)
    assert.doesNotMatch(ui.html(),/blob:|review-select|对照原图/)
    state.items=[next]
    view.lifecycle('active')
    await ui.settle()
    assert.equal(state.reads,2)
    assert.match(ui.html(),/待审作品 · 关门/)
    assert.doesNotMatch(ui.html(),/blob:|原图与待审作品分界/)
    view.lifecycle('dispose')
    view.lifecycle('active')
    tick()
    await ui.settle()
    assert.equal(state.reads,2)
    assert.deepEqual(sent,[])
  }finally{ui.unmount()}
})

const selectedImage={...row,phase:'selected',selected_event_id:row.candidate_event_id,selected_file:row.candidate_file,candidate_event_id:undefined,candidate_file:undefined}
const fixedImage=[files[0],{...imageFiles[1],content_ref:{version_id:id(4),store_id:id(98),artifact_id:id(99)}}]
test('review does not dispatch a decision while access is being rechecked',async t=>{
  const {mount,state,sent,data}=setup(t)
  let release!:()=>void
  state.accessStatus=403
  state.accessDelay=new Promise(resolve=>{release=resolve})
  const ui=await mount()
  try{
    await ui.click('review-select')
    assert.equal(sent.length,0)
    assert.equal(data.size,0)
    release()
    await ui.settle()
    assert.doesNotMatch(ui.html(),/review-select|MCP 对话/)
  }finally{release();ui.unmount()}
})
test('review closes on SDK denial or expired session instead of offering a retry',async t=>{
  const {mount,state,sent,data}=setup(t)
  for(const [status,thrown,code] of [[200,'SESSION_REVOKED',''],[410,'',''],[503,'','DASHBOARD_DENIED']] as const){
    data.clear()
    sent.length=0
    state.status=status
    state.decisionError=thrown
    state.decisionCode=code
    const ui=await mount()
    try{
      await ui.click('review-select')
      assert.match(ui.html(),/已无审核权限/)
      assert.doesNotMatch(ui.html(),/review-select|MCP 对话|重试原决定|待审作品/)
      assert.equal(sent.length,1)
      assert.ok([...data.values()].includes(JSON.stringify(sent[0])))
    }finally{ui.unmount()}
  }
})
test('denied media closes standalone candidate, comparison preview and adopted image alike',async t=>{
  const {mount,state,sent}=setup(t)
  const old=Object.getOwnPropertyDescriptor(globalThis,'IntersectionObserver')
  let show=()=>{}
  Object.defineProperty(globalThis,'IntersectionObserver',{configurable:true,value:class {
    notify:Function; constructor(notify:Function){this.notify=notify}
    observe(target:unknown){show=()=>this.notify([{target,isIntersecting:true,intersectionRect:{width:10,height:10}}])}
    unobserve(){} disconnect(){}
  }})
  t.after(()=>{if(old)Object.defineProperty(globalThis,'IntersectionObserver',old);else Reflect.deleteProperty(globalThis,'IntersectionObserver')})
  for(const item of [row,{...row,input_revision_id:revision_id,input_count:0,input_files:[]},selectedImage]){
    state.items=[item]
    const ui=await mount(async()=>{throw {code:'CONTENT_DENIED'}},fixedImage)
    try{
      assert.match(ui.html(),/MCP 对话/)
      show()
      await ui.settle()
      assert.match(ui.html(),/无法继续查看/)
      assert.doesNotMatch(ui.html(),/review-select|当前对象对话|MCP 对话|用作视频首帧|对照原图/)
      assert.deepEqual(sent,[])
    }finally{ui.unmount()}
  }
})
test('reopening the conversation does not reopen a first frame draft before permission is known',async t=>{
  const {mount,state,data,sent}=setup(t)
  state.items=[selectedImage]
  const ui=await mount(undefined,fixedImage)
  let release!:()=>void
  try{
    await ui.click('use-first-frame')
    await ui.fill('video-request','慢慢推进')
    await ui.click('toggle-text')
    state.accessDelay=new Promise(resolve=>{release=resolve})
    state.accessStatus=403
    await ui.click('toggle-text')
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    release()
    await ui.settle()
    assert.match(ui.html(),/项目编辑权已变化/)
    assert.doesNotMatch(ui.html(),/视频首帧草稿|用作视频首帧|当前对象对话/)
    assert.ok([...data.values()].some(value=>value.includes('慢慢推进')))
    assert.deepEqual(sent,[])
  }finally{release?.();ui.unmount()}
})
test('a single first frame click waits for access and ignores a late response after closing',async t=>{
  const {mount,state,sent}=setup(t)
  state.items=[selectedImage]
  const ui=await mount(undefined,fixedImage)
  let release!:()=>void
  try{
    await ui.click('toggle-text')
    state.accessDelay=new Promise(resolve=>{release=resolve})
    await ui.click('use-first-frame')
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    await ui.click('toggle-text')
    await ui.click('toggle-text')
    release()
    await ui.settle()
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    await ui.click('toggle-text')
    state.accessDelay=new Promise(resolve=>{release=resolve})
    await ui.click('use-first-frame')
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    release()
    await ui.settle()
    assert.match(ui.html(),/视频首帧草稿/)
    assert.deepEqual(sent,[])
  }finally{release?.();ui.unmount()}
})
test('opening from the works area checks the exact adoption again even when the same image was selected',async t=>{
  const {mount,state,sent}=setup(t)
  state.items=[selectedImage]
  const ui=await mount(undefined,fixedImage)
  try{
    await ui.click('use-first-frame')
    await ui.fill('video-request','慢慢推进')
    await ui.click('toggle-text')
    state.items=[{...selectedImage,selected_event_id:id(85)}]
    await ui.click('use-first-frame')
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    await ui.click('use-first-frame')
    assert.match(ui.html(),/视频首帧草稿/)
    assert.doesNotMatch(ui.html(),/草稿已保留/)
    assert.deepEqual(sent,[])
  }finally{ui.unmount()}
})
test('first frame waits for a matching editable revision and leaves changed instructions alone',async t=>{
  const {mount,state,data,sent}=setup(t)
  state.items=[selectedImage]
  const ui=await mount(undefined,fixedImage)
  let release!:()=>void
  try{
    const instruction='用开门作首帧，慢慢推进'
    await ui.fill('request-draft',instruction)
    state.accessStatus=503
    await ui.click('preview-text')
    assert.match(ui.html(),/暂时无法核对编辑权限/)
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    state.accessStatus=200
    state.delay=new Promise(resolve=>{release=resolve})
    await ui.click('preview-text')
    await ui.fill('request-draft','用开门作首帧，拉远')
    release()
    await ui.settle()
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    assert.ok([...data.values()].includes('用开门作首帧，拉远'))
    state.items=[selectedImage,{...selectedImage,task_id:id(64),selected_event_id:id(65)}]
    await ui.click('preview-text')
    assert.match(ui.html(),/已采用作品有变化/)
    assert.doesNotMatch(ui.html(),/视频首帧草稿/)
    assert.ok(![...data.keys()].some(key=>key.includes('.firstFrame.')))
    assert.deepEqual(sent,[])
  }finally{release?.();ui.unmount()}
})
test('a named first frame shares the button draft without replacing different instructions',async t=>{
 const {mount,state,data,sent}=setup(t)
 state.items=[{...selectedImage,brief:'B'}]
 const ui=await mount(undefined,fixedImage)
 try{
   await ui.fill('request-draft','用 B 作首帧，缓慢推近，时长 4 秒')
   assert.match(ui.html(),/填写首帧草稿/)
   await ui.click('preview-text')
   assert.match(ui.html(),/视频首帧 · B/)
   assert.doesNotMatch(ui.html().split('<aside')[1],/<img|采用到当前对象/)
   const stored=()=>JSON.parse([...data].find(([key])=>key.includes('.firstFrame.'))![1])
   assert.deepEqual(stored(),{text:'缓慢推近',seconds:'4'})
   await ui.click('collapse-video')
   await ui.click('use-first-frame')
   assert.match(ui.html(),/草稿已保留/)
   await ui.click('collapse-video')
   await ui.fill('request-draft','用 B 作首帧，改为摇镜，时长 6 秒')
   await ui.click('preview-text')
   assert.match(ui.html(),/已保留原稿/)
   assert.deepEqual(stored(),{text:'缓慢推近',seconds:'4'})
   assert.ok([...data.values()].includes('用 B 作首帧，改为摇镜，时长 6 秒'))
   assert.equal(sent.length,0)
 }finally{ui.unmount()}
})
test('natural first frame cannot guess by order or select a pending or duplicate image',async t=>{
 const {mount,state,data,sent}=setup(t)
 for(const items of [[row],[selectedImage],[selectedImage,{...selectedImage,task_id:id(64),selected_event_id:id(65)}]]){
   state.items=items
   const ui=await mount(undefined,fixedImage)
   try{
     await ui.fill('request-draft',items.length>1?'用开门作首帧，推近':'用 B 作首帧，缓慢推近')
     await ui.click('preview-text')
     assert.match(ui.html(),items.length>1?/匹配到多张图片/:/没有匹配|暂无可用/)
     assert.doesNotMatch(ui.html(),/视频首帧草稿|采用到当前对象/)
     assert.equal([...data.keys()].some(k=>k.includes('.firstFrame.')),false)
   }finally{ui.unmount()}
 }
 assert.deepEqual(sent,[])
})
test('choosing one of several matching stills carries the local request to just that selection',async t=>{
 const {mount,state,data,sent}=setup(t)
 state.items=[selectedImage,{...selectedImage,task_id:id(64),selected_event_id:id(65)}]
 const ui=await mount(undefined,fixedImage)
 try{
  await ui.fill('request-draft','用开门作首帧，推近，时长 3 秒')
  await ui.click('preview-text')
  assert.match(ui.html(),/匹配到多张图片/)
  await ui.click('use-first-frame')
  const saved=[...data.entries()].filter(([key])=>key.includes('.firstFrame.'))
  assert.equal(saved.length,1)
  assert.deepEqual(JSON.parse(saved[0][1]),{text:'推近',seconds:'3'})
  assert.ok(saved[0][0].includes(selectedImage.selected_event_id))
  assert.deepEqual(sent,[])
 }finally{ui.unmount()}
})
test('adopted still to video uses a separate local draft for each event without sending any media',async t=>{
 const {mount,state,data,sent}=setup(t)
 state.items=[selectedImage]
 const first=await mount(undefined,fixedImage)
 await first.click('use-first-frame')
 await first.fill('video-request','缓慢推进')
 await first.fill('video-seconds','3.5')
 assert.match(first.html(),/无法报价。未提交，未扣费/)
 assert.doesNotMatch(first.html().split('<aside')[1],/<img|preview-text|review-select/)
 const drafts=()=>[...data.entries()].filter(([key])=>key.includes('.firstFrame.'))
 assert.equal(drafts().length,1)
 assert.deepEqual(JSON.parse(drafts()[0][1]),{text:'缓慢推进',seconds:'3.5'})
 first.unmount()
 state.items=[{...selectedImage,selected_event_id:id(81)}]
 const second=await mount(undefined,fixedImage)
 await second.click('use-first-frame')
 assert.doesNotMatch(second.html(),/草稿已保留/)
 await second.fill('video-seconds','0')
 assert.match(second.html(),/大于零/)
 await second.fill('video-request','镜头拉远')
 assert.equal(drafts().length,2)
 second.unmount()
 state.items=[selectedImage]
 const restored=await mount(undefined,fixedImage)
 await restored.click('use-first-frame')
 assert.match(restored.html(),/草稿已保留/)
 await restored.fill('video-seconds','6')
 assert.deepEqual(JSON.parse(drafts()[0][1]),{text:'缓慢推进',seconds:'6'})
 await restored.click('clear-video')
 assert.equal(drafts().length,1)
 assert.equal(JSON.parse(drafts()[0][1]).text,'镜头拉远')
 assert.equal(sent.length,0)
 restored.unmount()
})
test('first frame excludes pending, unbound and video items, and warns if persistence fails',async t=>{
 const {mount,state,sent}=setup(t,true)
 const pending=await mount(undefined,fixedImage)
 assert.doesNotMatch(pending.html(),/用作视频首帧/)
 pending.unmount()
 state.items=[selectedImage]
 for(const manifest of [imageFiles,[files[0],{...fixedImage[1],path:'video.mp4'}]]){
   const ui=await mount(undefined,manifest)
   assert.doesNotMatch(ui.html(),/用作视频首帧/)
   ui.unmount()
 }
 const ui=await mount(undefined,fixedImage)
 try{
   await ui.click('use-first-frame')
   await ui.fill('video-request','拉远')
   assert.match(ui.html(),/仅本页保留/)
   assert.doesNotMatch(ui.html(),/草稿已保留在当前标签页/)
   assert.equal(sent.length,0)
 }finally{ui.unmount()}
})

test('review a whole take from the last shot and restore the exact selected event',async t=>{
  const {mount,state,sent}=setup(t)
  const body=structuredClone(episodes)
  body[0].scenes[0].shots.unshift({key:'first',title:'起身'})
  for (const sh of body[0].scenes[0].shots) Object.assign(sh,{result_file_ids:[],versions:[]})
  const combined={...row,target_kind:'shot_range',target_key:'first',shot_keys:['first','s']}
  const selected={...combined,phase:'selected',selected_event_id:row.candidate_event_id,selection_event_id:id(90),
    selected_file:row.candidate_file,candidate_file:undefined,candidate_event_id:undefined}
  state.items=[combined]
  const panel=await mount(async id=>'blob:'+id,files,false,body)
  try{
    assert.match(panel.html(),/first–s 合拍/)
    assert.match(panel.html(),/选用合拍版/)
    state.items=[selected]
    await panel.click('review-select')
    assert.equal(sent[0]?.action,'select')
    assert.match(panel.html(),/恢复分镜选用/)
    state.items=[combined]
    await panel.click('restore-shots')
    assert.equal(sent[1]?.action,'restore_shots')
    assert.deepEqual(sent[1].submission,{kind:'restore',candidate_event_id:id(7),previous_selection_event_id:id(90)})
    assert.deepEqual(restoreDecision(JSON.stringify(sent[1]),project_id,revision_id),sent[1])
    assert.match(panel.html(),/已恢复分镜选用/)
    assert.match(panel.html(),/选用合拍版/)
  }finally{panel.unmount()}
})

test('same-range replacement binds the previous decision and the range progress counts shots once',async t=>{
  const {mount,state,sent,view}=setup(t)
  const body=structuredClone(episodes)
  body[0].scenes[0].shots.unshift({key:'first',title:'起身'})
  for (const sh of body[0].scenes[0].shots) Object.assign(sh,{result_file_ids:[],versions:[]})
  const combined={...row,target_kind:'shot_range',target_key:'first',shot_keys:['first','s']}
  const selected={...combined,task_id:id(92),phase:'selected',selected_event_id:id(93),selection_event_id:id(94),
    selected_file:row.candidate_file,candidate_file:undefined,candidate_event_id:undefined}
  state.items=[combined,selected]
  const panel=await mount(async id=>'blob:'+id,files,false,body)
  try{
    const board=view.module('platform/production-board.ts')
    const work=board.currentWork(body,state.items,files,revision_id)
    assert.equal(board.episodeProgress(body[0],undefined,work).selected,2)
    assert.equal(board.episodeProgress(body[1],undefined,work).selected,0)
    await panel.click('review-select')
    assert.equal(sent[0]?.submission.previous_selection_event_id,id(94))
    assert.deepEqual(restoreDecision(JSON.stringify(sent[0]),project_id,revision_id),sent[0])
  }finally{panel.unmount()}
})

test('shooting desk opens the whole take from its last shot and decides only after playback is ready',async t=>{
  const {view,state,sent}=setup(t)
  const combined={...row,target_kind:'shot_range',target_key:'first',shot_keys:['first','s']}
  const selected={...combined,phase:'selected',selected_event_id:row.candidate_event_id,selection_event_id:id(91),
    selected_file:row.candidate_file,candidate_file:undefined,candidate_event_id:undefined}
  state.items=[combined]
  const shots=['first','s','next'].map(key=>({key,title:key,reference_file_ids:[],result_file_ids:[],versions:[],selected_versions:[]}))
  const body={episodes:[{key:'e1',title:'第一集',scenes:[{key:'c',title:'室内',shots}]}],globals:[],deliverables:[],usages:[],continuity:[]}
  const project={project_id,revision_id,head_revision_id:revision_id,can_write:true,manifest:{category:'ai_short_drama',files,domain_documents:[{document_type:'project-content'}]}}
  const reader={project,content:{ai_short_drama:body},media:async id=>'blob:'+id}
  const open=(focus:string)=>view.mount('components/ProjectWorkbench.vue',{reader,page:'desk',focus,link:()=>'/projects'},'/projects',{routerView:true})
  const panel=await open('shot/e1/c/s')
  try{
    assert.match(panel.html(),/first–s 合拍/)
    assert.match(panel.html(),new RegExp('blob:'+id(3)))
    assert.doesNotMatch(panel.html(),/review-select/)
    await panel.mediaMetadata('playback-video',5)
    assert.equal(panel.html().match(/data-testid="shot-playback"/g)?.length,1)
    assert.match(panel.html(),/选用合拍版/)
    state.items=[selected]
    await panel.click('review-select')
    assert.equal(sent[0].action,'select')
    assert.equal(sent[0].submission.candidate_event_id,row.candidate_event_id)
    assert.match(panel.html(),/恢复分镜选用/)
    state.items=[combined]
    await panel.click('restore-shots')
    assert.equal(sent[1].submission.previous_selection_event_id,id(91))
    assert.match(panel.html(),/选用合拍版/)
  }finally{panel.unmount()}
  const next=await open('shot/e1/c/next')
  try{assert.doesNotMatch(next.html(),/合拍|playback-video/)}finally{next.unmount()}
})

test('combined previews require the exact scene, ordered members, input and output versions and revision',()=>{
  const {rangeVideos,rangeKey}=renderer().module('platform/shot-selection.ts')
  const shots=['first','s','third'].map(key=>({key}))
  const ep=[{key:'e1',scenes:['c','other'].map(key=>({key,shots}))}]
  const project={revision_id,manifest:{files}}
  const range={...row,target_kind:'shot_range',target_key:'first',shot_keys:['first','s']}
  const alternate={...range,generation:id(90),task_id:id(91)}
  const byShot=rangeVideos(ep,project,[range,alternate])
  assert.deepEqual([...byShot.keys()],['shot/e1/c/first','shot/e1/c/s'])
  assert.deepEqual(byShot.get('shot/e1/c/s').map(t=>t.key),[rangeKey(range),rangeKey(alternate)])
  assert.notEqual(rangeKey(range),rangeKey(alternate))
  for(const change of [{shot_keys:['first','third']},{production_revision_id:id(82)},{inputs_changed:true},
      {candidate_file:{...row.candidate_file,version_id:id(11)}},{timed_out:true},{input_files:[]}]){
    assert.equal(rangeVideos(ep,project,[{...range,...change}]).size,0)
  }
})
