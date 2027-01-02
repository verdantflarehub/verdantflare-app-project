import test from 'node:test'
import assert from 'node:assert/strict'
import { boardImages } from '../src/platform/shot-board.ts'
import { linkedVideo, shotVideo, rejectedVideos, personalVideos } from '../src/platform/shot-video.ts'
import { coverMetadata } from '../src/platform/cover-position.ts'
import { verifiedMediaBlob } from '../src/platform/project-reader.ts'
import { createHash } from 'node:crypto'

function file(id:string, ext='png') {
  return {file_id:id,path:id+'.'+ext,content_ref:{store_id:'s',artifact_id:id,version_id:'v'+id}}
}
const files=new Map(['a','b','c','d','workbench/mask/m','actor','key','other'].map(id=>[id,file(id)]))
const ref=(file_id:string,purpose:string)=>({file_id,purpose,content_ref:file(file_id).content_ref})
test('single shot gallery accepts only pinned board images, uploads and same-shot history',()=>{
  const shot={image_file_id:'a',reference_file_ids:['other'],versions:[
    {purpose:'storyboard',file_refs:[ref('a','image'),ref('actor','portrait'),ref('b','storyboard'),ref('workbench/mask/m','preview')]},
    {purpose:'keyframe',file_refs:[ref('key','image')]},
  ]}
  const row={adopted:{human:true,value:'a',file_version:'va',frame_history:{c:'vc',other:'old'}},
    generation:{candidate_inputs:{vb:'first',vd:'second'}}}
  assert.deepEqual(boardImages(shot,files,row),['a','b','c','d'])
  assert.deepEqual(boardImages({versions:[]},files),[])
  const changed=new Map(files)
  changed.set('b',file('other'))
  assert.deepEqual(boardImages(shot,changed,row),['a','c','d'])
})
test('shot video follows valid descendants, never substitutes a rejected, changed or reference file',()=>{
  const videos=new Map(['one','two','extra'].map(id=>[id,file(id,'mp4')]))
  const shot={result_file_ids:['one','two'],reference_file_ids:['extra'],selected_result_file_id:'one',
    versions:['two','one'].map(key=>({key,purpose:'shot_video',review:{state:'approved'},
    parent_version_key:key==='two'?'one':null,file_refs:[ref(key,'video'),ref('extra','reference')]}))}
  assert.equal(shotVideo(shot,videos,'one'),'two')
  shot.versions[0].review.state='rejected'
  assert.equal(shotVideo(shot,videos),'one')
  videos.get('one').content_ref.version_id='changed'
  assert.equal(shotVideo(shot,videos),undefined)
})
test('a rejected or unavailable successor cannot hide the last playable descendant',()=>{
  const videos=new Map(['first','second','third','other'].map(id=>[id,file(id,'mp4')]))
  const take=(key:string,parent_version_key:string|null,rejected=false)=>({
    key,parent_version_key,purpose:'shot_video',review:{state:rejected?'rejected':'unreviewed'},file_refs:[ref(key,'video')],
  })
  const shot={selected_result_file_id:'first',result_file_ids:['third','first','second'],
    versions:[take('third','second',true),take('second','first'),take('first',null)]}
  assert.equal(shotVideo(shot,videos,'first'),'second')
  shot.versions[0].review.state='unreviewed'
  videos.delete('third')
  assert.equal(shotVideo(shot,videos,'first'),'second')
  shot.versions.push(take('other','first'))
  assert.equal(shotVideo(shot,videos,'first'),'first')
  shot.versions.at(-1)!.review.state='rejected'
  assert.equal(shotVideo(shot,videos,'first'),'second')
  shot.versions[1].file_refs.push(ref('other','video'))
  shot.versions.pop()
  assert.equal(shotVideo(shot,videos,'second'),'second')
  assert.equal(shot.selected_result_file_id,'first')
})

test('the same imported original respects rejection and failure on this shot only',()=>{
  const take=file('take','mp4'), alias={...take,file_id:'alias'}
  const videos=new Map([[take.file_id,take],[alias.file_id,alias]])
  const row={imported_take:{value:alias.file_id,file_version:alias.content_ref.version_id,human:true,version:'v'}}
  const board={'shot/A':row,'shot/B':row}
  for (const status of ['rejected','failed','selected','candidate']) {
    const blocked=rejectedVideos({creative_video:{takes:[{file_id:take.file_id,shot_key:'A',status}]}},videos)
    const imports=(key:string)=>personalVideos({},key,board,videos,blocked.get(key)).originals
    assert.deepEqual(imports('shot/A'),['failed','rejected'].includes(status)?[]:['alias'])
    assert.deepEqual(imports('shot/B'),['alias'])
  }
})

test('only the unique original video task in this revision is eligible for playback',()=>{
  for(const run_id of ['vec-20261230135200-1001','video_order_'+'b'.repeat(32),'video_task_'+'a'.repeat(32)]){
    const run_ref={run_id,service_id:'video'}
    const project={manifest:{run_refs:[run_ref]}}
    assert.equal(linkedVideo(project,{run_ref}),run_id)
    assert.equal(linkedVideo(project,{run_ref:{...run_ref,service_id:'image'}}),undefined)
    project.manifest.run_refs.push(run_ref)
    assert.equal(linkedVideo(project,{run_ref}),undefined)
  }
})
test('playback rejects a short, oversized or corrupt payload before creating a URL',async()=>{
  const sha256=createHash('sha256').update('abc').digest('hex')
  const verify=(data:string)=>verifiedMediaBlob(new Response(data),{sha256,size:3},'video/mp4')
  assert.equal((await verify('abc')).size,3)
  for(const data of ['ab','abcd','def'])await assert.rejects(verify(data))
})
test('show full image and intentional blank cover remain distinct',()=>{
  assert.deepEqual(coverMetadata('a',null),{cover_file_id:'a',cover_position:null,cover_placeholder:false})
  assert.equal(coverMetadata(null,null).cover_placeholder,true)
})

test('creative video overview and desk share a scoped take, ignoring unrelated or rejected clips', async () => {
  const {filmClips}=await import('../src/platform/shot-video.ts')
  const films=new Map(['one','two','other'].map(key=>[key,file(key,'mp4')]))
  const content={creative_video:{shots:[{key:'s',take_keys:['other','one','two']},{key:'b',take_keys:[]}],
    takes:[{key:'other',shot_key:'b',status:'selected',file_id:'other'},
      {key:'one',shot_key:'s',status:'candidate',file_id:'one'},
      {key:'two',shot_key:'s',status:'selected',file_id:'two'}]}}
  assert.deepEqual([...filmClips(content,films)],[['shot/s','two']])
  content.creative_video.takes[2].status='rejected'
  assert.deepEqual([...filmClips(content,films)],[['shot/s','one']])
})

test('compare only strictly newer producer times, never an ambiguous completion or re-import', async () => {
  const { newest,resolveFilms } = await import('../src/platform/shot-video-time.ts')
  assert.equal(newest(new Map([['a',[4,5]],['b',[1,3]],['c',[1,2]]])), 'a')
  for (const other of [[3,4],[2,6],[4,5],undefined])
    assert.equal(newest(new Map([['a',[4,5]],['b',other]])),undefined)
  const files = new Map(['one','two','copy','other'].map(id=>[id,file(id,'mp4')]))
  files.get('copy').content_ref=files.get('one').content_ref
  const calls=[]
  const project={project_id:'p',revision_id:'r'}
  const signal=new AbortController().signal
  for(const test of ['new','mismatch','offline','bad','overlap']){
    const sdk={capabilities:{call:async(name,input,options)=>{
      calls.push({name,input,signal:options.signal})
      const ref=input.content_ref
      if(test==='offline') throw Error()
      const newer=ref.version_id==='vtwo'
      const video_window=!newer?[10,20]:test==='bad'?[50,30]:test==='overlap'?[20,30]:[30,40]
      const store_id=newer && test==='mismatch'?'unknown':ref.store_id
      return {mode:'metadata',version:{...ref,store_id,mime:'video/mp4'},video_window}
    }}}
    calls.length=0
    const result=await resolveFilms(sdk,project,files,{ids:['one','two','copy']},signal)
    assert.equal(result.latest,test==='new'?'two':undefined)
    assert.deepEqual(calls,['one','two'].map(id=>({name:'artifact.read',signal,input:{
      mode:'metadata',content_ref:files.get(id).content_ref,access:{project_id:'p',project_revision_id:'r'}
    }})))
  }
})

test('a run cannot reintroduce a rejected or reference film or duplicate a mounted one', async ()=>{
  const {resolveFilms}=await import('../src/platform/shot-video-time.ts')
  const clip=file('one','mp4')
  const id='01900000-0000-7000-8000-000000000001'
  clip.content_ref.version_id=id
  const files=new Map([['one',clip]])
  for(const version of [id,id.slice(0,-1)+'2']){
    const sdk={capabilities:{call:async()=>({status:'hit',artifact_id:'vfa1_'+version,mime:'video/mp4',size:10,sha256:'b'.repeat(64),video_window:[2,2]})}}
    const match=await resolveFilms(sdk,{project_id:'p',revision_id:'r'},files,{run:'r',ids:['one'],excluded:[id.slice(0,-1)+'2']},new AbortController().signal)
    assert.deepEqual(match,{})
  }
})
