import test from 'node:test'
import assert from 'node:assert/strict'
import { previewChange, literalProposal, rewriteAvailable } from '../src/platform/drama-rewrite.ts'
const choice={target:{kind:'shot',episode:'one',scene:'room',key:'close'},original:'走吧'}
function fixture(){
 const records=new Map(),requests=[]
 const storage={getItem:k=>records.get(k)??null,setItem:(k,v)=>records.set(k,v)}
 const app={request:async ({body,path})=>{
   assert.equal(path,'/api/v1/project/drama_rewrite')
   requests.push(body)
   return {status:200,data:{project_id:body.project_id,revision_id:body.expected_revision_id,operation_id:body.operation_id,target:body.target,text:'出发。'}}
 }}
 const propose=(text='台词简洁一点',enabled=true)=>previewChange({app},storage,'here','project','base',choice,text,new AbortController().signal,enabled)
 return {app,records,requests,propose}
}
test('explicit literal edits do not invoke a model, ambiguity stays local',async()=>{
 const f=fixture()
 assert.equal(await f.propose('把「走吧」改成「出发」'),'出发')
 assert.equal(await f.propose('整段改为：快走。'),'快走。')
 await assert.rejects(f.propose('把「没找到」改为「出发」'))
 assert.equal(f.requests.length,0)
 assert.equal(literalProposal('原稿','改成更口语的说法'),undefined)
})
test('multiline and spaced substitutions are local even if the provider is enabled',async()=>{
 const f=fixture()
 assert.equal(await f.propose('请 把 “走吧” 改成 「出发」'),'出发')
 assert.equal(await f.propose('追加 ：好。'),'走吧\n好。')
 assert.equal(literalProposal('甲\n乙\n丙','将「甲\n乙」改成「一\n二」'),'一\n二\n丙')
 await assert.rejects(f.propose('把 「走吧” 改为 「出发」'),/引号/)
 await assert.rejects(f.propose('将 「没有」 改为 「出发」'),/唯一匹配/)
 assert.equal(f.requests.length,0)
})
test('pasted multiline dialogue preserves original line endings and rejects visually identical matches locally',async()=>{
 const f=fixture()
 const original='序\r\n甲\r\n乙\r\n尾\n'
 const instruction='把「甲\n乙」改为「新\n稿」'
 assert.equal(literalProposal(original,instruction),'序\r\n新\r\n稿\r\n尾\n')
 assert.equal(literalProposal(original,'追加：一\n二'),original+'\r\n一\r\n二')
 assert.equal(literalProposal('甲\r\n乙','把「甲」改为「新」'),'新\r\n乙')
 assert.equal(literalProposal('甲\r\n乙','把「乙」改为「新」'),'甲\r\n新')
 for(const enabled of [false,true]){
  await assert.rejects(previewChange({app:f.app},undefined,'here','project','base',
    {...choice,original:'甲\n乙\r\n甲\r\n乙'},instruction,new AbortController().signal,enabled),/唯一匹配/)
 }
 assert.equal(f.requests.length,0)
})
test('host access failures never downgrade to offline editing',async()=>{
 for(const response of [{status:410},{status:503,data:{code:'SESSION_REVOKED'}},{status:200,data:{code:'DASHBOARD_DENIED'}},undefined]){
  const f=fixture()
  f.app.request=async()=>{ if(!response)throw {code:'CONTEXT_CHANGED'};return response }
  await assert.rejects(rewriteAvailable({app:f.app},'p','r',new AbortController().signal),{name:'ProjectAccessChanged'})
  await assert.rejects(f.propose(),{name:'ProjectAccessChanged'})
 }
})
test('free-form rewrite binds one revision and does not resubmit a preview',async()=>{
 const f=fixture()
 assert.equal(await f.propose(),'出发。')
 assert.equal(await f.propose(),'出发。')
 assert.equal(f.requests.length,1)
 assert.deepEqual(f.requests[0].target,choice.target)
 assert.ok(!JSON.stringify(f.requests[0]).includes('走吧'))
})
test('lost response resumes original operation, wrong target never rendered',async()=>{
 const f=fixture(),send=f.app.request
 f.app.request=async req=>{await send(req);throw Error('lost')}
 await assert.rejects(f.propose())
 f.app.request=async req=>{const res=await send(req);res.data.target={...res.data.target,episode:'two'};return res}
 await assert.rejects(f.propose(),/不匹配/)
 assert.equal(f.requests[1].operation_id,f.requests[0].operation_id)
})
test('missing service and permission changes retain the request without saving',async()=>{
 const f=fixture()
 f.app.request=async()=>({status:409,data:{code:'CONTENT_NOT_READY'}})
 await assert.rejects(f.propose(),/未配置/)
 f.app.request=async()=>({status:403,data:{}})
 await assert.rejects(f.propose(),/编辑权/)
 assert.equal(JSON.parse(f.records.get('here')).instruction,'台词简洁一点')
})

test('disabled endpoint never receives instructions and literal changes stay local',async()=>{
 const f=fixture()
 await assert.rejects(f.propose('改得更克制一些',false),/未接入/)
 assert.equal(await f.propose('追加：好。',false),'走吧\n好。')
 assert.equal(await f.propose('把「走吧」改为「快走」',false),'快走')
 assert.equal(f.requests.length,0)
 assert.equal(f.records.size,0)
})
test('availability sends only project and revision and fails closed on stale, missing or aborted replies',async()=>{
 const control=new AbortController()
 const sdk={app:{request:async ({path,body})=>{
  assert.equal(path,'/api/v1/project/drama_rewrite_available')
  assert.deepEqual(body,{project_id:'p',revision_id:'r'})
  return {status:200,data:{...body,available:true}}
 }}}
 const check=()=>rewriteAvailable(sdk,'p','r',control.signal)
 assert.equal(await check(),true)
 control.abort()
 assert.equal(await check(),false)
 for (const data of [{available:true,project_id:'p',revision_id:'other'},{available:1,project_id:'p',revision_id:'r'},null]){
  assert.equal(await rewriteAvailable({app:{request:async()=>({status:200,data})}},'p','r',new AbortController().signal),false)
 }
})
