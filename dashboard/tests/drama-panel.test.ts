import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'

const project_id = '01900000-0000-7000-8000-000000000001'
const revision_id = '01900000-0000-7000-8000-000000000002'
function storage() {
  const data = new Map<string, string>()
  return { getItem: (key:string) => data.get(key) ?? null, setItem: (key:string,value:string) => data.set(key,value), removeItem: (key:string) => data.delete(key) }
}

async function setup(t: test.TestContext, blocked=false, status=200, handle?:(path:string)=>unknown) {
  const requests: unknown[] = []
  let available = false
  let delay: Promise<number>|undefined
  const view = renderer({ read: async (name,args) => {
    assert.equal(name,'project.open')
    requests.push({name,args})
    return handle?.('/api/v1/project/open')
  }, request: async args => {
    requests.push(args)
    const override=handle?.((args as {path:string}).path)
    if (override) return override
    if ((args as {path:string}).path==='/api/v1/project/edit') return {status:403,data:{code:'PERMISSION_DENIED'}}
    return {status:delay ? await delay : status,data:{project_id,revision_id,available}}
  } })
  if (!('document' in globalThis)) {
    Object.defineProperty(globalThis,'document',{configurable:true,value:{ activeElement:null }})
    t.after(() => { Reflect.deleteProperty(globalThis,'document') })
  }
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'window')
  const browser = blocked ? { get sessionStorage() { throw Error('denied') }, get localStorage() { throw Error('denied') } } : {localStorage:storage(),sessionStorage:storage()}
  Object.defineProperty(globalThis,'window',{configurable:true,value:browser})
  t.after(() => {
    if (previous) Object.defineProperty(globalThis,'window',previous)
    else Reflect.deleteProperty(globalThis,'window')
  })
  const mount = async (key='one', multiple=false, pending=false) => {
    const panel = await view.mount('components/drama/DramaEditPanel.vue',{
      reader:{project:{project_id,revision_id,manifest:{name:'项目样例'}}},shotDetail:false,
      choices:(multiple?[key,'two']:[key]).map(key=>({target:{kind:'material',key},label:'小传',original:'启程'})),
    })
    await panel.click('toggle-text')
    if(multiple) await panel.fill('edit-object','0')
    if (!pending && status!==403 && status!==401 && status!==409) assert.match(panel.html(),/智能改稿未接入/)
    return panel
  }
  const check = (count:number) => assert.deepEqual(requests,Array(count).fill({method:'POST',path:'/api/v1/project/drama_rewrite_available',body:{project_id,revision_id}}))
  return {mount,check,requests,restoreService:()=>{ available=true },view,waitFor:(answer:Promise<number>)=>{delay=answer}}
}

test('returning to a draft rechecks access, blocks saving while pending and ignores a late grant',async t=>{
  const {mount,check,view,waitFor,restoreService}=await setup(t)
  const panel=await mount()
  try{
    await panel.fill('request-draft','追加：留在本页')
    await panel.click('preview-text')
    view.lifecycle('hidden')
    await panel.click('adopt-text')
    check(1)
    let respond!:(n:number)=>void
    waitFor(new Promise(resolve=>{respond=resolve}))
    view.lifecycle('active')
    await panel.click('adopt-text')
    assert.match(panel.html(),/正在核对编辑权限/)
    check(2)
    view.lifecycle('hidden')
    waitFor(Promise.resolve(403))
    view.lifecycle('active')
    await panel.settle()
    assert.match(panel.html(),/重新打开项目/)
    restoreService()
    respond(200)
    await panel.settle()
    assert.doesNotMatch(panel.html(),/留在本页|MCP 对话|采用到当前对象|已配置的文本服务/)
    check(3)
  }finally{panel.unmount()}
})

test('resuming after a revision change keeps the original draft local',async t=>{
  const {mount,check,view,waitFor}=await setup(t)
  const panel=await mount()
  try{
    await panel.fill('request-draft','追加：原稿意见')
    view.lifecycle('hidden')
    waitFor(Promise.resolve(409))
    view.lifecycle('active')
    await panel.settle()
    assert.match(panel.html(),/读取最新项目/)
    assert.doesNotMatch(panel.html(),/MCP 对话|采用到当前对象/)
    check(2)
  }finally{panel.unmount()}
})

test('offline panel keeps both drafts per object and does not forward text or write on preview', async t => {
  const {mount,check} = await setup(t)
  const panel = await mount()
  assert.match(panel.html(),/autocomplete="off" spellcheck="false" data-testid="request-draft"/)
  await panel.fill('request-draft','精简这句')
  await panel.click('preview-text')
  assert.match(panel.html(),/可直接编辑正文/)
  assert.doesNotMatch(panel.html(),/采用到当前对象/)
  await panel.fill('request-draft','把「启程」改为「出发」')
  await panel.click('preview-text')
  assert.match(panel.html(),/出发/)
  await panel.click('reject-text')
  assert.doesNotMatch(panel.html(),/采用到当前对象/)
  await panel.click('direct-text')
  await panel.fill('manual-draft','天明出发')
  await panel.click('preview-text')
  assert.match(panel.html(),/天明出发/)
  await panel.click('toggle-text')
  await panel.click('toggle-text')
  assert.match(panel.html(),/天明出发/)
  panel.unmount()
  const other = await mount('two')
  await other.click('preview-text')
  assert.doesNotMatch(other.html(),/采用到当前对象|天明出发/)
  other.unmount()
  const restored = await mount()
  await restored.click('preview-text')
  assert.match(restored.html(),/出发/)
  await restored.click('direct-text')
  await restored.click('preview-text')
  assert.match(restored.html(),/天明出发/)
  restored.unmount()
  check(4)
})

test('restoring a service does not send a local draft or a direct preview',async t=>{
  const {mount,check,restoreService}=await setup(t)
  const panel=await mount()
  await panel.fill('request-draft','精简这句')
  await panel.click('preview-text')
  assert.match(panel.html(),/未接入/)
  await panel.click('toggle-text')
  restoreService()
  await panel.click('toggle-text')
  assert.match(panel.html(),/已配置的文本服务/)
  check(2)
  await panel.click('direct-text')
  await panel.fill('manual-draft','天明启程')
  await panel.click('preview-text')
  assert.match(panel.html(),/天明启程/)
  await panel.click('request-text')
  await panel.fill('request-draft','追加：走吧')
  await panel.click('preview-text')
  assert.match(panel.html(),/走吧/)
  check(2)
  panel.unmount()
})

test('denied browser storage still allows local preview and prevents an unrecoverable save', async t => {
  const {mount,check} = await setup(t,true)
  const panel = await mount()
  await panel.fill('request-draft','追加：天亮了')
  await panel.click('preview-text')
  assert.match(panel.html(),/天亮了/)
  assert.match(panel.html(),/无法确认上次保存/)
  await panel.click('adopt-text')
  check(1)
  panel.unmount()
})

test('only explicit adoption submits the selected field, and a revoked editor gets no success state',async t=>{
  const {mount,requests,check} = await setup(t)
  const panel = await mount()
  await panel.click('direct-text')
  await panel.fill('manual-draft','明天再走')
  await panel.click('preview-text')
  check(1)
  await panel.click('adopt-text')
  assert.equal(requests.length,2)
  const submitted = requests[1] as {method:string;path:string;body:Record<string,unknown>}
  assert.equal(submitted.method,'POST')
  assert.equal(submitted.path,'/api/v1/project/edit')
  assert.deepEqual(submitted.body,{
    project_id,expected_revision_id:revision_id,commit_id:submitted.body.commit_id,
    changes:{set_drama_text:{kind:'material',key:'one',text:'明天再走'}}
  })
  assert.match(panel.html(),/没有保存权限/)
  assert.doesNotMatch(panel.html(),/已保存|重试原保存|MCP 对话/)
  panel.unmount()
})

test('session expiry on resume closes an offline preview',async t=>{
  const {mount,check,waitFor,view}=await setup(t)
  const panel=await mount()
  try{
    await panel.fill('request-draft','追加：仅本地预览')
    await panel.click('preview-text')
    view.lifecycle('hidden')
    waitFor(Promise.resolve(410))
    view.lifecycle('active')
    await panel.settle()
    assert.match(panel.html(),/重新打开项目/)
    assert.doesNotMatch(panel.html(),/仅本地预览|采用到当前对象|智能改稿未接入/)
    check(2)
  }finally{panel.unmount()}
})

for (const stage of ['edit','open']) test('host denial during '+stage+' keeps only the original save pending',async t=>{
  const {mount,requests}=await setup(t,false,200,path=>{
    if(path.endsWith('/'+stage)) throw {code:'DASHBOARD_DENIED'}
    if(path.endsWith('/edit'))return {status:200,data:{project_id,revision_id:'01900000-0000-7000-8000-000000000003',manifest:{project_id}}}
  })
  const panel=await mount()
  try{
    await panel.fill('request-draft','追加：草稿')
    await panel.click('preview-text')
    await panel.click('adopt-text')
    assert.match(panel.html(),stage==='edit'?/没有保存权限/:/恢复访问后请查看原提交/)
    assert.doesNotMatch(panel.html(),/已保存|采用到当前对象|MCP 对话/)
    assert.equal(requests.length,stage==='edit'?2:3)
  }finally{panel.unmount()}
  const restored=await mount('one',false,true)
  try{
    assert.match(restored.html(),/查看保存状态/)
    assert.equal(requests.length,stage==='edit'?3:4)
  }finally{restored.unmount()}
})

test('blocked storage keeps drafts separate when switching paragraphs on the same page',async t=>{
  const {mount,check}=await setup(t,true)
  const panel=await mount('one',true)
  await panel.fill('request-draft','追加：第一段')
  await panel.fill('edit-object','1')
  await panel.fill('request-draft','追加：第二段')
  await panel.click('preview-text')
  assert.match(panel.html(),/第二段/)
  assert.doesNotMatch(panel.html(),/第一段/)
  await panel.fill('edit-object','0')
  await panel.click('preview-text')
  assert.match(panel.html(),/第一段/)
  assert.doesNotMatch(panel.html(),/第二段/)
  panel.unmount()
  check(1)
})

test('an explicit access denial closes the panel while missing configuration preserves local work',async t=>{
  for(const status of [401,403,404,503]){
    await t.test(String(status),async child=>{
      const {mount,check}=await setup(child,false,status)
      const panel=await mount()
      if(status===401 || status===403){
        assert.match(panel.html(),/重新打开项目/)
        assert.doesNotMatch(panel.html(),/MCP 对话|未接入|直接编辑/)
      }else{
        await panel.fill('request-draft','精简这句')
        await panel.click('preview-text')
        assert.match(panel.html(),/可直接编辑正文/)
        await panel.fill('request-draft','追加：继续前进')
        await panel.click('preview-text')
        assert.match(panel.html(),/继续前进/)
      }
      check(1)
      panel.unmount()
    })
  }
})

test('a changed project does not appear as an unavailable model or allow a new edit',async t=>{
 const {mount,check}=await setup(t,false,409)
 const panel=await mount()
 assert.match(panel.html(),/读取最新项目/)
 assert.doesNotMatch(panel.html(),/MCP 对话|未接入|采用到当前对象/)
 check(1)
 panel.unmount()
})
