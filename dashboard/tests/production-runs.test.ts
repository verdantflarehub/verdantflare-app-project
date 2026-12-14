import test from 'node:test'
import assert from 'node:assert/strict'
import {runStates,statusLabel} from '../src/platform/production-runs.ts'
test('fixed revision only displays matching producer statuses',()=>{
 const refs=Array.from({length:7},(_,n)=>({service_id:'video',run_id:String(n)}))
 const response={project_id:'p',revision_id:'r',offset:6,total:7,items:[{...refs[6],state:'completed'}]}
 assert.deepEqual(runStates(response,'p','r',6,refs),['已完成'])
 assert.throws(()=>runStates(response,'p','other',6,refs))
 assert.throws(()=>runStates(response,'p','r',0,refs))
 assert.throws(()=>runStates(response,'p','r',6,refs.reverse()))
 assert.equal(statusLabel('no-reply'),'暂不可核实')
})
