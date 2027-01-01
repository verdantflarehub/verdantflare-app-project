import test from 'node:test'
import assert from 'node:assert/strict'
import { boardImages } from '../src/platform/shot-board.ts'
import { linkedVideo, shotVideo } from '../src/platform/shot-video.ts'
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
