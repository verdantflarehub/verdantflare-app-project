import assert from 'node:assert/strict'
import test from 'node:test'
import { cardMovie, dramaPoster, dramaProgress, dramaSectionCount } from '../src/platform/drama-card.ts'
import { renderer } from './vue-render.ts'

const ep=(key:string)=>({key,scenes:[{shots:[{image_file_id:'frame'}]}]})
const empty={globals:[],episodes:[],continuity:[],deliverables:[]}
test('drama cards use per-episode evidence instead of counting files or candidates as finished films',()=>{
  const episodes=Array.from({length:100},(_,i)=>ep(String(i)))
  const body={...empty,episodes}
  assert.equal(dramaProgress(body,[]),'已有分镜 100 / 100 镜')
  Object.assign(episodes[0].scenes[0].shots[0],{selected_result_file_id:'selected'})
  assert.equal(dramaProgress(body,[]),'已选用 1 / 100 镜')
  const files=[0,1,2].map(i=>({file_id:'film'+i,role:'deliverable',path:'deliverables/master/c'+i+'/master.mp4'}))
  const deliverables=files.map((file,i)=>({key:'upload_c'+i,file_ids:[file.file_id],episode_key:i===2?null:'1'}))
  Object.assign(episodes[1],{output_file_id:'film0'})
  assert.equal(dramaProgress({...body,deliverables},files),'成片 1 / 100 集')
  assert.equal(dramaSectionCount(body,'location'),'0 处 · 100 场')
  assert.equal(dramaProgress(undefined,[]),'尚未添加内容')
})
test('versioned boards and keyframes count once per shot and keep the selected image for the poster',()=>{
 const files=[{file_id:'f',path:'shot.png'},{file_id:'k',path:'keyframe.jpg'}]
 const board={key:'b',purpose:'storyboard',file_refs:[{file_id:'f',purpose:'image'}]}
 const keyframe={key:'k',purpose:'keyframe',file_refs:[{file_id:'k',purpose:'image'}]}
 const shot={versions:[board,keyframe],selected_versions:[{purpose:'storyboard',version_key:'b'}]}
 const shots=[shot,{...shot,image_file_id:'f'},{versions:[{...board,purpose:'segment_video'}]},{versions:[]}]
 const body={...empty,episodes:[{scenes:[{shots}]}]}
 assert.equal(dramaProgress(body,files),'已有分镜 2 / 4 镜')
 assert.deepEqual(dramaPoster({ai_short_drama:body},files),{file:'f',source:'分镜'})
 assert.equal(dramaProgress({...empty,episodes:[{scenes:[{shots:[shot]}]}]},[]),'计划 1 镜')
 assert.deepEqual(dramaPoster({ai_short_drama:body,cover_placeholder:true},files),{file:null,source:''})
})
test('explicit cover removal wins, then current storyboard pictures, never a character portrait',()=>{
  const body={...empty,episodes:[ep('one')],globals:[{kind:'character',
    selected_versions:[{state_key:'adult',version_key:'v'}],
    versions:[{key:'v',state_key:'adult',file_refs:[{purpose:'image',file_id:'portrait'}]}]}]}
  const files=[{file_id:'frame',path:'frame.png'},{file_id:'portrait',path:'portrait.jpg'}]
  const content={ai_short_drama:body}
  assert.deepEqual(dramaPoster(content,files),{file:'frame',source:'分镜'})
  assert.equal(dramaPoster({...content,cover_placeholder:true},files).file,null)
  assert.equal(dramaPoster({...content,cover_file_id:'poster'},files).file,'poster')
  body.globals[0].selected_versions[0].state_key='child'
  assert.deepEqual(dramaPoster(content,files),{file:'frame',source:'分镜'})
  assert.equal(dramaPoster(content,[]).file,null)
})
test('drama card only opens its fixed revision once in view and suppresses outdated counts', async t=>{
  const old=Object.getOwnPropertyDescriptor(globalThis,'IntersectionObserver')
  const seen:unknown[]=[]
  Object.defineProperty(globalThis,'IntersectionObserver',{configurable:true,value:class{
    notify:Function; constructor(notify:Function){this.notify=notify}
    observe(target:unknown){this.notify([{target,isIntersecting:true,intersectionRect:{width:1,height:1}}])}
    unobserve(){} disconnect(){}
  }})
  t.after(()=>{if(old)Object.defineProperty(globalThis,'IntersectionObserver',old);else Reflect.deleteProperty(globalThis,'IntersectionObserver')})
  const id='01900000-0000-7000-8000-000000000001'
  const project={project_id:id,head_revision_id:id,category:'ai_short_drama',name:'影片'}
  let head=id
  const view=renderer({read:async(name,args)=>{
    seen.push([name,args])
    return {...project,revision_id:id,head_revision_id:head,manifest:{...project,files:[],domain_documents:[]}}
  }})
  const page=await view.mount('components/ProjectCover.vue',{project})
  assert.match(page.html(),/尚未添加内容/)
  assert.deepEqual(seen,[['project.open',{project_id:id,revision_id:id}]])
  page.unmount()
  head=id.replace(/1$/,'2')
  const newer=await view.mount('components/ProjectCover.vue',{project})
  assert.match(newer.html(),/项目已更新/)
  assert.doesNotMatch(newer.html(),/尚未添加内容/)
  newer.unmount()
})
test('automatic covers use the displayed output or the project’s own images, never process data or MV artwork',()=>{
  const files=['photo','other','record','mv'].map(file_id=>({file_id,path:file_id+'.png'}))
  const output=(key:string)=>({key,file_refs:[{purpose:'record',file_id:'record'},{purpose:'output',file_id:key}]})
  const image={works:[{display_version_key:'photo',versions:[output('other'),output('photo')]}]}
  assert.equal(dramaPoster({image},files).file,'photo')
  assert.equal(dramaPoster({music:{songs:[{image_file_id:'photo'}],mvs:[{image_file_id:'mv'}]}},files).file,'photo')
  assert.equal(dramaPoster({creative_video:{shots:[{storyboard_file_id:'photo'}]}},files).file,'photo')
  assert.equal(dramaPoster({music:{songs:[],mvs:[{image_file_id:'mv'}]}},files).file,null)
})

test('card movie uses one formal shot, never a poster, ordinary reference, stale revision or ambiguous result',()=>{
  const files=['ref','a','b'].map(file_id=>({file_id,path:file_id+'.mp4',content_ref:{version_id:file_id}}))
  const project={project_id:'p',revision_id:'v',head_revision_id:'v',manifest:{category:'ai_short_drama',files}}
  const first={key:'SH003',title:'送船',reference_file_ids:['ref'],result_file_ids:[]}
  const second={...first,title:'提灯',result_file_ids:['a']}
  const body={episodes:[first,second].map((shot,i)=>({key:'E'+i,scenes:[{key:'S',shots:[shot]}]}))}
  const read=()=>cardMovie(body,project)
  assert.deepEqual(read(),{key:'shot/E1/S/SH003',label:'最新视频 · 第 2 集 · 提灯'})
  second.run_ref={service_id:'video',run_id:'vec-20270101054423-0385'}
  assert.equal(read()?.label,'本镜视频 · 第 2 集 · 提灯')
  first.run_ref=second.run_ref
  assert.equal(read(),undefined)
  delete first.run_ref
  delete second.run_ref
  first.result_file_ids=['b']
  assert.equal(read(),undefined)
  first.result_file_ids=[]
  second.result_file_ids=['a','b']
  assert.equal(read()?.label,'本镜视频 · 第 2 集 · 提灯')
  second.result_file_ids=[]
  assert.equal(read(),undefined)
  second.result_file_ids=['a']
  second.review={state:'rejected'}
  assert.equal(read(),undefined)
  delete second.review
  project.head_revision_id='new'
  assert.equal(read(),undefined)
})

test('card reuses only the same open project and revision for a verified task, never a task id alone',()=>{
  const run={service_id:'video',run_id:'vec-20270101054423-0385'}
  const other={...run,run_id:'vec-20270101054422-0385'}
  const project={project_id:'p',revision_id:'v',head_revision_id:'v',manifest:{category:'ai_short_drama',files:[],run_refs:[other,run]}}
  const shots=[other,run].map((run_ref,i)=>({key:'SH00'+i,title:'归来'+i,run_ref}))
  const body={episodes:[{key:'E',scenes:[{key:'S',shots}]}]}
  const hint={project:'p',revision:'v',run:run.run_id}
  assert.equal(cardMovie(body,project),undefined)
  assert.equal(cardMovie(body,project,{...hint,project:'x'}),undefined)
  assert.equal(cardMovie(body,project,{...hint,revision:'old'}),undefined)
  assert.deepEqual(cardMovie(body,project,hint),{key:'shot/E/S/SH001',label:'最新视频 · 第 1 集 · 归来1'})
  shots[0].run_ref=run
  assert.equal(cardMovie(body,project,hint),undefined)
  shots[0].run_ref=other
  project.manifest.run_refs.push(run)
  assert.equal(cardMovie(body,project,hint),undefined)
})

test('the original shortcut requires a matching imported movie version and never claims a producer date',()=>{
  const pin={human:true,value:'a',version:'01900000-0000-7000-8000-000000000002',file_version:'01900000-0000-7000-8000-000000000003'}
  const key='shot/E/S/A'
  const files=[{file_id:'a',path:'a.mp4',content_ref:{version_id:pin.file_version}}]
  const project={project_id:'p',revision_id:'v',head_revision_id:'v',manifest:{category:'ai_short_drama',files,extensions:{'studio.workbench':{[key]:{imported_take:pin}}}}}
  const body={episodes:[{key:'E',scenes:[{key:'S',shots:[{key:'A',title:'长桥'}]}]}]}
  assert.deepEqual(cardMovie(body,project),{key,label:'导入原片 · 第 1 集 · 长桥'})
  files[0].content_ref.version_id='other'
  assert.equal(cardMovie(body,project),undefined)
})

test('automatic drama cover prefers a representative frame over details, rejected shots and unselected drafts',()=>{
  const shots=[
    {title:'眼睛大特写',image_file_id:'detail'},
    {title:'全景',image_file_id:'rejected',review:{state:'rejected'}},
    {title:'全景',image_file_id:'draft',versions:[{key:'v',purpose:'storyboard',review:{state:'in_review'},file_refs:[{purpose:'image',file_id:'draft'}]}]},
    {title:'夜路',image_file_id:'plain'},
    {title:'渡口',overview:'双人中景',image_file_id:'two'},
    {title:'长街远景',image_file_id:'wide'},
  ]
  const files=['detail','rejected','draft','plain','two','wide'].map(file_id=>({file_id,path:file_id+'.jpg'}))
  const content={ai_short_drama:{...empty,episodes:[{scenes:[{shots}]}]}}
  assert.equal(dramaPoster(content,files).file,'two')
  assert.equal(dramaPoster({...content,cover_file_id:'detail'},files).file,'detail')
  assert.equal(dramaPoster({...content,cover_placeholder:true},files).file,null)
  shots.splice(3)
  assert.equal(dramaPoster(content,files).file,null)
})
test('selected boards outrank old stills and explicit approved posters outrank boards',()=>{
  const files=['old','new','poster'].map(file_id=>({file_id,path:file_id+'.jpg'}))
  const shot={image_file_id:'old',versions:[{key:'v',purpose:'storyboard',file_refs:[{purpose:'image',file_id:'new'}]}],selected_versions:[{version_key:'v',purpose:'storyboard'}]}
  const poster={title:'正式海报',selected_version_key:'ok',versions:[{key:'ok',file_refs:[{purpose:'image',file_id:'poster'}]}]}
  const body={...empty,episodes:[{scenes:[{shots:[shot]}]}]}
  assert.equal(dramaPoster({ai_short_drama:body},files).file,'new')
  assert.equal(dramaPoster({ai_short_drama:{...body,deliverables:[poster]}},files).file,'poster')
  assert.equal(dramaPoster({ai_short_drama:{...body,deliverables:[{...poster,review:{state:'rejected'}}]}},files).file,'new')
})
test('creative, legacy film and music covers ignore masks, unadopted previews and explicit detail views',()=>{
  const files=['mask','detail','full'].map(file_id=>({file_id,path:file_id==='mask'?'workbench/mask/1.png':file_id+'.jpg'}))
  const rows=[{image_file_id:'mask'},{title:'局部特写',image_file_id:'detail'},{title:'双人全景',image_file_id:'full'}]
  assert.equal(dramaPoster({video:{storyboards:rows}},files).file,'full')
  assert.equal(dramaPoster({creative_video:{shots:[{storyboard_file_id:'mask'},{storyboard_file_id:'full'}]}},files).file,'full')
  assert.equal(dramaPoster({music:{songs:[{image_file_id:'mask'}],mvs:[{image_file_id:'full'}]}},files).file,null)
})

test('a legacy current storyboard is still usable when its original file is also indexed as a version',()=>{
  const files=['original','candidate'].map(file_id=>({file_id,path:file_id+'.png'}))
  const version=(key:string,state='unreviewed',purpose='storyboard')=>({
    key,purpose:'storyboard',review:{state},file_refs:[{purpose,file_id:key}],
  })
  const poster=(original:string|null,v=version('original'))=>{
    const shot={title:'驮队远景',image_file_id:original,versions:[version('candidate'),v],selected_versions:[]}
    return dramaPoster({ai_short_drama:{...empty,episodes:[{scenes:[{shots:[shot]}]}]}},files).file
  }
  assert.equal(poster('original'),'original')
  assert.equal(poster(null),null)
  assert.equal(poster('original',version('original','rejected')),null)
  assert.equal(poster('original',version('original','in_review')),null)
  assert.equal(poster('original',version('original','unreviewed','preview')),null)
})
