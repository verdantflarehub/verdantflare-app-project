import test from 'node:test'
import assert from 'node:assert/strict'
import { dramaField, orderedDramaEdit, proposeText } from '../src/platform/drama-edit.ts'
import { orderedEdit } from '../src/platform/project-edit.ts'

test('only the addressed scene and episode may provide the edited text', () => {
  const episodes = ['one','two'].map(key => ({key, scenes:[{key:'pier',shots:[{key:'same',overview:key}]}]}))
  const target = {kind:'shot',episode:'two',scene:'pier',key:'same'}
  assert.equal(dramaField({episodes},target),'two')
  assert.throws(()=>dramaField({episodes}, {...target,scene:'missing'}))
  assert.throws(()=>dramaField({episodes: [...episodes,episodes[1]]},target))
  assert.throws(()=>orderedDramaEdit({...target, text:'x', path:'globals'}))
  const id = '00000000-0000-7000-8000-000000000001'
  const changes = {set_drama_text:{...target,text:'新台词'}}
  const request = {project_id:id,expected_revision_id:id,commit_id:id,changes}
  assert.deepEqual(orderedEdit(request), request)
  assert.throws(()=>orderedEdit({...request,changes:{...changes,set_metadata:{name:'别的名字'}}}))
})
test('preview preserves unrelated lines and rejects ambiguous edits', () => {
  assert.equal(proposeText('雪。\n小林：我走了。','把「我走了」改成「再见」'),'雪。\n小林：再见。')
  assert.equal(proposeText('原稿','追加：开船。'),'原稿\n开船。')
  assert.throws(()=>proposeText('回去，回去','把「回去」改为「停」'))
  assert.throws(()=>proposeText('原稿','把「不存在」改为「停」'))
})

import { createProjectEditor, editHash } from '../src/platform/project-edit.ts'
const projectID='01900000-0000-7000-8000-000000000001'
const rev='01900000-0000-7000-8000-000000000002'
const commit='01900000-0000-7000-8000-000000000003'
const change={set_drama_text:{kind:'material',key:'role',text:'叙述<&>段落'}}
function harness() {
 const responses=[], requests=[], data=new Map()
 const storage={getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}
 const identity={userId:'actor',organizationId:'org',contextRevision:1,appId:'project',stationId:'test',installationId:'installation'}
 const sdk={app:{request:async r=>{requests.push(r); const next=responses.shift();if(!next)throw Error('lost');return next}},
  context:{get:()=>identity,subscribe:()=>()=>{}},lifecycle:{subscribe:()=>()=>{}}}
 return {requests,responses,identity,open:()=>createProjectEditor(sdk,storage,projectID)}
}
test('lost receipt and explicit retry use one original request and commit ID',async()=>{
 const h=harness(), initial=h.open()
 await initial.begin(rev,change,commit)
 await assert.rejects(initial.submit())
 initial.dispose()
 const resumed=h.open()
 h.responses.push({status:404,data:{code:'NOT_FOUND'}})
 await assert.rejects(resumed.status(),{name:'EditNotReceived'})
 h.responses.push({status:200,data:{project_id:projectID,revision_id:commit,manifest:{project_id:projectID}}})
 assert.equal((await resumed.submit()).state,'committed')
 assert.deepEqual(h.requests[0],h.requests[2])
 assert.equal(h.requests[1].body.commit_id,commit)
 await resumed.clearTerminal()
 assert.equal(h.open().pending(),undefined)
})
test('changed identity, denied edit and revision conflict never continue a write',async()=>{
 const h=harness(), editor=h.open()
 await editor.begin(rev,change,commit)
 h.responses.push({status:403,data:{code:'PERMISSION_DENIED'}})
 await assert.rejects(editor.submit(),/没有保存权限/)
 assert.equal(h.requests.length,1)
 h.identity.contextRevision++
 await assert.rejects(editor.submit(),/会话已变化/)
 assert.equal(h.requests.length,1)
 const second=h.open()
 h.responses.push({status:409,data:{code:'REVISION_CONFLICT'}})
 await assert.rejects(second.submit(),/项目已更新/)
 assert.equal(second.state(),'conflict')
 assert.equal(h.requests.length,2)
})

test('obsolete draft plus confirmed missing receipt unblocks future changes without replaying the edit',async()=>{
 const h=harness(), editor=h.open()
 await editor.begin(rev,change,commit)
 h.responses.push({status:503,data:{code:'NOT_FOUND'}})
 await assert.rejects(editor.status(true))
 await assert.rejects(editor.clearTerminal())
 h.responses.push({status:404,data:{code:'NOT_FOUND'}})
 await assert.rejects(editor.status(true),{name:'EditNotReceived'})
 assert.equal(editor.state(),'conflict')
 await editor.clearTerminal()
 assert.equal(h.open().pending(),undefined)
 assert.ok(h.requests.every(x=>x.path.endsWith('/commit_status')))
})

test('look edits recover the original server receipt without a second write',async()=>{
  const h=harness(), editor=h.open()
  const change={set_drama_text:{kind:'state_mark',key:'lead',mark:'fringe',state:'young',text:'短发<&>'}}
  await editor.begin(rev,change,commit)
  await assert.rejects(editor.submit())
  editor.dispose()
  const resumed=h.open()
  const receipt={state:'committed',request_sha256:'58e9dbf6b1495780ef4a310c553635e048211b2272f12c4b290e83a1beca660e',result:{project_id:projectID,revision_id:commit,manifest:{project_id:projectID}}}
  h.responses.push({status:200,data:{...receipt,request_sha256:'0'.repeat(64)}})
  await assert.rejects(resumed.status(),/不匹配/)
  h.responses.push({status:200,data:receipt})
  assert.equal((await resumed.status()).state,'committed')
  assert.deepEqual(h.requests.map(r=>r.path.split('/').pop()),['edit','commit_status','commit_status'])
  assert.deepEqual(resumed.pending()?.request.changes,change)
  await resumed.clearTerminal()
})

test('a missing storyboard receipt can retry only the original document and commit',async()=>{
 const h=harness(),editor=h.open()
 const file={file_id:rev,role:'domain',path:'project-content.json',mime:'application/json',text:'{"order":["B","A"]}'}
 await editor.begin(rev,{upsert_files:[file]},commit)
 await assert.rejects(editor.submit())
 editor.dispose()
 const resumed=h.open()
 h.responses.push({status:404,data:{code:'NOT_FOUND'}})
 await assert.rejects(resumed.status(),{name:'EditNotReceived'})
 h.responses.push({status:200,data:{project_id:projectID,revision_id:commit,manifest:{project_id:projectID}}})
 await resumed.submit()
 assert.deepEqual(h.requests[0],h.requests[2])
})
