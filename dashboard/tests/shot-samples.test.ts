import {shotSamples} from '../src/platform/shot-samples.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import {renderer} from './vue-render.ts'
import {shotInputs} from '../src/platform/shot-video.ts'

const id = (n:number) => '01900000-0000-7000-8000-' + String(n).padStart(12,'0')
function sample(category:string) {
  const files = ['frame.png','sample.mp4','import.mp4','project-content.json'].map((path,i)=>({
    file_id:id(10+i),path,content_ref:{version_id:id(20+i),artifact_id:id(30+i),store_id:id(40)}}))
  const name=category==='video'?'board/A':category==='creative_video'?'shot/A':'shot/E/S/A'
  const pin={human:true,value:id(10),file_version:id(20),version:id(60)}
  const row={prompt:{human:true,value:'提灯',version:id(61)},
    candidate:{human:true,value:id(11),file_version:id(21),version:id(62)}}
  const board={[name]:row,[name.replace(/^[^/]+/,'frame')]:{adopted:pin}}
  const project={project_id:id(1),revision_id:id(2),head_revision_id:id(2),can_write:false,
    manifest:{category,files,domain_documents:[{file_id:id(13),document_type:'project-content'}],extensions:{'studio.workbench':board}}}
  Object.assign(row,{generation:{human:true,value:'{}',version:id(63),candidate_inputs:{[id(21)]:shotInputs(project,name,row,pin)}}})
  const shot={key:'A',title:'桥头',overview:'提灯',image_file_id:id(10),reference_file_ids:[],result_file_ids:[],versions:[],selected_versions:[],fields:[],segments:[],file_ids:[],continuity_keys:[],definition_refs:[]}
  const drama={episodes:['E','F'].map(key=>({key,title:key,scenes:[{key:'S',title:'桥边',shots:[{...shot}]}]})),
    globals:[],deliverables:[],usages:[],continuity:[]}
  const content={[category]:category==='ai_short_drama'?drama:category==='video'?{storyboards:[shot],cast:[]}:
    {brief:{},sequences:[],shots:[{key:'A',storyboard_file_id:id(10),take_keys:[],planned_frames:144},{key:'B',planned_frames:144,take_keys:[]}],takes:[]}}
  const reader={project,content,prepareShot:()=>{},file:(key:string)=>files.find(f=>f.file_id===key),media:async (key:string)=>'blob:'+key}
  return {reader,board,files,name,pin,row,drama}
}
for(const [category,component] of [['creative_video','creative/CreativeVideoProject'],['video','video/ShortVideoProject']]){
  test(category+' selection shows only matching clips and keeps a route to the shot',async()=>{
    const {reader,pin}=sample(category)
    const render=()=>renderer().render('components/'+component+'.vue',{reader,tab:'quality'})
    const html=await render()
    assert.match(html,/本镜样片/)
    assert.match(decodeURIComponent(html),new RegExp('target='+(category==='video'?'board':'shot')+'/A'))
    assert.doesNotMatch(html,/0 个候选|第 2 镜|已选用/)
    pin.file_version=id(51)
    assert.match(await render(),/还没有拍摄视频/)
  })
}

test('drama selection wall and detail resolve the same shot without crossing episodes',async()=>{
  const {reader}=sample('ai_short_drama')
  const query={episode:'E',scene:'S',view:'quality',shot:''}
  const props={reader,q:k=>query[k]||'',link:()=>'/projects',shotLink:()=>'/projects',materialLink:()=>'/projects',target:'shot'}
  for(const [component,key] of [['DramaProductionView',''],['DramaShotDetail','A']]){
    query.shot=key
    query.episode='E'
    const render=()=>renderer().render('components/drama/'+component+'.vue',props)
    const html=await render()
    assert.match(html,/本镜样片/)
    assert.doesNotMatch(html,/还没有拍摄视频|尚无镜头结果|已选用/)
    query.episode='F'
    assert.doesNotMatch(await render(),/本镜样片/)
  }
})

test('imported original and previous take keep their labels and exact versions',()=>{
  const {reader,name,row,files}=sample('creative_video')
  const clips=()=>shotSamples(reader.project,reader.content).get(name)
  row.imported_take={human:true,value:id(12),version:id(64),file_version:id(22)}
  assert.deepEqual(clips()?.map(c=>c.label),['本镜样片','最近导入的原片'])
  row.prompt.value='放下灯'
  row.prompt.version=id(67)
  assert.deepEqual(clips()?.map(c=>c.label),['最近导入的原片','上一版视频 · 拍摄要求已修改'])
  files[2].content_ref.version_id=id(68)
  assert.deepEqual(clips()?.map(c=>c.file),[id(11)])
})

test('only the two continuous shots in the original episode share a range clip',()=>{
  const {reader,board,drama}=sample('ai_short_drama')
  const shots=drama.episodes[0].scenes[0].shots
  shots.push({...shots[0],key:'B'})
  board['range/E/S/A/B']={order:{human:true,value:'["A","B"]',version:id(65)},
    generation:{human:true,value:'{}',version:id(66),candidate_inputs:{[id(22)]:'a'.repeat(64)}}}
  const ranges=()=>[...shotSamples(reader.project,reader.content)].filter(([,clips])=>clips.some(c=>c.file===id(12))).map(([key])=>key)
  assert.deepEqual(ranges(),['shot/E/S/A','shot/E/S/B'])
  shots.reverse()
  assert.deepEqual(ranges(),[])
})

test('registered clips respect the production decision and do not resurface as new samples',async()=>{
  const {reader}=sample('creative_video')
  const film=reader.content.creative_video
  const take={key:'one',shot_key:'A',file_id:id(11),status:'rejected'}
  film.shots[0].take_keys.push(take.key)
  film.takes.push(take)
  const render=()=>renderer().render('components/creative/CreativeVideoProject.vue',{reader,tab:'quality'})
  assert.match(await render(),/还没有拍摄视频/)
  take.status='selected'
  const html=await render()
  assert.doesNotMatch(html,/本镜样片/)
  assert.match(html,/已选用/)
  assert.equal(html.match(/<article\b/g)?.length,1)
})

test('one drama sample opens directly in the player, multiple takes wait for a choice',async()=>{
  const {reader,row}=sample('ai_short_drama')
  const query={episode:'E',scene:'S',view:'quality',shot:'A'}
  const props={reader,q:k=>query[k]||'',link:()=>'/projects',shotLink:()=>'/projects',materialLink:()=>'/projects',target:'shot'}
  const render=()=>renderer().render('components/drama/DramaShotDetail.vue',props)
  const one=await render()
  assert.match(one,/data-testid="shot-playback"/)
  assert.doesNotMatch(one,/播放视频|已选用/)
  row.imported_take={human:true,value:id(12),version:id(64),file_version:id(22)}
  const multiple=await render()
  assert.doesNotMatch(multiple,/data-testid="shot-playback"/)
  assert.equal(multiple.match(/class="video-open"/g)?.length,2)
})
