import assert from 'node:assert/strict'
import test from 'node:test'
import { readProduction, episodeProgress, workLabel, workTarget } from '../src/platform/production-board.ts'
import { dramaHref, parseDramaPath, dramaBreadcrumb } from '../src/platform/drama-route.ts'
const id = '019abcde-0000-7000-8000-000000000001'
const work = {task_id:'job',kind:'crew',phase:'working',brief:'镜头',input_count:1,input_revision_id:'revision',target_key:'sh',target_kind:'shot'}
const ep = {key:'ep',title:'开场',scenes:[{key:'sc',title:'客厅',shots:[{key:'sh',title:'开门',image_file_id:'still',result_file_ids:['candidate']}]}]}
test('task summaries name a stage once and retain distinct specialist names',()=>{
 const row={...work,generation:'current'}
 assert.equal(workLabel({...row,stage:'editing',specialists:['editing']}),'剪辑')
 assert.equal(workLabel({...row,stage:'shooting',specialists:['camera','shot','lighting']}),'拍摄 · 摄影 · 灯光')
 assert.equal(workLabel({...row,specialists:['editing']}),'剪辑')
})
test('biography has an independent script location and stable breadcrumb',()=>{
 const path='/ai_short_drama/'+id+'/script/character/hero'
 const view=parseDramaPath(path)!
 assert.equal(view.tab,'script')
 assert.equal(view.material,'hero')
 assert.equal(dramaHref(view),path)
 const crumbs=dramaBreadcrumb(view,{material:'主角'})
 assert.equal(crumbs.at(-2)?.label,'人物小传')
 assert.equal(crumbs.at(-1)?.label,'主角')
})
test('all pages contribute parallel tasks and repeated pages are rejected',async()=>{
 const records=await readProduction(async cursor=>cursor?{items:[{...work,task_id:'advice',kind:'craft'}]}:{items:[work],next_cursor:'next'})
 assert.equal(records.length,2)
 await assert.rejects(readProduction(async()=>({items:[work],next_cursor:'next'})))
})
test('unselected candidates do not count as adopted shots, ambiguous targets do not link',()=>{
 assert.equal(episodeProgress(ep).selected,0)
 assert.equal(episodeProgress(ep).frames,1)
 assert.equal(workTarget([ep],work)?.episode,'ep')
 assert.equal(workTarget([ep,{...ep,key:'ep2'}],work),undefined)
 assert.equal(workTarget(Array.from({length:100},(_,i)=>({...ep,key:'ep'+i})),work),undefined)
})
import { reviewForShot } from '../src/platform/production-board.ts'
test('review matches exactly one shot and its pinned candidate file',()=>{
 const row={...work,generation:'g',production_revision_id:'revision',candidate_file:{file_id:'file',version_id:'1'},candidate_event_id:'event'}
 const target={episode:ep.key,scene:'sc',key:'sh'}
 const files=[{file_id:'file',content_ref:{version_id:'1'},path:'sample.mp4'}]
 assert.equal(reviewForShot([ep],[row],target,files,'revision')[0].kind,'video')
 for (const changed of [{production_revision_id:'old'},{input_revision_id:'old'},{phase:'selected'},{timed_out:true},{generation:''},{target_key:'other'},{candidate_file:{file_id:'file',version_id:'2'}}]) {
  assert.deepEqual(reviewForShot([ep],[{...row,...changed}],target,files,'revision'),[])
 }
 assert.deepEqual(reviewForShot([ep,ep],[row],target,files,'revision'),[])
})
import { productionMatrix } from '../src/platform/production-board.ts'
test('one step working across two specialists is counted once and scoped to its episode',()=>{
 const row={...work,stage:'shooting',specialists:['lighting','camera'],episode_key:'ep2',scene_key:'sc'}
 const second={...row,task_id:'task2',specialists:['camera']}
 const matrix=productionMatrix([row,second,row])
 assert.equal(matrix.count,2)
 assert.equal(matrix.cells.get('shooting/摄影')?.length,2)
 assert.equal(matrix.cells.get('shooting/灯光')?.length,1)
 assert.equal(workTarget([ep,{...ep,key:'ep2'}],row)?.episode,'ep2')
 assert.equal(workTarget([ep],row),undefined)
 assert.equal(productionMatrix([{...work,stage:'unknown'}]).count,0)
})

import {importedOutputs} from '../src/platform/production-board.ts'
test('manual episode masters count once alongside legacy outputs, never count whole-show or unrelated files',()=>{
 const files=['master','master','project','master','other'].map((kind,i)=>({file_id:'f'+i,role:'deliverable',path:'deliverables/'+kind+'/c-'+i+'/output'}))
 const items=files.map((file,i)=>({key:'upload_c'+i,file_ids:[file.file_id],episode_key:['a','a','b',null,'c'][i]}))
 const imported=importedOutputs(items,files)
 assert.deepEqual([...imported.films],['a'])
 assert.deepEqual([...imported.edits],['b'])
 assert.equal(episodeProgress({key:'a',scenes:[]},imported).film,true)
 assert.equal(episodeProgress({key:'b',scenes:[]},imported).film,false)
 assert.equal(episodeProgress({key:'c',scenes:[],output_file_id:'old'},imported).film,true)
 assert.equal(importedOutputs(items,[]).films.size,0)
})

test('production pages must stay on the current project and head, while legacy counts remain readable',async()=>{
 const expected={project:id,revision:'revision'}
 const current={project_id:id,head_revision_id:'revision',items:[work]}
 const query=(next:object)=>readProduction(async cursor=>cursor?next:{...current,next_cursor:'more'},expected)
 for (const page of [{items:[]},{...current,project_id:'other',items:[]},{...current,head_revision_id:'new',items:[]}]){
   await assert.rejects(query(page),/项目已更新/)
 }
 assert.equal((await readProduction(async()=>({items:[work]}),expected)).length,1)
 await assert.rejects(readProduction(async()=>({items:[{...work,input_files:[]}]}),expected))
})
test('one missing or replaced input hides the input strip, and a stray candidate file cannot create a preview',async()=>{
 const {currentWork}=await import('../src/platform/production-board.ts')
 const pair=[1,2].map(n=>({file_id:'source'+n,version_id:'v'+n}))
 const catalog=pair.map(({file_id,version_id})=>({file_id,content_ref:{version_id},path:file_id+'.png'}))
 const inputs=(refs:typeof pair)=>currentWork([ep],[{...work,production_revision_id:'revision',input_count:2,input_files:refs,candidate_file:pair[0]}],catalog,'revision')[0]
 assert.equal(inputs(pair).inputs.length,2)
 assert.equal(inputs(pair).file,undefined)
 assert.deepEqual(inputs(pair.slice(1)).inputs,[])
 assert.deepEqual(inputs([pair[0],{...pair[1],version_id:'changed'}]).inputs,[])
})

test('unbound task pages cannot supply reviews and cross-revision tasks require unchanged inputs',async()=>{
 const {currentWork}=await import('../src/platform/production-board.ts')
 const file={file_id:'input',version_id:'a'}
 const item={...work,episode_key:'ep',scene_key:'sc',production_revision_id:'new',input_files:[file]}
 const files=[{file_id:'input',path:'input.png',content_ref:{version_id:'a'}}]
 const show=(row:object)=>currentWork([ep],[row],files,'new')
 assert.equal(show(item).length,1)
 assert.equal(show({...item,input_files:[]}).length,0)
 assert.equal(show({...item,input_files:[{...file,version_id:'b'}]}).length,0)
 await assert.rejects(readProduction(async()=>({items:[{...work,production_revision_id:'new',candidate_event_id:'job'}]}),
  {project:id,revision:'new'}),/缺少制作任务/)
})

test('the panorama opens the assigned stage at the original episode, scene and shot',()=>{
 const episodes=[ep,{...ep,key:'last'}]
 for(const [stage,mode] of [['storyboard','boards'],['quality','quality'],['shooting','shots']]){
  const item={...work,stage,episode_key:'last',scene_key:'sc'}
  const target=workTarget(episodes,item)
  assert.equal(dramaHref({projectId:id,...target,query:{}}),'/ai_short_drama/'+id+'/production/'+mode+'/last/sc/sh')
  const scene=workTarget(episodes,{...item,scene_key:undefined,target_kind:'scene',target_key:'sc'})
  assert.equal(dramaHref({projectId:id,...scene,query:{}}),'/ai_short_drama/'+id+'/production/'+mode+'/last/sc')
  assert.equal(workTarget(episodes,{...item,episode_key:undefined}),undefined)
 }
})
test('boards and quality keep their own episode scene and shot breadcrumbs',()=>{
 for(const mode of ['boards','quality']){
  const base='/ai_short_drama/'+id+'/production/'+mode
  const path=base+'/one/hall/door'
  const view=parseDramaPath(path)!
  assert.equal(dramaHref(view),path)
  const items=dramaBreadcrumb(view,{work:'故事',episode:'开端',scene:'大厅',shot:'门口'})
  assert.deepEqual(items.slice(3).map(c=>dramaHref(c.to)),[base,base+'/one',base+'/one/hall',path])
 }
})
test('quality never substitutes a storyboard or segment for a finished shot',async()=>{
 const {stagePreview}=await import('../src/platform/drama-presentation.ts')
 const shot={image_file_id:'frame.png',result_file_ids:[],selected_versions:[],
  versions:[{key:'frag',purpose:'segment_video',file_refs:[{file_id:'segment.mp4',purpose:'video'}]}]}
 const path=(file:string)=>file
 assert.equal(stagePreview(shot,'boards',path).fileId,'frame.png')
 assert.equal(stagePreview(shot,'quality',path).tier,'missing')
 assert.equal(stagePreview({...shot,result_file_ids:['shot.mp4']},'quality',path).selected,false)
 assert.equal(stagePreview({...shot,result_file_ids:['shot.mp4'],selected_result_file_id:'shot.mp4'},'quality',path).selected,true)
})

test('stage breadcrumbs preserve the right search across three views of the same shot',async()=>{
  const {rememberDramaListContext}=await import('../src/platform/drama-route.ts')
  const modes=['boards','quality','shots']
  const base='/ai_short_drama/'+id+'/production/'
  for(const mode of modes)rememberDramaListContext(parseDramaPath(base+mode+'/one?q='+mode+'&status=ready')!)
  for(const mode of modes) {
    const shot=parseDramaPath(base+mode+'/one/hall/door')!
    const items=dramaBreadcrumb(shot,{work:'晨光',episode:'第一集',scene:'大厅',shot:'门外'})
    for(const item of items.slice(3,-1)){
      assert.equal(item.to.query.q,mode)
      assert.equal(item.to.query.status,'ready')
    }
  }
})

test('two storyboard shots sharing a frame open their own position in scene order', async () => {
  const { sceneGallery } = await import('../src/platform/drama-presentation.ts')
  const scene = {key:'dock',title:'渡口',shots:[
    {key:'SH001', title:'文字镜头'}, {key:'SH002',title:'接绳',image_file_id:'rope.webp'},
    {key:'SH003',title:'回望',image_file_id:'rope.webp'}, {key:'SH004',title:'灯灭',image_file_id:'night.webp'},
  ]}
  const gallery = sceneGallery(scene,'SH003',sh => ({kind:'image',fileId:sh.image_file_id}))
  assert.equal(gallery?.index,1)
  assert.equal(gallery?.items[1].label,'渡口 · 回望')
  assert.equal(gallery?.items.length,3)
  assert.equal(sceneGallery(scene,'SH001',sh => ({kind:'image',fileId:sh.image_file_id})),undefined)
})

test('board preview follows the storyboard parent chain regardless of import order, respects selection and leaves branches unranked',async()=>{
  const {stagePreview}=await import('../src/platform/drama-presentation.ts')
  const v=(key:string,parent_version_key?:string,purpose='storyboard')=>({key,parent_version_key,purpose,file_refs:[{purpose,file_id:key+'.png'}]})
  const original=v('original'), second=v('next','original'), frame=v('frame','next','keyframe'), alt=v('alt','original')
  const show=(versions:object[],selected_versions:object[]=[])=>stagePreview({versions,selected_versions},'boards',id=>id)
  for(const versions of [[second,original],[original,second],[frame,second,original],[original,frame,second]]){
    const before=JSON.stringify(versions)
    assert.equal(show(versions).fileId,'next.png')
    assert.equal(show(versions).selected,false)
    const pick=show(versions,[{purpose:'storyboard',version_key:'original'}])
    assert.equal(pick.fileId,'original.png')
    assert.equal(pick.selected,true)
    assert.equal(JSON.stringify(versions),before)
  }
  const branch=show([original,alt,second])
  assert.notEqual(branch.fileId,'original.png')
  assert.match(branch.badge,/候选/)
  assert.doesNotMatch(branch.badge,/最新|已选用/)
  assert.equal(show([second,frame],[{purpose:'keyframe',version_key:'frame'}]).fileId,'frame.png')
})

test('returning to a shot from a viewed version retains the search and filter, without pinning the version',()=>{
  const path='/ai_short_drama/'+id+'/production/boards/E01/hall/E01-03'
  const view=parseDramaPath(path+'?version=second&status=ready&q='+encodeURIComponent('借水 提示词'))!
  const target=dramaBreadcrumb(view,{shot:'借水',version:'第二版'}).at(-2)!.to
  assert.equal(target.shot,'E01-03')
  assert.equal(target.query.q,'借水 提示词')
  assert.equal(target.query.status,'ready')
  assert.equal(target.query.version,undefined)
})

test('a unique age search scopes both the portrait and state, with no fallback to a different age',async()=>{
  const {findMaterial,searchTerms}=await import('../src/platform/drama-search.ts')
  const {materialPreview}=await import('../src/platform/drama-presentation.ts')
  const states=[{key:'child',name:'童年'},{key:'young',name:'青年 · 西归'},{key:'old',name:'晚年 · 问储'}]
  const g={name:'贾诩',kind:'character',states,file_ids:['old.png'],versions:states.slice(1).map(s=>({
    state_key:s.key,key:s.key,file_refs:[{file_id:s.key+'.png',purpose:'image'}]})),
    selected_versions:[{state_key:'old',version_key:'old',purpose:'image'}]}
  for(const query of ['青年贾诩','贾诩 青年','贾诩西归']){
    const match=findMaterial(g,query)
    assert.equal(match?.state,'young')
    assert.equal(materialPreview(g,undefined,match?.state).fileId,'young.png')
  }
  assert.equal(findMaterial(g,'青年 问储'),undefined)
  assert.equal(findMaterial(g,'贾诩')?.state,undefined)
  assert.equal(materialPreview(g,undefined,'child').fileId,undefined)
  assert.equal(materialPreview(g).fileId,'old.png')
  assert.deepEqual(searchTerms('第十二集第两百零一场 第三十镜'),['第12集','第201场','第30镜'])
})
