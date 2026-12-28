import {materialPreview} from '../src/platform/drama-presentation.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import { defaultLookImpact, replacementConflicts, lookOriginal, appearances, appearanceUses, lookPreview, orderedLook, shotLookSummary, shotId, shotUses, verifyLook } from '../src/platform/shot-looks.ts'
import { orderedEdit } from '../src/platform/project-edit.ts'
import type { DramaBody } from '../src/platform/drama-edit.ts'

const pos={episode:'E2',scene:'S1',shot:'SH003'}
const op={material:'hero',state:'night',shots:[pos]}
function drama(){
  const scene=(key:string)=>({key,title:key,shots:['SH003','SH004','SH005','SH006'].map(key=>({key,title:key,result_file_ids:[],versions:[]}))})
  const usage=(key:string,state_key:string,target:object,extra={})=>({key,state_key,global_key:'hero',version_key:null,target,...extra})
  return {
    globals:[{key:'hero',kind:'character'}],
    episodes:[{key:'E1',title:'童年',scenes:[scene('S1')]},{key:'E2',title:'成年',scenes:[scene('S1'),scene('S2'),scene('S3')]}],
    usages:[
      usage('child','child',{episode_key:'E1'}),
      usage('base','day',{episode_key:'E2',scene_key:'S1'}),
      usage('later','day',{episode_key:'E2',scene_key:'S2'}),
      usage('exception','day',{episode_key:'E2',scene_key:'S1',shot_key:'SH004'},{human:true}),
      usage('version','day',{episode_key:'E2',scene_key:'S1',shot_key:'SH005'},{version_key:'v1'}),
      usage('segment','day',{episode_key:'E2',scene_key:'S1',shot_key:'SH006'},{segment:{key:'first'}}),
    ]
  } as unknown as DramaBody
}
test('only the current shot changes by default and exceptions survive choosing other scenes',()=>{
  const body=drama(),entries=appearances(body,'hero')
  const one=lookPreview(entries,pos,null,'night','')
  assert.deepEqual(one.update.map(e=>e.target),[pos])
  const several=lookPreview(entries,pos,['E1/S1','E2/S1','E2/S2','E2/S3'],'night','')
  assert.deepEqual(several.update.map(e=>shotId(e.target)),['E2/S1/SH003','E2/S2/SH003','E2/S2/SH004','E2/S2/SH005','E2/S2/SH006'])
  assert.deepEqual(several.kept.slice(-3).map(e=>e.reason),['人工指定','其他造型或版本','分段使用'])
  assert.equal(lookPreview(entries,pos,['E2/S3'],'night','').update.length,0)
  assert.equal(lookPreview(entries,pos,null,'day','').update.length,0)
})
test('a manual usage overrides inherited dress in its shot, with exact links back from cast',()=>{
  const body=drama()
  assert.deepEqual(shotUses(body,{...pos,shot:'SH004'}).map(u=>u.key),['exception'])
  assert.deepEqual(shotUses(body,{...pos,episode:'E1'}).map(u=>u.state_key),['child'])
  const rows=appearanceUses(body,body.globals[0])
  assert.equal(rows.filter(u=>u.target.episode_key==='E2'&&u.target.scene_key==='S1'&&u.target.shot_key==='SH004').length,1)
  assert.equal(rows.filter(u=>u.target.scene_key==='S3').length,0)
  assert.deepEqual(rows.filter(u=>u.target.shot_key==='SH006'&&u.target.episode_key==='E2'&&u.target.scene_key==='S1').map(u=>u.state_key),
    shotUses(body,{...pos,shot:'SH006'}).map(u=>u.state_key))
  assert.deepEqual(rows.filter(u=>u.human).map(u=>u.target.shot_key),['SH004'])
})
test('same shot number alone and the wrong fixed version cannot verify a saved choice',()=>{
  const body=drama()
  assert.throws(()=>verifyLook(body,op))
  const change={...op,state:'day',shots:[{...pos,shot:'SH004'}]}
  verifyLook(body,change)
  assert.throws(()=>verifyLook(body,{...change,version:'v1'}))
  assert.throws(()=>verifyLook(body,{...change,shots:[{...change.shots[0],episode:'E1'}]}))
  assert.throws(()=>verifyLook(body,{...change,shots:[...change.shots,pos]}))
})
test('shot look recovery uses the original field order, rejects extra and duplicate targets',()=>{
  assert.equal(JSON.stringify(orderedLook({shots:[{shot:'SH003',scene:'S1',episode:'E2'}],version:'v',state:'night',material:'hero'})),
    '{"material":"hero","state":"night","version":"v","shots":[{"episode":"E2","scene":"S1","shot":"SH003"}]}')
  for(const shots of [[],[pos,pos],[{...pos,scene:''}],[{...pos,episode:'A/B'}],[{...pos,file:'x'}]])assert.throws(()=>orderedLook({...op,shots}))
  const id='01900000-0000-7000-8000-000000000001'
  const r={project_id:id,commit_id:id,expected_revision_id:id,changes:{set_shot_look:op}}
  assert.deepEqual(orderedEdit(r),r)
  assert.throws(()=>orderedEdit({...r,changes:{...r.changes,set_metadata:{name:'other'}}}))
})

test('shot handoff reads the same usage as the shoot, preserving version and review without other scenes', () => {
  const d = drama()
  Object.assign(d.globals[0], {
    name:'程渡', states:[{key:'day',name:'成年常服'}, {key:'child',name:'童年'}],
    versions:[{key:'v1',state_key:'day',label:'渡口版',review:{state:'unreviewed'}}],
  })
  const shot = {...pos,shot:'SH005'}
  const text = shotLookSummary(d,shot)
  assert.match(text,/人物 · 程渡 · 成年常服 · 渡口版 · 未审核，仅作参考/)
  assert.doesNotMatch(text,/童年|本镜人工指定/)
  assert.match(shotLookSummary(d,{...pos,shot:'SH004'}),/本镜人工指定/)
  assert.match(shotLookSummary(d,{...pos,episode:'E1'}),/童年/)
  assert.doesNotMatch(shotLookSummary(d,{...shot,scene:'S2'}),/渡口版/)
  assert.equal(shotLookSummary(d,{...shot,scene:'S3'}),'')
  assert.equal(shotLookSummary(d,{shot:'SH005'}),'')
  assert.equal(shotLookSummary(d,{...pos,shot:'missing'}),'')
})


test('only use an explicit or selected picture for the correct look and verify the resulting version',()=>{
  const body=drama(),g=body.globals[0]
  const id='01900000-0000-7000-8000-000000000001',key='look_'+id.replaceAll('-','')
  const image={object:'look/E2/S1/SH003/hero',file_id:id,version_id:id}
  const v={key,state_key:'day',review:{state:'unreviewed'},file_refs:[{file_id:id,content_ref:{version_id:id}}]}
  Object.assign(g,{states:[{key:'child'},{key:'day'}],versions:[v],selected_versions:[]})
  const path=()=> 'portrait.png'
  assert.equal(lookOriginal(g,'child',key,path),undefined)
  assert.equal(lookOriginal(g,'day','',path),undefined)
  assert.equal(lookOriginal(g,'day',key,path),id)
  g.selected_versions.push({purpose:'image',version_key:key,state_key:'day'})
  assert.equal(lookOriginal(g,'day','',path),id)
  assert.equal(lookOriginal(g,'day','',()=> 'workbench/mask/file.png'),undefined)
  const edit=orderedLook({...op,state:'day',image,shots:[{...pos,shot:'SH004'}]})
  assert.throws(()=>orderedLook({...edit,material:'other'}))
  assert.throws(()=>verifyLook(body,edit,id))
  body.usages.find(u=>u.key==='exception')!.version_key=key
  verifyLook(body,edit,id)
  v.review.state='approved'
  assert.throws(()=>verifyLook(body,edit,id))
  const expected=lookPreview(appearances(body,'hero'),pos,['E2/S1'],'day','',true)
  assert.deepEqual(expected.update.map(e=>e.target),[pos])
})

test('a local costume never replaces the default preview on other shots',()=>{
  const g=drama().globals[0]
  Object.assign(g,{kind:'wardrobe',states:[{key:'work'}],file_ids:['original'],reference_file_ids:[],selected_versions:[],
    versions:[{key:'look_'+'a'.repeat(32),state_key:'work',review:{state:'unreviewed'},file_refs:[{purpose:'image',file_id:'new'}]}]})
  assert.equal(materialPreview(g).fileId,'original')
  assert.equal(lookOriginal(g,'work','',()=> 'photo.jpg'),'original')
  assert.equal(lookOriginal(g,'work',g.versions[0].key,()=> 'photo.jpg'),'new')
})

test('recast is local to this episode and hides inherited cast in links, preview and handoff',()=>{
  const body=drama()
  Object.assign(body.globals[0],{name:'船工',states:[{key:'day',name:'常服'}],versions:[]})
  body.globals.push({...body.globals[0],key:'guest',name:'旅客'})
  const base=body.usages[1]
  const replacement={...base,key:'new',human:true as const,global_key:'guest',replaces_global_key:'hero',target:{...base.target,shot_key:'SH003'}}
  body.usages.push(replacement)
  const choice=orderedLook({material:'guest',replaces:'hero',state:'day',shots:[pos]})
  assert.deepEqual(shotUses(body,pos),[replacement])
  assert.equal(shotUses(body,{...pos,episode:'E1'})[0].global_key,'hero')
  assert.match(shotLookSummary(body,pos),/旅客/)
  assert.doesNotMatch(shotLookSummary(body,pos),/船工/)
  assert.ok(!appearanceUses(body,body.globals[0]).some(u=>u.target.episode_key==='E2'&&u.target.scene_key==='S1'&&u.target.shot_key==='SH003'))
  assert.equal(appearanceUses(body,body.globals[1]).length,1)
  const old=appearances(body,'hero'),now=appearances(body,'guest')
  assert.equal(lookPreview(old,pos,null,'day','').kept[0].reason,'已人工换人')
  assert.deepEqual(replacementConflicts(now.filter(e=>e.rows.length),old,'guest'),[])
  verifyLook(body,choice)
  delete (replacement as {replaces_global_key?:string}).replaces_global_key
  assert.throws(()=>verifyLook(body,choice))
})

test('switching people checks the new cast on selected shots even when both use the same state key',()=>{
  const d=drama()
  d.globals.push({...d.globals[0],key:'guest'})
  d.usages.push({...d.usages[1],key:'other',global_key:'guest',target:{episode_key:'E2',scene_key:'S2',shot_key:'SH004'}})
  const scope=lookPreview(appearances(d,'hero'),pos,['E2/S1','E2/S2'],'day','',true)
  assert.equal(scope.update.length,5)
  const conflicts=replacementConflicts(scope.update,appearances(d,'guest'),'hero')
  assert.deepEqual(conflicts.map(c=>shotId(c.entry.target)),['E2/S2/SH004'])
  assert.equal(conflicts[0].reason,'新人物已出场')
  const choice={material:'guest',replaces:'hero',origin:pos,state:'day',shots:[pos]}
  assert.equal(JSON.stringify(orderedLook(choice)),JSON.stringify(choice))
  assert.throws(()=>orderedLook({...choice,replaces:'guest'}))
  assert.throws(()=>orderedLook({...choice,origin:{...pos,scene:''}}))
})

test('default look follows the same state only and leaves manual, fixed and unspecified appearances alone',()=>{
  const d=drama(),g=d.globals[0]
  const id='01900000-0000-7000-8000-000000000001',key='look_'+id.replaceAll('-','')
  const image={object:'look/hero/day',file_id:id,version_id:id}
  const photo={purpose:'image',file_id:id,content_ref:{version_id:id}}
  Object.assign(g,{name:'船工',states:[{key:'day',name:'常服'},{key:'child',name:'童年'}],
    versions:[{key,state_key:'day',label:'深蓝',review:{state:'unreviewed'},file_refs:[photo]}],
    selected_versions:[{purpose:'image',state_key:'day',version_key:key}]})
  d.usages.find(u=>u.key==='later')!.state_key=null
  const scope=defaultLookImpact(d,'hero','day')
  assert.deepEqual(scope.update.map(e=>shotId(e.target)),['E2/S1/SH003','E2/S1/SH006'])
  assert.deepEqual(scope.kept.map(e=>shotId(e.target)),['E2/S1/SH004','E2/S1/SH005'])
  assert.match(shotLookSummary(d,pos),/默认造型 · 深蓝 · 未审核/)
  for(const t of [{...pos,shot:'SH004'},{...pos,shot:'SH005'},{...pos,episode:'E1'},{...pos,scene:'S2'}])
    assert.doesNotMatch(shotLookSummary(d,t),/深蓝/)
  const edit=orderedLook({default:true,material:'hero',state:'day',shots:[],image})
  verifyLook(d,edit,id)
  for(const change of [{shots:[pos]},{state:'child'},{image:undefined},{default:undefined},{origin:pos},{replaces:'guest'}])
    assert.throws(()=>orderedLook({...edit,...change}))
  g.versions[0].file_refs.unshift({...g.versions[0].file_refs[0],file_id:'thumb',purpose:'preview'})
  assert.equal(lookOriginal(g,'day','',()=> 'test.png'),id)
  assert.equal(materialPreview(g).fileId,id)
  const reuse=orderedLook({...edit,reuse:key})
  verifyLook(d,reuse,id)
  g.selected_versions=[]
  assert.throws(()=>verifyLook(d,reuse,id))
})
