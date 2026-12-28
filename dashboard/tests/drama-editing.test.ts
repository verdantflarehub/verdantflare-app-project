import test from 'node:test'
import assert from 'node:assert/strict'
import { editingSources, editNeighbours } from '../src/platform/drama-editing.ts'
import { dramaHref, parseDramaPath } from '../src/platform/drama-route.ts'
import { renderer } from './vue-render.ts'
import { shallowRef } from 'vue'
import { bindProjectNavigation } from '../src/platform/host-navigation.ts'

const project_id = '01900000-0000-7000-8000-000000000001'
const files = ['a','b','c','d'].map(file_id => ({
  file_id, path:file_id+'.mp4', content_ref:{version_id:file_id+'1',store_id:'store',artifact_id:file_id},
}))
const shot = (key:string, file:string|null, state='unreviewed') => ({
  key, title:'本镜'+key, selected_result_file_id:file, result_file_ids:file?[file]:['d'],
  review:{state}, versions:[],
})
const episodes = [
  {key:'E1',title:'第一集',scenes:[{key:'S',title:'早',shots:[shot('SH003','d')]}]},
  {key:'E2',title:'第二集',scenes:[{key:'S',title:'晚',shots:[shot('SH002','a'),shot('SH003','b'),shot('SH004','c')]}]},
]
const task = {kind:'crew',task_id:'task',target_kind:'shot',target_key:'SH003',scene_key:'S',episode_key:'E2',
  phase:'selected',generation:'g',input_count:0,production_revision_id:'r',input_revision_id:'r',selected_event_id:'event',
  selected_file:{file_id:'d',version_id:'d1'}}
test('editing preserves exact episode, scene and shot across quality and editing and direct links',()=>{
  for (const view of ['editing','quality']) {
    const path=dramaHref({projectId:project_id,tab:'production',view,episode:'E2',scene:'S',shot:'SH003',query:{}})
    assert.equal(path,'/ai_short_drama/'+project_id+'/production/'+view+'/E2/S/SH003')
    const parsed=parseDramaPath(path)!
    assert.deepEqual([parsed.view,parsed.episode,parsed.scene,parsed.shot],[view,'E2','S','SH003'])
  }
  const [first,second]=editingSources(episodes,files,[],'r')
  assert.equal(first.clips[0].file.file_id,'d')
  const group=editNeighbours(second,'S','SH003')
  assert.deepEqual([group.previous,group.current,group.next].map(s=>s.file.file_id),['a','b','c'])
  assert.equal(editNeighbours(second,'missing','SH003'),undefined)
})
test('missing, rejected, pending or mismatched material never fills a cut or skips to a later neighbour',()=>{
  const front=shot('SH002','a'), changed=shot('SH004','c')
  changed.versions=[{purpose:'shot_video',review:{state:'approved'},file_refs:[{purpose:'video',file_id:'c',content_ref:{...files[2].content_ref,version_id:'old'}}]}]
  const body=[{key:'E',scenes:[{key:'S',shots:[front,shot('SH003','b','in_review'),changed,shot('SH005','b','rejected'),shot('SH006','absent'),shot('SH007',null),shot('SH008','d')]}]}]
  const g=editingSources(body,files,[],'r')[0]
  assert.deepEqual(g.clips.map(x=>x.shot.key),['SH002','SH008'])
  assert.equal(editNeighbours(g,'S','SH002').next.file,undefined)
  assert.match(g.scenes[0].shots[2].issue,/版本/)
})
test('only the complete adopted task binding can supply another take, conflicts never supersede a selection',()=>{
  const two=structuredClone(episodes)
  two[1].scenes[0].shots[1]=shot('SH003',null)
  const clips=row=>editingSources(two,files,[row],'r')[1].clips.map(c=>c.file.file_id)
  assert.deepEqual(clips(task),['a','d','c'])
  for(const patch of [{selected_event_id:''},{selected_file:{file_id:'d',version_id:'old'}},
    {episode_key:''},{stage:'storyboard'},{production_revision_id:'old'},{phase:'waiting_human'},{timed_out:true}])
    assert.deepEqual(clips({...task,...patch}),['a','c'])
  assert.deepEqual(clips({...task,stage:'shooting',selected_file:{file_id:'b',version_id:'b1'}}),['a','c'])
  const group=editingSources(episodes,files,[task],'r')[1]
  assert.match(group.scenes[0].shots[1].issue,/不同选用/)
  assert.equal(group.clips.length,2)
  const same={...task,selected_file:{file_id:'b',version_id:'b1'}}
  assert.equal(editingSources(episodes,files,[same],'r')[1].clips.length,3)
})
function panel(write=false, shotKey='SH003'){
 const project={project_id,revision_id:'r',head_revision_id:'r',can_write:write,manifest:{files}}
 const body={episodes,deliverables:[]}
 const reader={project,content:{ai_short_drama:body},media:async id=>'blob:'+id}
 return {reader,body,q:k=>({episode:'E2',scene:'S',shot:shotKey})[k]||'',link:change=>dramaHref({projectId:project_id,tab:'production',query:{},...change})}
}
test('the rendered player and quality link follow the confirmed episode, including repeated shot numbers', async t=>{
 const ui=renderer({read:async()=>{throw Error()}})
 const props=panel()
 const first=props.link({view:'editing',episode:'E2',scene:'S',shot:'SH003'})
 const currentPath=shallowRef(()=>first)
 props.q=key=>parseDramaPath(currentPath.value())?.[key] || ''
 const page=await ui.mount('components/drama/DramaEditingView.vue',props,first,{routerView:true})
 currentPath.value=()=>page.router.currentRoute.value.fullPath
 let host={path:first,revision:1}, received, requested=''
 const stop=bindProjectNavigation(page.router,{
   get:()=>host,subscribe:fn=>{received=fn;return ()=>{received=undefined}},
   request:async input=>{requested=input.path},
 })
 t.after(()=>{stop();page.unmount()})
 await page.change('editing-episode','E1')
 assert.equal(requested,props.link({view:'editing',episode:'E1'}))
 assert.match(page.html(),/blob:b/)
 assert.match(page.html(),/quality\/E2\/S\/SH003/)
 assert.doesNotMatch(page.html(),/blob:d/)
 host={path:requested,revision:2}
 received(host)
 await page.settle()
 assert.match(page.html(),/blob:d/)
 assert.match(page.html(),/quality\/E1\/S\/SH003/)
 assert.doesNotMatch(page.html(),/blob:b/)
})
test('read-only editors can retrieve the exact source without invoking tasks or offering uploads', async t=>{
 let reads=0
 const ui=renderer({read:async()=>{reads++;throw Error()}})
 const mounted=await ui.mount('components/drama/DramaEditingView.vue',panel())
 t.after(mounted.unmount)
 await mounted.settle()
 assert.match(mounted.html(),/blob:b/)
 assert.match(mounted.html(),/quality\/E2\/S\/SH003/)
 assert.match(mounted.html(),/下载本镜原件/)
 assert.doesNotMatch(mounted.html(),/上传项目成果|blob:d/)
 assert.equal(reads,0)
})
test('a missing target or changed project never silently opens the first take', async t=>{
 const ui=renderer({read:async()=>({project_id,head_revision_id:'different',items:[]})})
 const missing=await ui.mount('components/drama/DramaEditingView.vue',panel(false,'unknown'))
 t.after(missing.unmount)
 assert.doesNotMatch(missing.html(),/下载本镜原件|blob:/)
 const changed=await ui.mount('components/drama/DramaEditingView.vue',panel(true))
 t.after(changed.unmount)
 await changed.settle()
 assert.match(changed.html(),/项目已更新/)
 assert.doesNotMatch(changed.html(),/下载本镜原件|上传项目成果|blob:/)
})

test('a selected range covers both source shots once, including deep links and changed inputs', async ()=>{
  const combined={...task,target_kind:'shot_range',shot_keys:['SH003','SH004'],selection_event_id:'decision',
    stage:'shooting',input_count:1,input_files:[{file_id:'a',version_id:'a1'}]}
  const clips=r=>editingSources(episodes,files,[r],'r')[1]
  const g=clips(combined)
  assert.deepEqual(g.clips.map(c=>c.file?.file_id),['a','d'])
  assert.equal(editNeighbours(g,'S','SH004')?.current.file?.file_id,'d')
  assert.equal(editNeighbours(g,'S','SH003')?.next,undefined)
  assert.equal(editNeighbours(g,'S','SH004')?.previous?.file?.file_id,'a')
  const changed=clips({...combined,inputs_changed:true,input_files:undefined,input_revision_id:'old'})
  assert.match(changed.clips[1].label,/分镜已修改/)
  for (const patch of [{shot_keys:['SH003','SH002']},{shot_keys:['SH003','SH003']},{selected_file:{file_id:'d',version_id:'bad'}}]) {
    assert.match(clips({...combined,...patch}).scenes[0].shots[1].issue,/合拍范围/)
  }
  for (const patch of [{selection_event_id:''},{episode_key:'E1'},{phase:'waiting_human'}]) {
    assert.deepEqual(clips({...combined,...patch}).clips.map(c=>c.file?.file_id),['a','b','c'])
  }
  const view=renderer({read:async()=>({project_id,head_revision_id:'r',items:[combined]})})
  const page=await view.mount('components/drama/DramaEditingView.vue',panel(true,'SH004'))
  try{
    assert.match(page.html(),/2 段可剪/)
    assert.match(page.html(),/SH003–SH004 合拍/)
    assert.match(page.html(),/blob:d/)
  }finally{page.unmount()}
})

import { savedCut, cutChapters } from '../src/platform/drama-cut-review.ts'
import { importedOutputs } from '../src/platform/production-board.ts'

function archivedEdit(key='old') {
  const film={...files[0],file_id:key+'-film',role:'deliverable',path:'deliverables/edit/'+key+'/film.mp4'}
  const timeline={...files[1],file_id:key+'-timeline',role:'document',path:'Production/Edits/'+key+'/timeline.json'}
  const delivery={key,title:'接绳 · 候审片',file_ids:[timeline.file_id,film.file_id],episode_key:'E2'}
  const source=(shot_key:string,start:number,end:number)=>({episode_key:'E2',scene_key:'S',shot_key,source_in_frame:start,source_out_frame:end})
  const data={edit_id:key,fps:24,target_frames:240,items:[
    {source:source('SH002',24,72),timeline_in_frame:0},
    {source:source('SH003',0,192),timeline_in_frame:48,shot_keys:['SH003','SH004'],selection_event_id:'event'},
  ]}
  return {film,timeline,delivery,data}
}
test('a saved cut is an edit, never a delivered film, and cannot borrow a namesake timeline',()=>{
  const a=archivedEdit(),b=archivedEdit('new')
  const all=[a.film,a.timeline,b.film,b.timeline]
  const summary=importedOutputs([a.delivery,b.delivery],all)
  assert.deepEqual(summary.cuts.map(c=>c.timeline),['old-timeline','new-timeline'])
  assert.deepEqual([...summary.edits],['E2'])
  assert.equal(summary.films.size,0)
  const index=new Map(all.map(f=>[f.file_id,f]))
  assert.equal(savedCut({...a.delivery,file_ids:['old-film','new-timeline']},index)?.timeline,undefined)
  assert.equal(savedCut({...a.delivery,file_ids:['new-film','old-timeline']},index),undefined)
})
test('archived playback uses original cut boundaries, rejecting gaps, overlap, wrong episode and stale film',()=>{
  const a=archivedEdit(),[one,two]=a.data.items
  const cut=importedOutputs([a.delivery],[a.film,a.timeline]).cuts[0]
  const parse=(patch={},duration=10)=>cutChapters(cut,JSON.stringify({...a.data,...patch}),duration)
  assert.deepEqual(parse().map(c=>[c.at,c.label]),[[0,'SH002'],[48,'SH003–SH004 合拍']])
  const chapters=parse({items:[{...one,selection_event_id:'single'},two]})
  assert.equal(chapters[0].selection,undefined)
  assert.equal(chapters[1].selection,two.selection_event_id)
  for(const patch of [{edit_id:'new'},{fps:30},{target_frames:239},{items:[one]},{items:[one,{...two,timeline_in_frame:47}]},
      {items:[one,{...two,shot_keys:['SH003','SH002']}]},{items:[one,{...two,source:{...two.source,episode_key:'E1'}}]},
      {items:[one,{...two,selection_event_id:''}]},{items:[{...one,source:{...one.source,source_in_frame:-1}},two]}])
    assert.throws(()=>parse(patch))
  assert.throws(()=>parse({},10+1/24))
})
test('read-only playback loads one fixed cut on demand and returns to the original source after close',async t=>{
  const a=archivedEdit(), b=archivedEdit('new')
  const props=panel(false,'SH004')
  props.reader.project.manifest.files=[...files,a.film,a.timeline,b.film,b.timeline]
  props.body.deliverables=[a.delivery,b.delivery]
  const docs=[]
  props.reader.document=async id=>{docs.push(id);return {text:JSON.stringify(a.data)}}
  const ui=renderer({read:async()=>{throw Error()}})
  const page=await ui.mount('components/drama/DramaEditingView.vue',props)
  t.after(page.unmount)
  assert.deepEqual(docs,[])
  assert.match(page.html(),/第二集 · 试剪 2/)
  await page.click('cut-0')
  assert.deepEqual(docs,['old-timeline'])
  assert.match(page.html(),/blob:old-film/)
  await page.mediaMetadata('cut-film',10)
  assert.match(page.html(),/SH003–SH004 合拍/)
  await page.click('chapter-1')
  assert.match(page.html(),/data-testid="chapter-1"[^>]+aria-current="true"/)
  await page.click('cut-close')
  assert.match(page.html(),/blob:c/)
  await page.click('cut-1')
  await page.mediaMetadata('cut-film',10)
  assert.match(page.html(),/blob:new-film/)
  assert.match(page.html(),/暂不能按镜定位/)
  assert.doesNotMatch(page.html(),/SH003–SH004 合拍/)
})

import { splicePreview, orderedSplice } from '../src/platform/drama-cut-review.ts'
import { replacementOptions } from '../src/platform/drama-editing.ts'
import { orderedEdit, editHash } from '../src/platform/project-edit.ts'
test('only an adopted single on the same current range is eligible for replacement',()=>{
  const {data}=archivedEdit()
  const part=cutChapters({key:'old',episode:'E2'},JSON.stringify(data),10)[1]
  const range={...task,task_id:'range',stage:'shooting',target_kind:'shot_range',shot_keys:['SH003','SH004'],
    input_count:1,input_files:[{file_id:'a',version_id:'a1'}],selection_event_id:'event'}
  const pick={...task,stage:'shooting',target_key:'SH004',selected_file:{file_id:'c',version_id:'c1'}}
  const options=(p={},g={})=>replacementOptions(episodes,files,[{...range,...g},{...pick,...p}],'r',part)
  assert.equal(options()[0].file_id,'c')
  for (const patch of [{phase:'waiting_human'},{stage:'storyboard'},{target_key:'SH002'},{episode_key:'E1'},
      {production_revision_id:'different'},{selected_file:range.selected_file},{selected_event_id:''},{timed_out:true},{inputs_changed:true}])
    assert.equal(options(patch).length,0)
  for(const patch of [{phase:'working'},{selection_event_id:'changed'},{shot_keys:['SH003','SH002']}])
    assert.equal(options({},patch).length,0)
})
test('splice preview uses actual film frame coordinates and enough replacement footage',()=>{
  const part={at:96,end:288}
  assert.deepEqual(splicePreview(part,242,288,96,384),[
    {replacement:false,from:194,to:242},{replacement:true,from:0,to:46},{replacement:false,from:288,to:336}])
  for(const [a,b] of [[0,48],[95,121],[96,288],[193,290],[224,224],[193,192],[220.1,240],[110,210]])
    assert.deepEqual(splicePreview(part,a,b,96,384),[])
  assert.equal(splicePreview(part,242,288,46,288).length,2)
})
test('replace_shot uses the dashboard recovery order, with no other changes or extra fields',async()=>{
  const id=n=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
  const op={edit_id:id(4),selection_event_id:id(5),task_id:id(6),candidate_event_id:id(7),file_id:id(8),version_id:id(9),in_frame:242,out_frame:288}
  const req={project_id:id(1),expected_revision_id:id(2),commit_id:id(3),changes:{replace_shot:op}}
  assert.equal(await editHash(req),await editHash({...req,changes:{replace_shot:Object.fromEntries(Object.entries(op).reverse())}}))
  assert.throws(()=>orderedEdit({...req,changes:{...req.changes,set_metadata:{name:'other'}}}))
  for(const patch of [{out_frame:242},{out_frame:2881},{file_id:'not a file'},{actor:id(1)}])
    assert.throws(()=>orderedSplice({...op,...patch}))
})

test('a saved replacement names its exact chapter and frame interval, never another take',()=>{
  const id=n=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
  const {data}=archivedEdit('new')
  const op={edit_id:id(4),selection_event_id:id(5),task_id:id(6),candidate_event_id:id(7),file_id:id(8),version_id:id(9),in_frame:146,out_frame:192}
  data.items[1].selection_event_id=op.selection_event_id
  const parse=(patch={},shot_key='SH004')=>cutChapters({key:'new',episode:'E2'},JSON.stringify({...data,shot_key,replace_shot:{...op,...patch}}),10)
  assert.deepEqual(parse().map(c=>c.replaced),[undefined,{shot:'SH004',start:146,end:192}])
  assert.throws(()=>parse({},'SH002'))
  for(const patch of [{selection_event_id:id(3)},{in_frame:47},{out_frame:241},{in_frame:48,out_frame:240}])
    assert.throws(()=>parse(patch))
})
