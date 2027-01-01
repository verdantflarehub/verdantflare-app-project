import assert from 'node:assert/strict'
import test from 'node:test'
import { dramaPoster, dramaProgress, dramaSectionCount } from '../src/platform/drama-card.ts'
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
