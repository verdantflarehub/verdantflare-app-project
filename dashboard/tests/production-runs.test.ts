import test from 'node:test'
import assert from 'node:assert/strict'
import {runStates,statusLabel,runKey,serviceLabel} from '../src/platform/production-runs.ts'
test('fixed revision only displays matching producer statuses',()=>{
 const refs=Array.from({length:7},(_,n)=>({service_id:'video',run_id:String(n)}))
 const response={project_id:'p',revision_id:'r',offset:6,total:7,items:[{...refs[6],state:'completed'}]}
 assert.deepEqual(runStates(response,'p','r',6,refs),['已完成'])
 assert.throws(()=>runStates(response,'p','other',6,refs))
 assert.throws(()=>runStates(response,'p','r',0,refs))
 assert.throws(()=>runStates(response,'p','r',6,refs.reverse()))
 assert.equal(statusLabel('no-reply'),'暂不可核实')
})

import {nativeRunTarget} from '../src/platform/route-links.ts'
test('verified historical providers retain distinct run keys and open only their own app',()=>{
 const sources=['image-mcp','video-engine-cluster','h3-fasth3']
 const refs=sources.map(service_id=>({service_id,run_id:'original'}))
 assert.equal(new Set(refs.map(runKey)).size,3)
 assert.deepEqual(sources.map(serviceLabel),['图像制作','视频制作','视频制作'])
 for(const source of sources){
  if(source==='video-engine-cluster')assert.equal(nativeRunTarget(source,'original'),null)
  else assert.deepEqual(nativeRunTarget(source,'original'),{appId:source==='image-mcp'?'image-mcp':'video-mcp',path:'/dashboard/tasks/original'})
  assert.equal(nativeRunTarget(source,'../bad'),null)
 }
 assert.equal(nativeRunTarget('h3-other','original'),null)
})
