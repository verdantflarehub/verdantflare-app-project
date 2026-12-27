import assert from 'node:assert/strict'
import test from 'node:test'
import { firstShotChanges,moveShot,saveOrder,shootingList,shotPriorities } from '../src/platform/shot-order.ts'
import { inputVersions,orderWorkbench,workObjects } from '../src/platform/workbench.ts'

const group={episode:'E2',scene:'pier'}
const shots=[{key:'A',title:'接绳',versions:[{key:'old'}],image_file_id:'pic',selected_versions:[{version_key:'old'}]},{key:'B',title:'熄灯'}]
const drama={episodes:['E1','E2'].map(key=>({key,scenes:[{key:'pier',shots}]})),deliverables:[{key:'locked'}]}
const text=JSON.stringify({ai_short_drama:drama})

test('move only previews until confirmed, preserving same-number shots, selections and deliveries',()=>{
 const before=['A','B']
 const preview=moveShot(before,'B',0)
 assert.deepEqual(before,['A','B'])
 assert.equal(moveShot(before,'A',-1),before)
 const after=JSON.parse(saveOrder(text,group,preview)).ai_short_drama
 assert.deepEqual(after.episodes[0],drama.episodes[0])
 assert.deepEqual(after.episodes[1].scenes[0].shots,[shots[1],shots[0]])
 assert.deepEqual(after.deliverables,drama.deliverables)
})
test('missing, duplicate or foreign identities cannot rewrite a scene',()=>{
 for(const keys of [['A'],['A','A'],['A','C']])assert.throws(()=>saveOrder(text,group,keys))
 assert.throws(()=>saveOrder(text,{...group,episode:'missing'},['B','A']))
})
test('a shot added from a script excerpt never inherits media, timing or approval',()=>{
 const extra={key:'X',title:'接点',script_anchor:'手抓住绳结'}
 const after=JSON.parse(saveOrder(text,group,['A','X','B'],extra))
 assert.deepEqual(after.ai_short_drama.episodes[1].scenes[0].shots,[shots[0],extra,shots[1]])
 assert.throws(()=>saveOrder(text,group,['A','A','B'],{...extra,key:'A'}))
})
test('a shared shot moves within one sequence, keeping fixed edits and other uses',()=>{
 const film={sequences:[{key:'one',shot_keys:['A','B']},{key:'two',shot_keys:['A','C']}],shots:['A','B','C','D'].map(key=>({key})),takes:[],edits:[{items:[{take_key:'original'}]}]}
 const after=JSON.parse(saveOrder(JSON.stringify({creative_video:film}),{sequence:'one'},['B','A'])).creative_video
 assert.deepEqual(after,{...film,sequences:[{key:'one',shot_keys:['B','A']},film.sequences[1]]})
 assert.deepEqual(shootingList(after).map(s=>s.key),['B','A','C','D'])
 assert.deepEqual(workObjects({creative_video:after},{},'镜头').filter(o=>o.formal).map(o=>o.key),['shot/B','shot/A','shot/C','shot/D'])
})
test('first shot switches atomically in scope without rewriting human text or changing generation inputs',()=>{
 const version='01900000-0000-7000-8000-000000000001'
 const prior={value:'1',human:true,version}
 const row={board:{...prior,value:'风灯亮着'}}
 const board={a:row,b:{first:prior},other:{first:prior}}
 const changes=orderWorkbench(shotPriorities(board,['a','b'],'a','风灯亮着','确认接点',true))
 assert.deepEqual(changes.map(o=>[o.object,o.field,o.value,o.base]),[['a','priority','确认接点',undefined],['b','first','',version],['a','first','1',undefined]])
 assert.equal(inputVersions('ai_short_drama',row),inputVersions('ai_short_drama',{...row,priority:prior,first:prior}))
 assert.throws(()=>shotPriorities(board,['a'],'a','','原因',true))
 assert.throws(()=>shotPriorities(board,['a'],'b','动作','原因',true))
})

test('first shot adoption names the displaced shot and cannot reuse a stale or mismatched proposal',()=>{
 const id=(i:number)=>'01900000-0000-7000-8000-'+String(i).padStart(12,'0')
 const proposal={base:id(1),id:id(2),value:'1',reason:'手部接点',impact:'本场'}
 const old={first:{value:'1',human:true,version:id(3)}}
 const board={a:{first:{value:'',human:true,version:id(1),suggestions:[proposal]}},b:old,c:old}
 const apply=(s=proposal)=>firstShotChanges(board,['a','b'],'a',true,s)
 assert.deepEqual(orderWorkbench(apply()),[
   {object:'b',field:'first',base:id(3),value:'',action:'edit'},
   {object:'a',field:'first',base:id(1),suggestion:id(2),action:'adopt'},
 ])
 assert.throws(()=>apply({...proposal,id:id(5)}))
 assert.throws(()=>apply({...proposal,value:''}))
 board.a.first.version=id(4)
 assert.throws(()=>apply())
})
