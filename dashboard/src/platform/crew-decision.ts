import { commitID } from './asset-import.ts'
import type { Context } from './types.ts'
import type { WorkItem } from './production-board.ts'

type Action = 'select' | 'revise'
type Shot = {episode:string; scene:string; key:string}
type Candidate = {task_id:string; generation:string; candidate_event_id:string}
export type Decision = {
  project_id:string
  expected_revision_id:string
  task_id:string
  generation:string
  event_id:string
  action:Action
  submission:{kind:'selection'|'revision'; candidate_event_id:string; note?:string}
}
const validID = (id:unknown) => typeof id==='string' && /^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/.test(id)
export function reviewScope(c:Readonly<Context>,project:string,revision:string,target:Shot) {
  return 'project.review.v1.'+JSON.stringify([c.userId,c.organizationId,c.stationId,c.appId,c.installationId,project,revision,target.episode,target.scene,target.key])
}
export function candidateKey(row:WorkItem|Decision){
  return JSON.stringify([row.task_id,row.generation,'submission' in row?row.submission.candidate_event_id:row.candidate_event_id])
}
function build(project_id:string,expected_revision_id:string,row:Candidate,event_id:string,action:Action,note:string):Decision {
  const {task_id,generation,candidate_event_id}=row
  if (![project_id,expected_revision_id,task_id,generation,candidate_event_id,event_id].every(validID) ||
      !['select','revise'].includes(action) || typeof note!=='string' || note.length>3000 || note!==note.trim()) throw Error('待审记录不完整，请重新读取本镜头。')
  if (action==='revise' && !note) throw Error('请填写返修意见。')
  return {project_id,expected_revision_id,task_id,generation,action,event_id,submission:{
    kind:action==='select'?'selection':'revision',candidate_event_id,...(note?{note}:{})
  }}
}
export function newDecision(project:string,revision:string,row:WorkItem,action:Action,note:string){
  if (!row.candidate_event_id || row.production_revision_id!==revision) throw Error('请重新读取本镜头。')
  return build(project,revision,{...row,candidate_event_id:row.candidate_event_id},commitID(),action,note.trim())
}
export function restoreDecision(raw:string,project:string,revision:string):Decision {
  const r:Decision=JSON.parse(raw)
  const request=build(project,revision,{...r,candidate_event_id:r.submission.candidate_event_id},r.event_id,r.action,r.submission.note??'')
  // Only replay the exact shape that this page wrote. Never merge a new row.
  if (JSON.stringify(request)!==raw) throw Error('无法核对原决定。')
  return request
}
