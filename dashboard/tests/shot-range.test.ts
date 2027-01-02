import { orderedEdit, editHash } from '../src/platform/project-edit.ts'
import test from 'node:test'
import assert from 'node:assert/strict'
import { rangeChanges, fixedFrame, shotRange, throughShot } from '../src/platform/shot-range.ts'
import { frameRegion, readFrameRegion } from '../src/platform/frame-region.ts'
import { mediaKind,orderWorkbench,workObjects,previewSelectable,previewInputsFor } from '../src/platform/workbench.ts'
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
test('frame choice pins exactly one episode, scene, shot and image version',async()=>{
  const {shots,project,drama,work}=fixture()
  const object='frame/e/s/b'
  const op={file_id:id(7),version_id:id(8),object}
  const request={project_id:id(1),expected_revision_id:id(2),commit_id:id(3),changes:{set_shot_frame:op}}
  const ordered=orderedEdit(request)
  assert.deepEqual(Object.keys(ordered.changes.set_shot_frame),['object','file_id','version_id'])
  assert.equal(await editHash(request),await editHash(ordered))
  for(const bad of [{object:'frame/s/b'},{object:'shot/e/s/b'},{version_id:''},{path:'direct.png'}])
    assert.throws(()=>orderedEdit({...request,changes:{set_shot_frame:{...op,...bad}}}))
  assert.throws(()=>orderedEdit({...request,changes:{...request.changes,workbench:[]}}))
  assert.equal(fixedFrame(shots[1]),false)
  shots[1].selected_versions.push({purpose:'keyframe',version_key:'v'})
  assert.equal(fixedFrame(shots[1]),true)
  const row=work[object]={prompt:{value:'风灯移到右侧',human:true,version:id(4)}}
  project.manifest.files.push({file_id:id(7),path:'workbench/candidate/frame.png',content_ref:{version_id:id(8)}})
  row.generation={candidate_inputs:{[id(8)]:previewInputsFor(project,row)}}
  assert.equal(workObjects({ai_short_drama:drama},work,'镜头').length,3)
  assert.equal(previewSelectable(project,work,object,id(7)),true)
  row.prompt.version=id(5)
  assert.equal(previewSelectable(project,work,object,id(7)),false)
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
    shotLink:()=>'/projects',link:()=>'/projects',materialLink:()=>'/projects',onUpdated:reader=>{assert.equal(reader.project.revision_id,id(3));saved++;reader.dispose()}
  })
  const view=await show(project,'')
  t.after(()=>view.unmount())
  assert.doesNotMatch(view.html(),/修改画面|frame-prompt/)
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

test('only a frame may attach its own upload without a generation task',()=>{
  const op={object:'frame/e/s/b',action:'attach',field:'upload',value:'vfa1_'+id(4),sha256:'a'.repeat(64)}
  assert.deepEqual(orderWorkbench([op]),[op])
  for(const change of [{object:'main'},{object:'shot/e/s/b'},{object:'frame/s/b'},{task_id:'some-task'},{field:'candidate'},{sha256:'wrong'}])
    assert.throws(()=>orderWorkbench([{...op,...change}]))
})

test('models must accept the original and the guide together and show which operation will run',async t=>{
  const {project}=fixture()
  project.manifest.files.push({file_id:id(3),path:'original.png',content_ref:{version_id:id(4)}})
  const fields={prompt:{value:'只改灯罩'},reference:{value:id(3),file_version:id(4)},guide:{value:id(5)}}
  for(const [edit,maxImages,expect] of [[1,1,'不支持'],[2,1,'原图编辑'],[1,2,'参考生成']]){
    const ui=renderer({capability:async()=>[{
      label:'分镜测试',path:'sample',model:'sample',mode:'generate',personalBlockers:[],
      edit:{max:edit},maxImages,aspectRatios:['16:9'],resolutions:[],qualityProfiles:[]
    }]})
    const view=await ui.mount('components/WorkbenchGeneration.vue',{project,medium:'image',object:'frame/e/s/b',fields,disabled:false})
    t.after(()=>view.unmount())
    if(expect==='不支持'){
      assert.match(view.html(),/没有支持两张图片的模型/)
      assert.doesNotMatch(view.html(),/data-testid="generate"/)
    }else{
      assert.ok(view.html().includes(expect))
      assert.equal(view.html().includes('其他部分也可能变化'),expect==='参考生成')
    }
  }
})

test('dragging in either direction uses source pixels and never selects the whole image',()=>{
  const a={x:.125,y:.25}, b={x:.375,y:.75}
  const r={width:960,height:540,x:120,y:135,w:240,h:270}
  assert.deepEqual(frameRegion(960,540,a,b),r)
  assert.deepEqual(frameRegion(960,540,b,a),r)
  assert.deepEqual(readFrameRegion(JSON.stringify(r)),r)
  assert.deepEqual(frameRegion(960,540,b,{x:-1,y:1.2}),{...r,x:0,y:405,w:360,h:135})
  assert.equal(frameRegion(960,540,a,a),undefined)
  assert.equal(frameRegion(960,540,{x:0,y:0},{x:1,y:1}),undefined)
  assert.equal(frameRegion(10000,10000,b,a),undefined)
  for(const bad of [{x:-1},{w:900},{h:0},{x:undefined},{y:2.5}])
    assert.equal(readFrameRegion(JSON.stringify({...r,...bad})),undefined)
  assert.equal(mediaKind('workbench/mask/selection.png'),'file')
})

test('a selected region requires a supporting model, a valid box and a separate guide',async t=>{
  const {project}=fixture()
  project.manifest.files.push({file_id:id(3),path:'original.png',content_ref:{version_id:id(4)}})
  for(const [inpaint,selectionValid,guide] of [[false,true,true],[true,false,true],[true,true,false],[true,true,true]]){
    const ui=renderer({capability:async()=>[{
      label:'分镜测试',path:'sample',model:'sample',mode:'generate',personalBlockers:[],
      edit:{max:2},maxImages:2,inpaint,aspectRatios:['16:9'],resolutions:[],qualityProfiles:[]
    }]})
    const fields={prompt:{value:'只改灯罩'},reference:{value:id(3),file_version:id(4)},
      region:{value:'{"width":960,"height":540,"x":120,"y":135,"w":240,"h":270}'},guide:{value:guide?id(5):''}}
    const view=await ui.mount('components/WorkbenchGeneration.vue',{project,medium:'image',object:'frame/e/s/b',
      fields,disabled:false,selecting:true,selectionValid})
    t.after(()=>view.unmount())
    assert.doesNotMatch(view.html(),/原图编辑|参考生成/)
    const button=view.html().match(/<button[^>]*data-testid="generate"[^>]*>/)
    if(!inpaint){
      assert.match(view.html(),/选区已保留/)
      assert.equal(button,null)
    }else{
      assert.match(view.html(),/局部重绘/)
      assert.ok(button)
      assert.equal(button[0].includes('disabled'),!selectionValid||!guide)
    }
  }
})

test('board search shows only the matching draft and never edits an unrelated original',async t=>{
  const {drama,project,shots}=fixture()
  const shot=shots[1]
  const file=(n,role='image')=>{
    project.manifest.files.push({file_id:id(n),path:n+(role==='prompt'?'.txt':'.png'),role})
    return id(n)
  }
  shot.image_file_id=file(10)
  shot.versions=[
    {key:'early',label:'初稿',purpose:'storyboard',file_refs:[],generation_record_file_ids:[file(11,'prompt')]},
    {key:'later',label:'后稿',purpose:'storyboard',file_refs:[],generation_record_file_ids:[]}
  ]
  const ui=renderer()
  const render=async find=>{
    const view=await ui.mount('components/drama/DramaProductionView.vue',{
      reader:{project,content:{ai_short_drama:drama}},q:key=>({view:'boards',episode:'e',scene:'s',shot:'b',find})[key]||'',
      shotLink:()=>'/projects',link:()=>'/projects',materialLink:()=>'/projects'
    })
    t.after(()=>view.unmount())
    return view.html()
  }
  assert.match(await render('接绳'),/画第一张分镜图/)
  assert.doesNotMatch(await render('接绳 初稿 提示词'),/修改画面/)
  assert.doesNotMatch(await render('接绳 后稿 提示词'),/board-version/)
  shot.versions[0].file_refs=[{purpose:'image',file_id:file(12)}]
  shot.versions[1].file_refs=[{purpose:'image',file_id:file(13)}]
  shot.selected_versions=[{purpose:'storyboard',version_key:'later'}]
  const old=await render('接绳 初稿 提示词')
  assert.match(old,/正在查看 · 未选用 · 初稿/)
  assert.match(old,/本版提示词/)
  assert.doesNotMatch(old,/修改画面/)
  assert.match(await render('接绳'),/当前选用 · 后稿/)
})

test('a user-picked board stays visible after a candidate arrives, including a range opened from a version search',async t=>{
  const {drama,project,work,shots}=fixture()
  const files=['chosen','draft'].map((name,i)=>({file_id:id(20+i),path:name+'.png',content_ref:{version_id:id(30+i)}}))
  project.manifest.files=files
  for(const shot of shots.slice(1)){
    shot.versions=[{key:'new',purpose:'storyboard',label:'逆光版',generation_record_file_ids:[],
      file_refs:[{purpose:'image',file_id:files[1].file_id,content_ref:files[1].content_ref}]}]
  }
  shots[1].image_file_id=files[0].file_id
  work['frame/e/s/b']={adopted:{value:id(20),human:true,version:id(8),file_version:id(30)}}
  const before=JSON.stringify({drama,project})
  const show=async(find='',shot='b')=>{
    const page=await renderer().mount('components/drama/DramaProductionView.vue',{
      reader:{project,content:{ai_short_drama:drama},thumbnail:async file=>'blob:'+file,media:async file=>'blob:'+file},
      q:key=>({view:'boards',episode:'e',scene:'s',shot,find})[key]||'',
      shotLink:()=>'/projects',link:()=>'/projects',materialLink:()=>'/projects'
    })
    t.after(page.unmount)
    return page
  }
  const normal=await show()
  assert.match(normal.html(),/拍摄用图/)
  assert.doesNotMatch(normal.html(),/正在查看 · 未选用/)
  const search=await show('逆光版')
  assert.match(search.html(),/正在查看 · 未选用/)
  assert.doesNotMatch(search.html(),/data-testid="change-frame"|本镜分镜图已换/)
  const wall=await show('逆光版','')
  await wall.click('range-toggle')
  await wall.click('pick-s-a')
  await wall.click('pick-s-b')
  await wall.click('prepare-range')
  const group=wall.html().split('aria-label="合并拍摄"').at(-1)
  assert.equal(group.match(/class="project-media/g)?.length,1)
  assert.equal(JSON.stringify({drama,project}),before)
  work['frame/e/s/b'].adopted.file_version=id(99)
  const stale=await show()
  assert.doesNotMatch(stale.html(),/data-testid="change-frame"|本镜分镜图已换|正在查看 · 未选用/)
  assert.match(stale.html(),/核对选用/)
})

test('opening shooting shows the saved board while a deep link still opens the specified production version',async t=>{
  const {drama,project,work,shots}=fixture()
  shots[1].continuity_keys=[]
  const files=['original','candidate'].map((name,i)=>({file_id:id(20+i),path:name+'.png',content_ref:{version_id:id(30+i)}}))
  project.manifest.files=files
  shots[1].image_file_id=files[0].file_id
  shots[1].versions=[{key:'new',purpose:'storyboard',label:'新稿',generation_record_file_ids:[],review:{state:'unreviewed'},
    file_refs:[{purpose:'image',file_id:files[1].file_id,content_ref:files[1].content_ref}]}]
  work['frame/e/s/b']={adopted:{value:id(20),human:true,version:id(8),file_version:id(30)}}
  const reader={project,content:{ai_short_drama:drama},file:key=>files.find(f=>f.file_id===key),
    thumbnail:async file=>'blob:'+file,media:async file=>'blob:'+file}
  const show=async(version='')=>{
    const page=await renderer().mount('components/drama/DramaShotDetail.vue',{
      reader,q:key=>({episode:'e',scene:'s',shot:'b',version})[key]||'',target:'b',
      link:()=>'/projects',materialLink:()=>'/projects'
    },'/ai_short_drama/'+id(1)+'/production/shots/e/s/b'+(version?'?version='+version:''))
    t.after(page.unmount)
    return page.html()
  }
  const current=await show()
  assert.match(current,/本镜分镜图 · 已选用/)
  assert.doesNotMatch(current,/未选用候选/)
  const draft=await show('new')
  assert.match(draft,/新稿[^]*未选用候选/)
  assert.doesNotMatch(draft,/本镜分镜图 · 已选用/)
  work['frame/e/s/b'].adopted.file_version=id(99)
  assert.match(await show(),/本镜分镜图不可用/)
})

test('combined handoff pins current frames in story order, flags absent choices and refuses a locked project', async t=>{
  const {project,work,drama,shots}=fixture()
  const previous=globalThis.window, clipboard=Object.getOwnPropertyDescriptor(navigator,'clipboard')
  const copied:string[]=[]
  globalThis.window={localStorage:{getItem:()=>null}}
  Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>copied.push(text)}})
  t.after(()=>{
    globalThis.window=previous
    if(clipboard)Object.defineProperty(navigator,'clipboard',clipboard)
    else Reflect.deleteProperty(navigator,'clipboard')
  })
  const files=['chosen','unselected'].map((name,i)=>({file_id:id(20+i),path:name+'.png',
    content_ref:{version_id:id(30+i),store_id:id(31+i),artifact_id:id(41+i)}}))
  project.manifest.files=files
  shots[0].image_file_id=shots[1].image_file_id=files[0].file_id
  work['frame/e/s/b']={adopted:{value:id(20),human:true,version:id(8),file_version:id(30)}}
  shots[2].versions=[{key:'draft',purpose:'storyboard',label:'未选用',file_refs:[
    {purpose:'image',file_id:id(21),content_ref:files[1].content_ref}]}]
  work['range/e/s/x/a']={order:{value:'["x","b","a"]',version:id(9),human:true},requirement:{value:'风灯最后灭',version:id(9),human:true}}
  let head=project
  const ui=renderer({read:async(name,args)=>{
    assert.equal(name,'project.open')
    assert.deepEqual(args,{project_id:id(1)})
    return head
  }})
  const range=shotRange(drama,'e',choose('a','b','x'),work)
  const view=await ui.mount('components/drama/ShotPreparation.vue',{reader:{project,content:{ai_short_drama:drama}},range})
  t.after(view.unmount)
  await view.click('copy-range')
  assert.equal(copied.length,1)
  const scope=JSON.parse(copied[0].split('合拍范围 ')[1].split('\n')[0])
  assert.deepEqual(scope.shot_keys,['x','b','a'])
  assert.equal(scope.input_revision_id,id(2))
  assert.deepEqual(scope.inputs,[{file_id:id(20),version_id:id(30),purpose:'x、b 现用画面'}])
  assert.match(copied[0],/缺少现用画面：a/)
  assert.doesNotMatch(copied[0],new RegExp(id(31)))
  head=structuredClone(project)
  head.manifest.files[0].content_ref.version_id=id(99)
  await view.click('copy-range')
  assert.equal(copied.length,1)
  head={...project,production_phase:'locked'}
  await view.click('copy-range')
  assert.equal(copied.length,1)
  head={...project,head_revision_id:id(99)}
  await view.click('copy-range')
  assert.equal(copied.length,1)
})

test('reopening an interrupted combined edit shows the original request before retry',async t=>{
  const old=globalThis.window, doc=globalThis.document, data=new Map()
  globalThis.document={activeElement:null}
  globalThis.window={localStorage:{getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}}
  t.after(()=>{globalThis.window=old;globalThis.document=doc})
  const {project,drama,work}=fixture()
  const requests=[]
  const ui=renderer({request:async ({path,body})=>{
    requests.push([path,body.commit_id])
    return path.endsWith('/commit_status')?{status:404,data:{code:'NOT_FOUND'}}:{status:503,data:{}}
  }})
  const show=()=>ui.mount('components/drama/ShotPreparation.vue',{
    reader:{project},range:shotRange(drama,'e',choose('b','a'),work),
  })
  const first=await show()
  await first.fill('range-note','灯灭后再松绳')
  await first.click('save-preparation')
  first.unmount()
  const reopened=await show()
  t.after(reopened.unmount)
  assert.match(reopened.html(),/查询保存结果/)
  assert.match(reopened.html(),/data-testid="range-note" readonly="true"/)
  assert.equal(reopened.inputValue('range-note'),'灯灭后再松绳')
  assert.doesNotMatch(reopened.html(),/复制 VF 委托/)
  await reopened.click('save-preparation')
  assert.match(reopened.html(),/重试原单/)
  assert.equal(reopened.inputValue('range-note'),'灯灭后再松绳')
  assert.deepEqual(requests.map(r=>r[0]),['/api/v1/project/edit','/api/v1/project/commit_status'])
  await reopened.click('save-preparation')
  assert.equal(requests.length,3)
  assert.equal(new Set(requests.map(r=>r[1])).size,1)
})

test('combined handoff pins each effective look once, keeps manual text and stops on a changed file',async t=>{
  const {project,work,drama,shots}=fixture()
  const previous=globalThis.window, clipboard=Object.getOwnPropertyDescriptor(navigator,'clipboard')
  const copied:string[]=[]
  globalThis.window={localStorage:{getItem:()=>null}}
  Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>copied.push(text)}})
  t.after(()=>{
    globalThis.window=previous
    if(clipboard)Object.defineProperty(navigator,'clipboard',clipboard)
    else Reflect.deleteProperty(navigator,'clipboard')
  })
  const files=project.manifest.files=['shared','manual','coat','draft','rejected'].map((name,i)=>({
    file_id:id(20+i),path:name+'.png',content_ref:{version_id:id(30+i),store_id:id(40+i),artifact_id:id(50+i)}
  }))
  const version=i=>({key:'v'+i,state_key:'day',label:'版本'+i,review:{state:i===4?'rejected':'unreviewed'},
    file_refs:[{purpose:'image',file_id:files[i].file_id,content_ref:files[i].content_ref}]})
  const global=(key,kind,indices)=>({key,kind,name:key,states:[{key:'day',name:'白天'}],versions:indices.map(version),
    selected_versions:[{state_key:'day',purpose:'image',version_key:'v'+indices[0]}]})
  drama.globals=[global('江舟','character',[0,1,3]),global('外衣','wardrobe',[2,4])]
  const use=(global_key,shot_key,version_key,extra={})=>({global_key,state_key:'day',version_key,human:!!shot_key,
    target:{episode_key:'e',scene_key:'s',shot_key},...extra})
  drama.usages=[use('江舟'),use('外衣'),use('江舟','b','v1'),use('外衣','b',null),
    use('江舟','a',null),use('外衣','a','v4'),use('外衣','a','v2',{segment:{label:'片尾'}})]
  shots[0].image_file_id=files[0].file_id
  work['range/e/s/x/a']={order:{value:'["x","b","a"]',version:id(9),human:true},requirement:{value:'保留手写',version:id(9),human:true}}
  const head=structuredClone(project)
  const ui=renderer({read:async()=>head})
  const range=shotRange(drama,'e',choose('a','b','x'),work)
  const view=await ui.mount('components/drama/ShotPreparation.vue',{reader:{project,content:{ai_short_drama:drama}},range})
  t.after(view.unmount)
  await view.click('copy-range')
  assert.equal(copied.length,1)
  const scope=JSON.parse(copied[0].split('合拍范围 ')[1].split('\n')[0])
  assert.deepEqual(scope.inputs,[
    {file_id:id(20),version_id:id(30),purpose:'x 现用画面；x 人物 江舟'},
    {file_id:id(22),version_id:id(32),purpose:'x 服装 外衣；a 服装 外衣 · 片尾'},
    {file_id:id(21),version_id:id(31),purpose:'b 人物 江舟'}
  ])
  head.manifest.files[1].content_ref.version_id=id(99)
  await view.click('copy-range')
  assert.equal(copied.length,1)
  assert.equal(view.inputValue('range-note'),'保留手写')
  assert.match(view.html(),/造型.*变化/)
})

test('a supplied storyboard can be confirmed once without changing images or taking over an existing choice', async t=>{
  const prev=globalThis.window, data=new Map()
  globalThis.window={localStorage:{getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}}
  t.after(()=>{globalThis.window=prev})
  for(const category of ['creative_video','video','ai_short_drama']){
    const {shots,project,drama,work}=fixture()
    const file=id(15),version=id(16)
    const single=category!=='ai_short_drama'
    const key=single?'frame/b':'frame/e/s/b'
    const shot=shots[1]
    shot.image_file_id=file
    const content={ai_short_drama:drama,creative_video:{shots:[{key:'b',storyboard_file_id:file,take_keys:[]}]},video:{storyboards:[shot]}}
    project.manifest.category=category
    project.manifest.domain_documents.push({document_type:'project-content',file_id:id(12)})
    project.manifest.files.push({file_id:id(12),path:'project-content.json',content_ref:{version_id:id(13)}},{file_id:file,path:'boards/b.png',content_ref:{version_id:version}})
    let sent
    const show=async()=>{
      const ui=renderer({request:async({body})=>{sent=body.changes;return {status:409,data:{}}}})
      const reader={project,content:{[category]:content[category]},thumbnail:async()=>'blob:original'}
      if(single)return ui.mount('components/creative/FilmBoardDetail.vue',{reader,shot:'b',title:'接绳',adopted:file})
      return ui.mount('components/drama/DramaProductionView.vue',{
        reader,q:k=>({view:'boards',episode:'e',scene:'s',shot:'b'})[k]||'',
        shotLink:()=>'/projects',link:()=>'/projects',materialLink:()=>'/projects'
      })
    }
    const view=await show()
    try {
      assert.match(view.html(),/本镜原图/)
      assert.match(view.html(),/用这张分镜图/)
      await view.click('save-preparation')
      await view.settle(10)
      assert.deepEqual(sent,{set_shot_frame:{object:key,file_id:file,version_id:version}})
    }finally{view.unmount();data.clear()}
    for(const setup of [
      ()=>{project.production_phase='approved'},
      ()=>{delete project.production_phase;work[key]={adopted:{human:true,value:file,file_version:version,version:id(20)}}},
      ()=>{delete work[key];shot.result_file_ids=[id(19)];content.creative_video.shots[0].take_keys=['t']},
    ]){
      setup()
      const again=await show()
      try{
        assert.doesNotMatch(again.html(),/用这张分镜图/)
        if(work[key]?.adopted)assert.match(again.html(),/拍摄用图/)
      }finally{again.unmount()}
    }
  }
})

test('viewing another board in one receipt leaves every verified sibling selectable', async t=>{
  const prev=globalThis.window, data=new Map()
  globalThis.window={localStorage:{getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}}
  t.after(()=>{globalThis.window=prev})
  for(const category of ['creative_video','video','ai_short_drama']){
    const {shots,project,drama,work}=fixture()
    const film=category!=='ai_short_drama',key=film?'frame/b':'frame/e/s/b'
    const content={ai_short_drama:drama,creative_video:{shots:[{key:'b',take_keys:[]}]},video:{storyboards:[shots[1]]}}
    project.manifest.category=category
    project.manifest.domain_documents.push({document_type:'project-content',file_id:id(12)})
    const images=[15,16,17].map(n=>({file_id:id(n),path:'workbench/candidate/'+n+'.png',content_ref:{version_id:id(n+10)}}))
    project.manifest.files.push({file_id:id(12),path:'project-content.json',content_ref:{version_id:id(13)}},...images)
    const row=work[key]={prompt:{value:'提灯',human:true,version:id(7)},reference:{value:'',human:true,version:id(7)},
      source:{value:id(13),human:true,version:id(7)},candidate:{human:true,value:id(16),file_version:id(26),version:id(8)}}
    const versions=previewInputsFor(project,row)
    const outputs=images.map(f=>({artifactId:'vfa1_'+f.content_ref.version_id,sha256:'a'.repeat(64)}))
    row.generation={value:JSON.stringify({status:'completed',intentId:id(9),taskId:'imgtask-1234567890abcdef',model:'test',revision:id(7),versions,outputs}),
      human:true,version:id(10),verified_outputs:[id(25),id(26)],candidate_inputs:{[id(25)]:versions,[id(26)]:versions,[id(27)]:versions}}
    let sent
    const ui=renderer({request:async({body})=>{sent=body.changes;return {status:409,data:{}}}})
    const reader={project,content:{[category]:content[category]},thumbnail:async()=>'blob:board'}
    const view=film?await ui.mount('components/creative/FilmBoardDetail.vue',{reader,shot:'b',title:'接绳',adopted:null}):
      await ui.mount('components/drama/DramaProductionView.vue',{reader,q:k=>({view:'boards',episode:'e',scene:'s',shot:'b'})[k]||'',
        shotLink:()=>'/projects',link:()=>'/projects',materialLink:()=>'/projects'})
    try{
      const pick=i=>view.click((film?'film':'frame')+'-candidate-'+i)
      await pick(1)
      assert.match(view.html(),/用这张分镜图/)
      await pick(2)
      assert.match(view.html(),/此候选只供对照/)
      await pick(0)
      assert.equal(sent,undefined)
      assert.ok(view.html().includes('用这张分镜图'),category)
      await view.click('save-preparation')
      await view.settle(10)
      assert.deepEqual(sent,{set_shot_frame:{object:key,file_id:id(15),version_id:id(25)}})
    }finally{view.unmount();data.clear()}
  }
})

test('personal previews stay with their original range and never create a crew selection',()=>{
  const {rangeVideos}=renderer().module('platform/shot-selection.ts')
  const {project,drama,work,shots}=fixture()
  const field=value=>({value,version:id(12),human:true})
  const row=work['range/e/s/b/a']={order:field('["b","a"]'),candidate:{...field(id(22)),file_version:id(23)},
    generation:{...field('{}'),candidate_inputs:{[id(21)]:'f'.repeat(64),[id(23)]:'a'.repeat(64),[id(25)]:'bad',[id(27)]:'b'.repeat(64)}}}
  for(const n of [20,22,24,26])project.manifest.files.push({file_id:id(n),path:n===26?'board.jpg':n+'.mp4',content_ref:{version_id:id(n+1)}})
  const videos=()=>rangeVideos([...drama.episodes,{...drama.episodes[0],key:'other'}],project,[])
  const result=videos()
  assert.deepEqual([...result.keys()],['shot/e/s/b','shot/e/s/a'])
  for(const group of result.values()){
    assert.deepEqual(group.map(v=>v.file),[id(22),id(20)])
    assert.ok(group.every(v=>!v.row && !v.selected))
    assert.match(group[1].label,/旧版/)
  }
  row.order.value='["b","b","a"]'
  assert.equal(videos().size,0)
  row.order.value='["b","a"]'
  shots.splice(1,0,shots.shift())
  assert.equal(videos().size,0)
})

test('a saved range prices one clip for the full duration and invalidates its quote on edit',async t=>{
  const old=globalThis.window, doc=globalThis.document, data=new Map()
  globalThis.document={activeElement:null}
  globalThis.window={localStorage:{getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)}}
  t.after(()=>{globalThis.window=old;globalThis.document=doc})
  const {project,drama,work,shots}=fixture()
  const field=value=>({value,version:id(12),human:true})
  work['range/e/s/b/a']={order:field('["b","a"]'),requirement:field('风灯最后灭')}
  const requests=[]
  const model={label:'合拍',path:'channel',model:'test',mode:'reference_to_video',personalBlockers:[],
    referenceCount:1,aspectRatios:['16:9'],resolutions:[],qualityProfiles:[],durations:[6,10]}
  let models=[]
  const ui=renderer({capability:async(_,args)=>{
    requests.push(args)
    if(args.action==='catalog')return {models,prompt:'先接住绳子，再熄灯',seconds:10,imageCount:2,versions:'b'.repeat(64)}
    return {status:'quoted',projectId:project.project_id,revisionId:project.revision_id,uncertain:false,lines:['测试报价']}
  }})
  const mount=async()=>{
    const view=await ui.mount('components/drama/ShotPreparation.vue',{
      reader:{project,content:{ai_short_drama:drama}},range:shotRange(drama,'e',choose('b','a'),work)})
    t.after(()=>view.unmount())
    return view
  }
  assert.match((await mount()).html(),/尚未确认拍摄用图/)
  assert.equal(requests.length,0)
  for(const [i,shot] of shots.entries()){
    shot.image_file_id=id(50+i)
    work['frame/e/s/'+shot.key]={adopted:{...field(shot.image_file_id),file_version:id(60+i)}}
    project.manifest.files.push({file_id:shot.image_file_id,path:i+'.png',content_ref:{version_id:id(60+i)}})
  }
  assert.match((await mount()).html(),/没有能按 10 秒、2 张参考图合拍的模型/)
  models=[model]
  const view=await mount()
  assert.match(view.html(),/10 秒 · 2 张参考图/)
  assert.doesNotMatch(view.html(),/generation-duration/)
  await view.click('generate')
  assert.match(view.html(),/测试报价/)
  assert.equal(requests.at(-1).durationSeconds,10)
  assert.equal(requests.at(-1).prompt,'先接住绳子，再熄灯')
  await view.fill('range-note','保持灯亮')
  assert.doesNotMatch(view.html(),/confirm-cost/)
  assert.deepEqual(requests.map(r=>r.action),['catalog','catalog','quote'])
})
