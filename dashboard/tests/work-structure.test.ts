import test from 'node:test'
import assert from 'node:assert/strict'
import { emptyStage, singleFilm, seasonOf, episodeMatches } from '../src/platform/work-structure.ts'
import { unassignedSources, sourceTargets } from '../src/platform/material-source.ts'
import { updateObjectText } from '../src/platform/object-text.ts'
import { inDirectory, videoStages, projectMenus } from '../src/platform/project-management.ts'
import { requestHash } from '../src/platform/asset-import.ts'
import { groupedFileLabels } from '../src/platform/file-purpose.ts'
import { renderer } from './vue-render.ts'

test('film, multi-season and a hundred episodes remain distinct',()=>{
  const eps=Array.from({length:100},(_,i)=>({title:'第二季 第'+(i+1)+'集'}))
  assert(singleFilm('film',eps.slice(0,1) as never))
  assert(!singleFilm('short_film',eps as never))
  assert(!singleFilm(undefined,eps.slice(0,1) as never))
  assert.equal(seasonOf(eps[0].title),'第二季')
  assert.equal(seasonOf('S01E23'),'S01')
  assert.equal(eps.filter((e,i)=>episodeMatches(e.title,i,'100')).length,1)
})
test('two video formats share eight stages without changing source category',()=>{
  for(const category of ['video','creative_video']){
    assert(inDirectory({category} as never,'video','',''))
    assert.deepEqual(projectMenus(category).slice(0,8),videoStages)
  }
  assert(inDirectory({category:'blender'} as never,'video','type-blender',''))
  assert(!inDirectory({category:'character'} as never,'video','search',''))
  assert(inDirectory({category:'ai_short_drama'} as never,'ai_short_drama','','short_drama'))
  assert(!inDirectory({category:'ai_short_drama'} as never,'ai_short_drama','','film'))
})
test('edits select an exact object, preserve unknown fields and refuse stale text',()=>{
  const doc={video:{cast:[{key:'a',name:'晴子'},{key:'b',name:'晴子'}]},extra:'keep'}
  const target={kind:'cast' as const,key:'b',before:'晴子',title:'本片角色'}
  updateObjectText(doc,target,'程雪')
  assert.equal(doc.video.cast[0].name,'晴子')
  assert.equal(doc.video.cast[1].name,'程雪')
  assert.equal(doc.extra,'keep')
  assert.throws(()=>updateObjectText(doc,target,'错改'))
})
test('a scoped reference is visible only on the selected look',async()=>{
  const target='material/a/night', r={asset_id:'a',asset_version_id:'v',purpose:'夜装',target}
  const source={ai_short_drama:{globals:[{key:'a',name:'晴子',states:[{key:'night',name:'夜装'}]}]}} as never
  assert.equal(sourceTargets(source,[])[1].key,target)
  assert.equal(unassignedSources(source,[r,{...r,target:undefined}]).length,1)
  const render=renderer()
  const view=(key:string)=>render.render('components/MaterialSource.vue',{refs:[r],target:key})
  assert.match(await view(target),/数字世界 · 夜装/)
  assert.doesNotMatch(await view('material/a/day'),/数字世界/)
})
test('assignment hash removes only the unassigned fixed version',async()=>{
  const source={asset_id:'a',asset_version_id:'v',purpose:'参考'}
  const request={project_id:'p',expected_revision_id:'r',commit_id:'c',...source,target:'cast/a'}
  const scoped={...source,target:'cast/b'}
  assert.equal(await requestHash({...request,assign_unscoped:true},[source,scoped]),await requestHash(request,[scoped]))
  assert.notEqual(await requestHash(request,[source,scoped]),await requestHash(request,[scoped]))
})

test('empty creative stages describe the current stage only',()=>{
  const labels=videoStages.slice(1).map(s=>emptyStage(s.key))
  assert.equal(new Set(labels).size,7)
  assert.match(labels[0],/任务书/)
  assert.match(labels[6],/成片/)
})

test('the second season never matches a global row index as an episode number',()=>{
  assert(!episodeMatches('第2季 第1集',100,'101'))
  assert(episodeMatches('第2季 第1集',100,'1'))
  assert(episodeMatches('S02E001',100,'1'))
})
test('postproduction uploads retain their episode and distinguish same-name originals',()=>{
  const files=['a','b','c'].map(id=>({file_id:id,role:'deliverable',path:'deliverables/project/'+id+'/timeline.fcpxml'}))
  const drama={episodes:[{key:'one',title:'第1季 第100集'},{key:'two',title:'第2季 第100集'}],
    deliverables:files.map(f=>({key:'upload_'+f.file_id,file_ids:[f.file_id],episode_key:f.file_id==='a'?'one':'two'}))}
  const labels=groupedFileLabels(files,drama as never)
  assert.equal(labels.get('a')?.title,'第1季 第100集 · 后期工程 · timeline.fcpxml')
  assert.equal(labels.get('b')?.title,'第2季 第100集 · 后期工程 · timeline.fcpxml · 第 1 份')
  assert.equal(labels.get('c')?.title,'第2季 第100集 · 后期工程 · timeline.fcpxml · 第 2 份')
})
