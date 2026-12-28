import test from 'node:test'
import assert from 'node:assert/strict'
import { rangeChanges, replaceFrame, shotRange, throughShot } from '../src/platform/shot-range.ts'
import { orderWorkbench,workObjects } from '../src/platform/workbench.ts'
import { renderer } from './vue-render.ts'
const id=(n:number)=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
const choose=(...keys:string[])=>keys.map(shot=>({scene:'s',shot}))
function fixture(){
  const shots=['x','b','a'].map((key,i)=>({key,title:key,overview:['看货','接绳','灯灭'][i],duration_seconds:[1,6,4][i],
    versions:[],selected_versions:[],reference_file_ids:[],image_file_id:null,segments:[],result_file_ids:[]}))
  const scene={key:'s',title:'渡口',shots}
  const drama={episodes:[{key:'e',title:'第一集',scenes:[scene]}],globals:[],usages:[]}
  const work={'shot/e/s/b':{board:{value:'先接住绳子',human:true,version:id(4)}},'shot/e/s/a':{first:{value:'1',human:true,version:id(5)}}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:true,
    manifest:{project_id:id(1),category:'ai_short_drama',name:'灯影',files:[],domain_documents:[],extensions:{'studio.workbench':work}}}
  return {shots,scene,drama,work,project}
}
test('range keeps narrative order and manual edits independently of first shoot or click order',()=>{
  const {drama,work,scene}=fixture()
  const picks=throughShot(scene,'a','b')
  assert.deepEqual(picks,choose('b','a'))
  const result=shotRange(drama,'e',choose('a','b'),work)
  assert.equal(result.seconds,10)
  assert.equal(result.requirement,'先接住绳子，灯灭')
  const changes=orderWorkbench(rangeChanges(work,result,'风灯最后灭'))
  assert.deepEqual(changes.map(c=>c.value),['["b","a"]','风灯最后灭'])
  const saved={...work,[result.object]:Object.fromEntries(changes.map(c=>[c.field,{value:c.value,human:true,version:id(7)}]))}
  assert.equal(shotRange(drama,'e',picks,saved).requirement,'风灯最后灭')
  assert.equal(workObjects({ai_short_drama:drama},saved,'镜头').length,3)
  scene.shots.push(scene.shots.shift())
  scene.shots.splice(1,0,scene.shots.pop())
  assert.match(shotRange(drama,'e',choose('b','x','a'),saved).error,/镜序/)
})
test('ranges reject skipped, unknown, duplicate, cross-scene and untimed shots',()=>{
  const {drama,work,shots}=fixture()
  const run=picks=>shotRange(drama,'e',picks,work)
  assert.match(run(choose('x','a')).error,/漏选了 b/)
  assert.match(run(choose('x','notFound')).error,/变更/)
  assert.match(run(choose('b','b')).error,/重复/)
  assert.match(run([...choose('b'),{scene:'elsewhere',shot:'a'}]).error,/另一场/)
  shots[1].duration_seconds=null
  assert.match(run(choose('b','a')).error,/b 时长未定/)
})
test('standalone replacement retains other episodes and versions, refuses selected frames and stale originals',()=>{
  const {drama,shots}=fixture()
  drama.episodes.push({...structuredClone(drama.episodes[0]),key:'other'})
  const text=()=>JSON.stringify({ai_short_drama:drama})
  const where={episode:'e',scene:'s',shot:'b'}
  const result=JSON.parse(replaceFrame(text(),where,null,id(9))).ai_short_drama
  assert.equal(result.episodes[0].scenes[0].shots[1].image_file_id,id(9))
  assert.deepEqual(result.episodes[1],drama.episodes[1])
  assert.throws(()=>replaceFrame(text(),where,id(4),id(9)))
  shots[1].selected_versions.push({purpose:'keyframe',version_key:'v'})
  assert.throws(()=>replaceFrame(text(),where,null,id(9)))
})
test('multi-select prepares and commits once, checks the exact revision and reopens from either shot',async t=>{
  const old=globalThis.window, doc=globalThis.document, data=new Map()
  globalThis.document={activeElement:null}
  globalThis.window={localStorage:{getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}}
  t.after(()=>{globalThis.window=old;globalThis.document=doc})
  const {drama,project,work}=fixture()
  let writes=0, reads=0, saved=0, next
  const ui=renderer({request:async ({path,body})=>{
    assert.equal(path,'/api/v1/project/edit')
    assert.equal(body.expected_revision_id,id(2))
    writes++
    const changes=body.changes.workbench
    assert.equal(changes[1].value,'绳断才灭')
    const record=Object.fromEntries(changes.map(c=>[c.field,{value:c.value,version:body.commit_id,human:true}]))
    next=structuredClone(project)
    Object.assign(next,{head_revision_id:id(3),revision_id:id(3),parent_revision_id:id(2)})
    next.manifest.extensions['studio.workbench'][changes[0].object]=record
    return {status:200,data:next}
  },read:async (method,args)=>{
    assert.equal(method,'project.open')
    assert.equal(args.revision_id,id(3))
    reads++
    return next
  }})
  const show=(p,shot)=>ui.mount('components/drama/DramaProductionView.vue',{
    reader:{project:p,content:{ai_short_drama:drama}},q:key=>({view:'boards',episode:'e',scene:'s',shot})[key]||'',
    shotLink:()=>'/projects',link:()=>'/projects',materialLink:()=>'/projects',onSaved:()=>{saved++}
  })
  const view=await show(project,'b')
  t.after(()=>view.unmount())
  assert.match(view.html(),/修改画面/)
  await view.click('range-toggle')
  await view.click('pick-s-a')
  await view.click('pick-s-b')
  assert.match(view.html(),/合并拍摄 · 2 镜 · 预计 10 秒/)
  await view.click('prepare-range')
  assert.doesNotMatch(view.html(),/进入拍摄|生成视频|拍摄依据|拍摄单/)
  await view.fill('range-note','绳断才灭')
  await view.click('adjust-range')
  await view.click('prepare-range')
  await view.click('save-preparation')
  await view.settle(10)
  assert.deepEqual([writes,reads,saved,data.size],[1,1,1,0])
  for(const key of ['a','b']){
    const reopened=await show(next,key)
    try{assert.match(reopened.html(),/查看合拍要求/)}finally{reopened.unmount()}
  }
  assert.equal(Object.keys(work).length,2)
})
