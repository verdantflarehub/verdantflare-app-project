import test from 'node:test'
import assert from 'node:assert/strict'
import { renderer } from './vue-render.ts'
import { catalogProposal, catalogEditable, recheckCatalog } from '../src/platform/drama-catalog.ts'

const id = (n:number) => '01900000-0000-7000-8000-' + String(n).padStart(12,'0')
const card = {project_id:id(1), head_revision_id:id(2), category:'ai_short_drama', name:'潮声', can_write:true, can_delete:true, lifecycle_version:0}
const rename = '请帮我把《潮声》改名为《归潮》。'

test('only exact active drama titles can be proposed, with distinct edit and delete rights',()=>{
 const reader = {...card,can_write:false,can_delete:false}, editor = {...card,can_delete:false}
 assert.equal(catalogEditable([reader,{...card,category:'music'}]),false)
 assert.equal(catalogProposal(rename,[editor]).next,'归潮')
 assert.throws(()=>catalogProposal(rename,[reader]),/权限/)
 assert.throws(()=>catalogProposal('删除《潮声》',[editor]),/所有者/)
 assert.throws(()=>catalogProposal('删除《潮声》',[card,{...reader,project_id:id(3)}]),/同名/)
 assert.throws(()=>catalogProposal('创建项目《归潮》',[card]),/项目管理/)
 assert.throws(()=>catalogProposal('删除《潮声》和《归潮》',[card]),/完整片名/)
 assert.throws(()=>catalogProposal('删除《潮》',[card]),/没有/)
 const op = catalogProposal('删除短剧《潮声》',[card])
 for(const change of [{project_id:id(4)},{head_revision_id:id(5)},{lifecycle_version:2},{can_delete:false},{category:'music'}])
   assert.throws(()=>recheckCatalog(op,[{...card,...change}]))
})

function setup(t:test.TestContext) {
 const data=new Map<string,string>()
 const localStorage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
 for(const [name,value] of Object.entries({window:{localStorage,sessionStorage:localStorage},localStorage,sessionStorage:localStorage,document:{activeElement:null,addEventListener(){},removeEventListener(){}}})){
  const prev=Object.getOwnPropertyDescriptor(globalThis,name)
  Object.defineProperty(globalThis,name,{configurable:true,value})
  t.after(()=>{if(prev)Object.defineProperty(globalThis,name,prev);else Reflect.deleteProperty(globalThis,name)})
 }
 return data
}

test('catalog confirmation uses all pages and cancels a stale or ambiguous delete before dispatch',async t=>{
 setup(t)
 let removed=0
 const view=renderer({read:async (name,args)=>{
   assert.equal(name,'project.list')
   return args.cursor ? {items:[{...card,project_id:id(3)}]} : {items:[card],next_cursor:id(1)}
 }})
 const ui=await view.mount('components/drama/DramaCatalogChat.vue',{items:[card],visible:[card],ready:true,remove:async()=>{removed++}})
 t.after(ui.unmount)
 await ui.click('catalog-chat')
 await ui.fill('catalog-input','删除《潮声》')
 await ui.click('catalog-preview')
 assert.match(ui.html(),/确认删除/)
 await ui.click('cancel-operation')
 assert.equal(removed,0)
 await ui.click('catalog-preview')
 await ui.click('confirm-operation')
 assert.match(ui.html(),/有同名短剧/)
 assert.equal(removed,0)
})

test('catalog name preview is local and only confirmation writes the one selected title and reads back its revision',async t=>{
 const data=setup(t)
 const calls:string[]=[]
 const view=renderer({
   read:async (name,args)=>{
    calls.push(name)
    if(name==='project.list')return {items:[card]}
    assert.deepEqual(args,{project_id:id(1),revision_id:id(4)})
    return {project_id:id(1),revision_id:id(4),parent_revision_id:id(2),manifest:{category:'ai_short_drama',name:'归潮'}}
   },
   request:async raw=>{
    const {path,body}=raw as {path:string,body:Record<string,unknown>}
    calls.push(path)
    assert.deepEqual(body.changes,{set_metadata:{name:'归潮'}})
    assert.equal(body.expected_revision_id,id(2))
    return {status:200,data:{project_id:id(1),revision_id:id(4),manifest:{project_id:id(1)}}}
   }
 })
 const ui=await view.mount('components/drama/DramaCatalogChat.vue',{items:[card],visible:[card],ready:true,remove:async()=>assert.fail('unexpected delete')})
 t.after(ui.unmount)
 await ui.click('catalog-chat')
 await ui.fill('catalog-input',rename)
 await ui.click('catalog-preview')
 assert.match(ui.html(),/《潮声》改名为《归潮》/)
 assert.deepEqual(calls,[])
 await ui.click('confirm-operation')
 assert.deepEqual(calls,['project.list','/api/v1/project/edit','project.open'])
 assert.match(ui.html(),/片名已改为/)
 assert.equal(data.size,1)
})

for (const entry of ['/projects','/projects?category=character']) test('work directory excludes archives on ' + entry,async t=>{
 setup(t)
 const archive={...card,project_id:id(8),category:'character',name:'人物旧档'}
 const calls:unknown[]=[]
 const view=renderer({read:async(name,args)=>{
   calls.push({name,args})
   return {creation_groups:[],can_create_personal:true,items:[card,archive,{...archive,project_id:id(9),category:'music-mv',name:'旧音乐工程'}]}
 }})
 const ui=await view.mount('pages/ProjectBrowser.vue',{},entry,{routerView:true})
 try {
  assert.deepEqual(calls,[{name:'project.list',args:{limit:100,deleted:false,include_creation_groups:true}}])
  assert.doesNotMatch(ui.html(),/全部项目/)
  assert.match(ui.html(),/＋ 新建项目/)
  assert.doesNotMatch(ui.html(),/人物旧档|历史角色档案/)
  assert.match(ui.html(),/共 1 个项目/)
  assert.doesNotMatch(ui.html(),/旧音乐工程/)
  await ui.navigate('/ai_short_drama?scope=type-music-mv')
  assert.match(ui.html(),/旧音乐工程/)
  assert.ok(ui.html().includes(id(9)))
  assert.doesNotMatch(ui.html(),/人物旧档|角色设计<\/h1>/)
  assert.doesNotMatch(ui.html(),/catalog-chat|MCP 对话/)
 } finally {ui.unmount()}
})
test('actual drama catalog opens MCP only on editable active lists and shares the existing deletion receipt',async t=>{
 const data=setup(t)
 let deleted=false
 const calls:string[]=[]
 const view=renderer({
  read:async(name,args)=>{
   assert.equal(name,'project.list')
   return {items:deleted?[]:[card]}
  },
  request:async raw=>{
   const {path,body}=raw as {path:string,body:Record<string,unknown>}
   calls.push(path)
   assert.equal(body.project_id,id(1))
   assert.equal(body.expected_revision_id,id(2))
   assert.equal(body.expected_lifecycle_version,0)
   deleted=true
   return {status:200,data:{project_id:id(1),change_id:body.change_id,state:'completed',deleted:true,lifecycle_version:1,head_revision_id:id(2)}}
  }
 })
 const ui=await view.mount('pages/ProjectBrowser.vue',{},'/ai_short_drama',{routerView:true})
 t.after(ui.unmount)
 assert.doesNotMatch(ui.html(),/＋ 新建项目/)
 await ui.click('catalog-chat')
 await ui.fill('catalog-input','删除《潮声》')
 await ui.click('catalog-preview')
 assert.deepEqual(calls,[])
 await ui.click('confirm-operation')
 assert.deepEqual(calls,['/api/v1/project/delete'])
 assert.equal([...data.keys()].some(key=>key.startsWith('project.lifecycle.')),false)
 assert.match(ui.html(),/已删除《潮声》/)
})

test('read-only and deleted catalogs have no MCP trigger, including legacy short drama links', async t=>{
 setup(t)
 for(const [url,row] of [['/ai_short_drama',{...card,can_write:false,can_delete:false}],['/ai_short_drama?deleted=true',card],['/projects?category=ai_short_drama&deleted=true',card]] as const){
   const view=renderer({read:async()=>({items:[row]})})
   const ui=await view.mount('pages/ProjectBrowser.vue',{},url,{routerView:true})
   assert.doesNotMatch(ui.html(),/data-testid="catalog-chat"|＋ 新建项目/)
   if(url.includes('deleted')) assert.match(ui.html(),/恢复项目/)
   ui.unmount()
 }
})

test('switching away while the fresh directory is being checked never dispatches a deletion',async t=>{
 setup(t)
 let release!:(value:unknown)=>void
 const pending=new Promise(resolve=>{release=resolve})
 let writes=0
 const view=renderer({read:async()=>pending})
 const ui=await view.mount('components/drama/DramaCatalogChat.vue',{items:[card],visible:[card],ready:true,remove:async()=>{writes++}})
 await ui.click('catalog-chat')
 await ui.fill('catalog-input','删除《潮声》')
 await ui.click('catalog-preview')
 await ui.click('confirm-operation')
 ui.unmount()
 release({items:[card]})
 await ui.settle()
 assert.equal(writes,0)
})

test('lost read access after rename closes the dialog without discarding its receipt',async t=>{
 const data=setup(t)
 const view=renderer({
   read:async(name)=>{
    if(name==='project.list')return {items:[card]}
    throw {status:403}
   },
   request:async()=>({status:200,data:{project_id:id(1),revision_id:id(4),manifest:{project_id:id(1)}}})
 })
 const ui=await view.mount('components/drama/DramaCatalogChat.vue',{items:[card],visible:[card],ready:true,remove:async()=>assert.fail('unexpected delete')})
 t.after(ui.unmount)
 await ui.click('catalog-chat')
 await ui.fill('catalog-input',rename)
 await ui.click('catalog-preview')
 await ui.click('confirm-operation')
 assert.match(ui.html(),/已无编辑权限/)
 assert.doesNotMatch(ui.html(),/片名已改为|查询原请求|catalog-input|归潮/)
 assert.equal(data.size,1)
})
test('different revision returned after a rename never confirms a success or erases recovery',async t=>{
 const data=setup(t)
 const view=renderer({
  read:async(name)=>name==='project.list'?{items:[card]}:{project_id:id(1),revision_id:id(4),parent_revision_id:id(8),manifest:{category:'ai_short_drama',name:'归潮'}},
  request:async()=>({status:200,data:{project_id:id(1),revision_id:id(4),manifest:{project_id:id(1)}}})
 })
 const ui=await view.mount('components/drama/DramaCatalogChat.vue',{items:[card],visible:[card],ready:true,remove:async()=>assert.fail('unexpected delete')})
 t.after(ui.unmount)
 await ui.click('catalog-chat')
 await ui.fill('catalog-input',rename)
 await ui.click('catalog-preview')
 await ui.click('confirm-operation')
 assert.match(ui.html(),/查询原请求/)
 assert.doesNotMatch(ui.html(),/片名已改为/)
 assert.equal(data.size,1)
})

test('an interrupted rename is checked in place against the original commit without reissuing the edit',async t=>{
 const data=setup(t)
 const requests:string[]=[]
 let original=''
 const view=renderer({
  read:async(name)=>name==='project.list'?{items:[card]}:{project_id:id(1),revision_id:id(4),parent_revision_id:id(2),manifest:{category:'ai_short_drama',name:'归潮'}},
  request:async raw=>{
   const {path,body}=raw as {path:string,body:Record<string,string>}
   requests.push(path)
   if(path.endsWith('/edit')) {
    original=body.commit_id
    throw Error('connection lost')
   }
   assert.deepEqual(body,{project_id:id(1),commit_id:original})
   const saved=JSON.parse([...data.values()][0])
   return {status:200,data:{state:'committed',request_sha256:saved.requestHash,result:{project_id:id(1),revision_id:id(4),manifest:{project_id:id(1)}}}}
  }
 })
 const ui=await view.mount('components/drama/DramaCatalogChat.vue',{items:[card],visible:[card],ready:true,remove:async()=>assert.fail('unexpected delete')})
 t.after(ui.unmount)
 await ui.click('catalog-chat')
 await ui.fill('catalog-input',rename)
 await ui.click('catalog-preview')
 await ui.click('confirm-operation')
 assert.match(ui.html(),/查询原请求/)
 await ui.click('catalog-status')
 assert.deepEqual(requests,['/api/v1/project/edit','/api/v1/project/commit_status'])
 assert.match(ui.html(),/片名已改为/)
})

test('a same-title card uses that card’s project and revision even when another tab leaves a new receipt',async t=>{
 const data=setup(t)
 const other={...card,project_id:id(5),head_revision_id:id(6)}
 const received:unknown[]=[]
 const view=renderer({
  read:async()=>({items:[card,other]}),
  request:async raw=>{
    const {body}=raw as {body:Record<string,unknown>}
    received.push(body)
    const key=[...data.keys()].find(k=>k.startsWith('project.lifecycle.'))!
    data.set(key,JSON.stringify({name:card.name,action:'delete',request:{project_id:id(1),expected_revision_id:id(2),expected_lifecycle_version:0,change_id:id(10)}}))
    return {status:200,data:{project_id:id(5),change_id:body.change_id,state:'completed',deleted:true,lifecycle_version:1,head_revision_id:id(6)}}
  }
 })
 const ui=await view.mount('pages/ProjectBrowser.vue',{},'/ai_short_drama',{routerView:true})

 await ui.click('delete-card-1')
 assert.equal(received.length,0)
 await ui.click('confirm-lifecycle')
 assert.equal(received.length,1)
 assert.equal((received[0] as {project_id:string}).project_id,id(5))
 assert.equal((received[0] as {expected_revision_id:string}).expected_revision_id,id(6))
 const key=[...data.keys()].find(k=>k.startsWith('project.lifecycle.'))!
 assert.equal(JSON.parse(data.get(key)!).request.change_id,id(10))
 await ui.click('delete-card-1')
 assert.match(ui.html(),/本次选择未提交/)
 ui.unmount()
 assert.equal(received.length,1)
})

test('resuming a catalog with uncertain access never shows previously editable projects',async t=>{
 setup(t)
 let calls=0
 let finish!:(page:unknown)=>void
 const view=renderer({read:async name=>{
  assert.equal(name,'project.list')
  calls++
  if(calls===1)return {items:[card]}
  if(calls===2)return new Promise(resolve=>{finish=resolve})
  throw Error('目录连接中断')
 }})
 const ui=await view.mount('pages/ProjectBrowser.vue',{},'/ai_short_drama',{routerView:true})
 try {
 assert.match(ui.html(),/潮声/)
 view.lifecycle('hidden')
 view.lifecycle('active')
 await ui.settle()
 assert.doesNotMatch(ui.html(),/潮声|catalog-chat|重命名/)
 finish({items:[{...card,can_write:false,can_delete:false}]})
 await ui.settle()
 assert.match(ui.html(),/潮声/)
 assert.doesNotMatch(ui.html(),/catalog-chat|重命名/)
 view.lifecycle('hidden')
 view.lifecycle('active')
 await ui.settle()
 assert.match(ui.html(),/目录连接中断/)
 assert.doesNotMatch(ui.html(),/潮声|catalog-chat|重命名/)
 } finally {ui.unmount()}
})

test('return from a denied project checks the directory again, preserving only the search',async t=>{
 setup(t)
 let lists=0
 const view=renderer({read:async name=>{
  if(name==='project.list')return {items:++lists===1?[card]:[]}
  throw new (view.module('platform/client.ts').MCPRequestError)('denied',403)
 }})
 const ui=await view.mount('pages/ProjectBrowser.vue',{},'/ai_short_drama?q=潮',{routerView:true})
 try {
 assert.match(ui.html(),/潮声/)
 await ui.navigate('/ai_short_drama/'+id(1)+'/overview')
 assert.match(ui.html(),/没有读取此内容的权限/)
 await ui.navigate('/ai_short_drama?q=潮')
 assert.equal(lists,2)
 assert.match(ui.html(),/没有匹配的项目/)
 assert.doesNotMatch(ui.html(),/潮声|catalog-chat|重命名/)
 } finally {ui.unmount()}
})

test('late catalog pages and hidden navigation cannot reinstate an old grant',async t=>{
 setup(t)
 let calls=0
 let finish!:(page:unknown)=>void
 const view=renderer({read:async (name,args)=>{
  assert.equal(name,'project.list')
  calls++
  if(calls===1)return {items:[card],next_cursor:id(3)}
  if(calls===2){
   assert.equal(args.cursor,id(3))
   return new Promise(resolve=>{finish=resolve})
  }
  return {items:[]}
 }})
 const ui=await view.mount('pages/ProjectBrowser.vue',{},'/ai_short_drama',{routerView:true})
 try {
 assert.equal(calls,2)
 view.lifecycle('hidden')
 await ui.navigate('/projects')
 assert.equal(calls,2)
 view.lifecycle('active')
 await ui.settle()
 assert.equal(calls,3)
 finish({items:[{...card,project_id:id(4),name:'远山'}]})
 await ui.settle()
 assert.doesNotMatch(ui.html(),/潮声|远山|catalog-chat|重命名/)
 assert.match(ui.html(),/暂无影视剧制作项目/)
 await ui.navigate('/projects?sort=name&q=潮')
 assert.equal(calls,3)
 } finally {ui.unmount()}
})

test('cover reads can only reduce catalog rights, and a denied card does not hide other works',async t=>{
 setup(t)
 const prior=Object.getOwnPropertyDescriptor(globalThis,'IntersectionObserver')
 Object.defineProperty(globalThis,'IntersectionObserver',{configurable:true,value:class {
  constructor(private callback: (entries:unknown[])=>void){}
  observe(target:unknown){this.callback([{target,isIntersecting:true,intersectionRect:{width:200,height:100}}])}
  unobserve(){}
  disconnect(){}
 }})
 t.after(()=>{if(prior)Object.defineProperty(globalThis,'IntersectionObserver',prior);else Reflect.deleteProperty(globalThis,'IntersectionObserver')})
 const cards=[{...card},{...card,project_id:id(3),name:'远山'},{...card,project_id:id(4),name:'雨后',can_write:false,can_delete:false}]
 const view=renderer({read:async(name,args)=>{
  if(name==='project.list')return {items:cards}
  assert.equal(name,'project.open')
  const item=cards.find(row=>row.project_id===args.project_id)!
  if(item.project_id===id(3))throw new (view.module('platform/client.ts').MCPRequestError)('denied',403)
  const grant=item.project_id===id(4)
  return {project_id:item.project_id,revision_id:item.head_revision_id,can_delete:grant,can_write:grant,
    manifest:{category:item.category,name:item.name,files:[],domain_documents:[]}}
 }})
 const ui=await view.mount('pages/ProjectBrowser.vue',{},'/ai_short_drama',{routerView:true})
 try {
 assert.match(ui.html(),/潮声/)
 assert.match(ui.html(),/雨后/)
 assert.doesNotMatch(ui.html(),/远山|catalog-chat|重命名|class="card-menu"/)
 } finally {ui.unmount()}
})

test('drama breadcrumb returns to the filtered catalog from the film shortcut and MV has two distinct destinations',async t=>{
 setup(t)
 const list='/ai_short_drama?q=潮&sort=name&shown=24'
 const project={...card,revision_id:id(2),manifest:{...card,files:[],domain_documents:[]}}
 const view=renderer({read:async name=>{
   if(name==='project.list')return {items:[card,{...card,category:'creative_video',project_id:id(3),name:'月影'}]}
   if(name==='project.open')return project
   throw Error('unexpected read')
 }})
 const reader=view.module('platform/project-reader.ts').ProjectReader
 reader.prototype.load=async function(){
   this.project=project
   this.content={ai_short_drama:{globals:[],episodes:[],continuity:[],deliverables:[],usages:[]}}
 }
 const ui=await view.mount('pages/ProjectBrowser.vue',{},list,{routerView:true})
 try {
  assert.ok(ui.html().includes('/ai_short_drama/'+id(1)+'/panorama'))
  await ui.navigate('/ai_short_drama/'+id(1)+'/desk')
  assert.ok(ui.html().replaceAll('&amp;','&').includes('href="'+list+'"'))
  await ui.navigate('/projects?category=video')
  const links=ui.html().match(/<a [^>]*href="[^"]+"[^>]*>/g)??[]
  for(const tab of ['desk','overview']){
    assert.ok(links.some(link=>link.includes('project='+id(3))&&link.includes('tab='+tab)))
  }
 } finally {ui.unmount()}
})
