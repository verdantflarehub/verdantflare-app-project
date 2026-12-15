import type { ProjectContent, RunRef } from './project-content.ts'
import { dramaHref, isDramaKey, parseDramaPath } from './drama-route.ts'

export function shotRunLink(projectId:string, refs:RunRef[], run?:RunRef|null) {
  if (!run || !projectId || parseDramaPath('/ai_short_drama/'+projectId)?.projectId !== projectId) return
  const locator = run.service_id + ':' + run.run_id
  if (!selectedRun(refs,locator)) return
  return dramaHref({projectId,tab:'runs',query:{run:locator}})
}

function uniqueKeys(items:{key:string}[]) {
  const unique = new Set<string>(), repeated = new Set<string>()
  for (const {key} of items) {
    if (!key || !isDramaKey(key)) continue
    if (unique.has(key)) repeated.add(key)
    else unique.add(key)
  }
  for (const key of repeated) unique.delete(key)
  return unique
}

const services: Record<string,string> = {image:'图像制作',video:'视频制作',speech:'对白与配音',music:'音乐制作',blender:'片场制作'}
// Only for display and opening a verified task. Keep service_id intact in all locators.
export function runProvider(key:string) {
  switch(key) {
    case 'image-mcp': return 'image'
    case 'video-engine-cluster':
    case 'h3-fasth3': return 'video'
    default: return key
  }
}
export function serviceLabel(key:string) {
  const provider=runProvider(key)
  return Object.hasOwn(services,provider) ? services[provider] : '制作任务'
}

export const runKey = (run:RunRef) => JSON.stringify([run.service_id,run.run_id])

export function runShots(drama?: ProjectContent['ai_short_drama'],projectId?:string) {
  const groups = new Map<string, { location:string; title:string; selected:boolean; href?:string }[]>()
  if (!drama) return groups
  const validProject = projectId && parseDramaPath('/ai_short_drama/'+projectId)?.projectId === projectId
  const episodes = uniqueKeys(drama.episodes)
  for (const [e,episode] of drama.episodes.entries()) {
    const scenes = uniqueKeys(episode.scenes)
    for (const [s,scene] of episode.scenes.entries()) {
      const shots = uniqueKeys(scene.shots)
      for (const [i,shot] of scene.shots.entries()) {
        if (!shot.run_ref) continue
        const key = runKey(shot.run_ref)
        const label = (title:string, original:string, fallback:string) =>
          title && title !== original && !(shot.run_ref!.run_id.length > 5 && title.includes(shot.run_ref!.run_id)) &&
          !/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i.test(title)
            ? title : fallback
        const location = label(episode.title,episode.key,'第 '+(e+1)+' 集') + ' · ' +
                         label(scene.title,scene.key,'第 '+(s+1)+' 场')
        const href = validProject && episodes.has(episode.key) && scenes.has(scene.key) && shots.has(shot.key)
          ? dramaHref({ projectId, tab:'production', episode:episode.key, scene:scene.key, shot:shot.key, query:{} })
          : undefined
        const item = { location, href, title:label(shot.title,shot.key,'镜头 '+(i+1)),
          selected:!!shot.selected_result_file_id && shot.result_file_ids.includes(shot.selected_result_file_id) }
        const list = groups.get(key)
        if (list) list.push(item)
        else groups.set(key,[item])
      }
    }
  }
  return groups
}

export function selectedRun(refs:RunRef[], locator:string) {
  if (!locator) return
  const matches = refs.filter(r => r.service_id+':'+r.run_id === locator)
  return matches.length === 1 ? matches[0] : undefined
}
const states:Record<string,string>={running:'进行中',queued:'排队中',failed:'未成功',completed:'已完成',cancelled:'已取消'}
export function statusLabel(key:string){return Object.hasOwn(states,key)?states[key]:'暂不可核实'}
export function runStates(data:unknown,project:string,revision:string,offset:number,refs:RunRef[]) {
  const v=data as {project_id:string;revision_id:string;offset:number;total:number;items:(RunRef&{state:string})[]}
  if (v?.project_id!==project||v.revision_id!==revision||v.offset!==offset||v.total!==refs.length||
    !Array.isArray(v.items)||v.items.length!==Math.min(6,refs.length-offset)) throw Error('任务范围不一致')
  return v.items.map((item,i)=>{
    const ref=refs[offset+i]
    if (item.service_id!==ref.service_id||item.run_id!==ref.run_id)throw Error('任务范围不一致')
    return statusLabel(item.state)
  })
}
