import test from 'node:test'
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {resolve} from 'node:path'
import {renderer} from './vue-render.ts'
import {contentChanges,orderedEdit,verifyEditReadback} from '../src/platform/project-edit.ts'
import {orderedDramaEdit} from '../src/platform/drama-edit.ts'
const id=(n:number)=>'01900000-0000-7000-8000-'+String(n).padStart(12,'0')
const project_id=id(1),revision_id=id(2),commit_id=id(3)
const project={project_id,revision_id,head_revision_id:revision_id,can_write:true,manifest:{name:'片名样例',category:'ai_short_drama',files:[10,11,12,15].map(n=>({file_id:id(n),path:'files/'+n+'.md',content_ref:{store_id:id(100),artifact_id:id(n+20),version_id:id(n+21)}})),domain_documents:[{document_type:'project-content',file_id:id(15)}],asset_refs:[],run_refs:[]}}
const episode={key:'one',title:'第一集',scenes:[{key:'door',title:'门前'}]}
const drama={episodes:[episode],globals:[],usages:[]}
const reader={project,content:{ai_short_drama:drama}}
const path='components/drama/ScoreStart.vue'
test('link a fixed song without serializing the drama and verify the exact cue on readback',async()=>{
 const root=process.env.VERDANTFLARE_DESIGN_ROOT||'../..'
 const raw=JSON.parse(readFileSync(resolve(root,'docs/design/contracts/drafts/examples/ai-short-drama-globals.json'),'utf8'))
 raw.overview='x'.repeat(1024*1024)
 const song={project_id:id(60),revision_id:id(61),song_key:'outro'}
 const cue={kind:'music',key:'end',name:'片尾',music_source:song,file_ids:[],reference_file_ids:[],definition_refs:[],input_global_keys:[],states:[],versions:[],selected_versions:[],generation_record_file_ids:[],review:{state:'unreviewed'},definition_review:{state:'unreviewed'}}
 raw.ai_short_drama.globals.push(cue,{...cue,key:'another',music_source:null})
 const base={project_id,expected_revision_id:revision_id,commit_id}
 const serialized=contentChanges(project,JSON.stringify(raw))
 assert.throws(()=>orderedEdit({...base,changes:serialized}),/超过单次保存/)
 const link={key:'end',...song}
 const req=orderedEdit({...base,changes:{set_score_source:link}})
 assert.ok(JSON.stringify(req).length<512)
 assert.throws(()=>orderedEdit({...base,changes:{...serialized,set_score_source:link}}))
 for(const wrong of [{project_id},{song_key:''},{revision_id:'head'}]){
   assert.throws(()=>orderedEdit({...base,changes:{set_score_source:{...link,...wrong}}}))
 }
 const verify=()=>verifyEditReadback(req,{...project,revision_id:id(50),parent_revision_id:revision_id},async()=>({text:JSON.stringify(raw)}))
 await verify()
 for(const wrong of [{project_id:id(65)},{revision_id:id(66)},{song_key:'intro'}]){
   cue.music_source={...song,...wrong}
   await assert.rejects(verify,/配乐来源回读不一致/)
 }
})
test('global score entry requests existing writable dramas only and links without creating a project',async t=>{
 const requests:any[]=[]
 const view=renderer({read:async(name,args)=>{
  requests.push({name,args})
  return {items:[{name:'可配乐短剧',category:'ai_short_drama',project_id,head_revision_id:revision_id,can_write:true},{name:'只读短剧',category:'ai_short_drama',project_id:id(20),head_revision_id:id(21),can_write:false}]}
 }})
 const picker=await view.mount('components/drama/ScorePicker.vue',{})
 t.after(()=>picker.unmount())
 await picker.click('pick-score-project')
 assert.deepEqual(requests,[{name:'project.list',args:{category:'ai_short_drama',limit:100,require_write:true}}])
 assert.match(picker.html(),/可配乐短剧/)
 assert.doesNotMatch(picker.html(),/只读短剧/)
 assert.ok(picker.html().includes('/ai_short_drama/'+project_id+'/materials/music'))
})
test('read-only and older revisions cannot start a new score',async()=>{
 for (const change of [{can_write:false},{head_revision_id:id(77)}]){
  const html=await renderer().render(path,{reader:{...reader,project:{...project,...change}}})
  assert.doesNotMatch(html,/open-score|新增配乐/)
 }
})
function scoreStorage(t:test.TestContext){
 const data=new Map<string,string>()
 const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
 for(const [key,value] of Object.entries({window:{localStorage:storage,sessionStorage:storage},document:{activeElement:null}})){
  const old=Object.getOwnPropertyDescriptor(globalThis,key)
  Object.defineProperty(globalThis,key,{configurable:true,value})
  t.after(()=>{if(old)Object.defineProperty(globalThis,key,old);else Reflect.deleteProperty(globalThis,key)})
 }
 return data
}
test('readback refusal after adding a cue hides the editor and keeps the receipt',async t=>{
 const data=scoreStorage(t)
 const view=renderer({
  request:async()=>({status:200,data:{project_id,revision_id:id(4),manifest:{project_id}}}),
  read:async()=>{ throw {code:'SESSION_REVOKED'} }
 })
 const panel=await view.mount(path,{reader})
 t.after(panel.unmount)
 await panel.click('open-score')
 await panel.fill('score-name','片头')
 await panel.click('save-score')
 assert.match(panel.html(),/配乐保存权限已变化/)
 assert.doesNotMatch(panel.html(),/片头|查询保存结果|开始配乐/)
 assert.equal(data.size,1)
})
test('a lost save receipt resumes the same cue by submission id, never starts music generation',async t=>{
 scoreStorage(t)
 const calls:any[]=[]
 const view=renderer({request:async args=>{
  calls.push(args)
  if(args.path.endsWith('commit_status'))return {status:404,data:{code:'NOT_FOUND'}}
  throw Error('lost receipt')
 }})
 const first=await view.mount(path,{reader,episode:'one',scene:'door'})
 await first.click('open-score')
 await first.fill('score-name','回乡')
 await first.click('save-score')
 assert.equal(calls.length,1)
 const req=calls[0].body
 assert.deepEqual(req.changes.set_drama_text,{kind:'score',episode:'one',scene:'door',key:'score_'+req.commit_id.replaceAll('-',''),text:'回乡'})
 first.unmount()
 const back=await view.mount(path,{reader})
 await back.click('open-score')
 assert.match(back.html(),/查询保存结果/)
 await back.click('save-score')
 assert.match(back.html(),/重试原提交/)
 await back.click('save-score')
 assert.deepEqual(calls.map(c=>c.path),['/api/v1/project/edit','/api/v1/project/commit_status','/api/v1/project/edit'])
 assert.deepEqual(calls[2].body,req)
 back.unmount()
})
test('score readback verifies the title and exact scope in the new drama revision',async()=>{
 const root=process.env.VERDANTFLARE_DESIGN_ROOT||'../..'
 const raw=JSON.parse(readFileSync(resolve(root,'docs/design/contracts/drafts/examples/ai-short-drama-globals.json'),'utf8'))
 const key='score_'+commit_id.replaceAll('-','')
 const body=raw.ai_short_drama
 const first=body.episodes[0],scene=first.scenes[0]
 body.globals.push({kind:'music',key,name:'归来',file_ids:[],reference_file_ids:[],definition_refs:[],input_global_keys:[],states:[],versions:[],selected_versions:[],generation_record_file_ids:[],review:{state:'unreviewed'},definition_review:{state:'unreviewed'}})
 body.usages??=[]
 body.usages.push({key:'use_'+key,global_key:key,target:{episode_key:first.key,scene_key:scene.key}})
 const edit=orderedDramaEdit({kind:'score',episode:first.key,scene:scene.key,key,text:'归来'})
 const req={project_id,expected_revision_id:revision_id,commit_id,changes:{set_drama_text:edit}}
 const verify=()=>verifyEditReadback(req,{...project,revision_id:id(6),parent_revision_id:revision_id},async()=>({text:JSON.stringify(raw)}))
 await verify()
 delete body.usages.at(-1).target.scene_key
 await assert.rejects(verify,/配乐名称或使用范围/)
 assert.throws(()=>orderedDramaEdit({...edit,episode:undefined}))
})

test('a project without a drama document keeps a readable next step',async()=>{
 const html=await renderer().render(path,{reader:{project,content:null}})
 assert.match(html,/登记剧本后/)
 assert.doesNotMatch(html,/open-score|新增配乐/)
})
test('existing scores are never duplicated inside the add form',async t=>{
 scoreStorage(t)
 const music=[{key:'intro',kind:'music',name:'开场'},{key:'ending',kind:'music',name:'片尾'}]
 const current={project,content:{ai_short_drama:{...drama,globals:music,usages:[{global_key:'intro',target:{episode_key:'one',scene_key:'door'}}]}}}
 const view=renderer()
 const page=await view.mount(path,{reader:current,episode:'one',scene:'door'})
 t.after(()=>page.unmount())
 await page.click('open-score')
 assert.doesNotMatch(page.html(),/开场|片尾|收起配乐|继续配乐/)
 assert.match(page.html(),/score-scene/)
 await page.click('cancel-score')
 assert.match(page.html(),/新增配乐/)
 assert.doesNotMatch(page.html(),/score-name/)
})

for(const reason of ['stale','revoked','unknown'] as const){
 test('a score on an older revision cannot be resubmitted: '+reason,async t=>{
  const data=new Map<string,string>()
  const storage={getItem:(k:string)=>data.get(k)??null,setItem:(k:string,v:string)=>data.set(k,v),removeItem:(k:string)=>data.delete(k)}
  for(const [key,value] of Object.entries({window:{localStorage:storage},document:{activeElement:null}})){
    const previous=Object.getOwnPropertyDescriptor(globalThis,key)
    Object.defineProperty(globalThis,key,{configurable:true,value})
    t.after(()=>{if(previous)Object.defineProperty(globalThis,key,previous);else Reflect.deleteProperty(globalThis,key)})
  }
  const calls:{path:string,body:{commit_id:string}}[]=[]
  const view=renderer({request:async raw=>{
    const req=raw as typeof calls[number]
    calls.push(req)
    if(req.path.endsWith('/edit')) throw Error('interrupted')
    if(reason==='revoked')return {status:403,data:{code:'PERMISSION_DENIED'}}
    return {status:404,data:{code:reason==='stale'?'NOT_FOUND':'UPSTREAM_MISSING'}}
  }})
  const first=await view.mount(path,{reader,episode:'one',scene:'door'})
  await first.click('open-score')
  assert.match(first.html(),/只登记名称和使用范围/)
  await first.fill('score-name','原配乐')
  await first.click('save-score')
  first.unmount()
  const prior=[...data.keys()][0]
  assert.ok(prior)
  let reload=0
  const fresh={...reader,project:{...project,revision_id:id(30),head_revision_id:id(30)}}
  const ui=await view.mount(path,{reader:fresh,onSaved:()=>{reload++}})
  try{
    await ui.click('open-score')
    assert.match(ui.html(),/仅查询原配乐/)
    await ui.click('save-score')
    assert.doesNotMatch(ui.html(),/重试原提交/)
    assert.equal(calls[0].body.commit_id,calls[1].body.commit_id)
    if(reason==='stale'){
      assert.match(ui.html(),/重读项目/)
      await ui.click('save-score')
      assert.equal(reload,1)
      assert.equal(data.has(prior),false)
      assert.ok(data.has(prior+':'+calls[0].body.commit_id))
    }else{
      assert.equal(data.has(prior),true)
      if(reason==='revoked'){
        assert.match(ui.html(),/保存权限已变化/)
        assert.doesNotMatch(ui.html(),/score-name|save-score|open-score/)
      }else assert.match(ui.html(),/查询保存结果/)
    }
    assert.deepEqual(calls.map(c=>c.path),['/api/v1/project/edit','/api/v1/project/commit_status'])
  }finally{ui.unmount()}
 })
}

test('a song selected in a new music workbench can score a drama without a second catalogue', () => {
  const { fixedMusicSource } = renderer().module('platform/project-source.ts')
  const file = { ...project.manifest.files[0], path: 'mix.wav' }
  const selected = { human: true, version: id(72), value: file.file_id, file_version: file.content_ref.version_id }
  const board = {main:{selected}, ['draft/'+id(73)]:{selected}, 'song/end':{selected}}
  const music = { project_id:id(70), revision_id:id(71), head_revision_id:id(80), manifest:{
    name:'潮汐', category:'music', files:[file], domain_documents:[], extensions:{'studio.workbench': board},
  }}
  for (const song_key of ['main', id(73), 'end']) {
    assert.deepEqual(fixedMusicSource(music, null, song_key), {project_id:id(70), revision_id:id(71), song_key})
  }
  for (const bad of [{human:false}, {file_version:id(55)}, {value:id(88)}]) {
    board.main.selected = {...selected,...bad}
    assert.throws(()=>fixedMusicSource(music,null,'main'))
  }
})

test('a colliding workbench key never substitutes another song for a registered reference', () => {
  const { scoreSongs } = renderer().module('platform/project-source.ts')
  const file = { ...project.manifest.files[0], path: 'mix.wav' }
  const selected = { human: true, version: id(72), value: file.file_id, file_version: file.content_ref.version_id }
  const board = { main: { selected }, 'song/main': { title: { human:true, version:id(80), value:'另一首' } } }
  const music = { project_id:id(70), revision_id:id(71), manifest:{
    name:'潮汐', category:'music', files:[file], extensions:{'studio.workbench':board},
  }}
  assert.deepEqual(scoreSongs(music,null),[])
  const content = { music: { songs: [{key:'main', title:'原曲'}] } }
  const entries = scoreSongs(music,content)
  assert.equal(entries.length,1)
  assert.equal(entries[0].title,'原曲')
  assert.equal(entries[0].file,undefined)
  content.music.songs.push({key:'main',title:'同编号'})
  assert.throws(()=>scoreSongs(music,content))
})

test('fixed score returns to the drama cue and hides the old song after access is revoked', async t => {
  const file = { ...project.manifest.files[0], path: 'original.wav' }
  const selected = { human: true, version: id(72), value: file.file_id, file_version: file.content_ref.version_id }
  const source = { key:'project:music:end', name:'片尾', item:'end', purpose:'短剧配乐', category:'music', project_id:id(70), revision_id:id(71), sourceItem:id(73) }
  let revoked = false
  const calls:unknown[]=[]
  const view = renderer({read: async (name,args) => {
    calls.push([name,args])
    if (revoked) throw {status:403}
    return { project_id:id(70), revision_id:id(71), head_revision_id:id(81), manifest:{
      name:'潮汐', category:'music', files:[file], domain_documents:[], extensions:{'studio.workbench':{
        ['draft/'+id(73)]:{selected, title:{human:true,version:id(74),value:'归来'}},
      }},
    }}
  }})
  const path='/ai_short_drama/'+project_id
  const panel=await view.mount('components/ProjectSourceDetail.vue',{source,reader},path+'/references?reference=project:music:end')
  t.after(panel.unmount)
  assert.deepEqual(calls,[['project.open',{project_id:id(70),revision_id:id(71)}]])
  const html=decodeURIComponent(panel.html())
  assert.ok(html.includes(path+'/materials/music/end'))
  assert.ok(html.includes('target=draft/'+id(73)))
  assert.match(html,/打开歌曲最新版/)
  assert.match(html,/归来/)
  view.lifecycle('hidden')
  await panel.settle()
  assert.doesNotMatch(panel.html(),/归来|打开歌曲最新版/)
  revoked=true
  view.lifecycle('active')
  await panel.settle()
  assert.match(panel.html(),/来源不可访问/)
  assert.doesNotMatch(panel.html(),/归来|打开歌曲最新版/)
})

test('only a selected, non-rejected catalog output counts as a fixed score file', () => {
  const { scoreSongs } = renderer().module('platform/project-source.ts')
  const file = { ...project.manifest.files[0], path: 'master.wav' }
  const music = { project_id: id(70), revision_id: id(71), manifest: { name: '潮声', category: 'music', files: [file] } }
  const version = { key: 'mix', review: { state: 'approved' }, file_refs: [{ purpose: 'output', file_id: file.file_id, content_ref: file.content_ref }] }
  const production = { selected_version_key: '', versions: [version] }
  const content = { music: { songs: [{ key: 'song', title: '片头', production }] } }
  const selected = () => scoreSongs(music, content)[0].file
  assert.equal(selected(), undefined)
  production.selected_version_key = 'mix'
  assert.equal(selected(), file.file_id)
  version.review.state = 'rejected'
  assert.equal(selected(), undefined)
})
