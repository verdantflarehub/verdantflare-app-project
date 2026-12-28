import type { ProjectReader } from './project-reader.ts'
import type { DramaVersion, ProjectContent, RunRef } from './project-content.ts'
import { dramaHref, isDramaKey, parseDramaPath } from './drama-route.ts'

export function shotRunLink(projectId:string, refs:RunRef[], run?:RunRef|null, version?:string) {
  if (!run || !projectId || parseDramaPath('/ai_short_drama/'+projectId)?.projectId !== projectId) return
  const locator = run.service_id + ':' + run.run_id
  if (!selectedRun(refs,locator)) return
  return dramaHref({projectId,tab:'runs',query:{run:locator,version}})
}

async function takeRecordPath(run:string) {
  const hash = await crypto.subtle.digest('SHA-256',new TextEncoder().encode(run))
  return 'Candidates/video/'+Array.from(new Uint8Array(hash),b=>b.toString(16).padStart(2,'0')).join('')+'.json'
}

// A shot can have several takes. Only a matching delivery record identifies
// the run behind one fixed video. The shot-level reference may be much older.
export async function verifiedTakeRun(reader: ProjectReader, version: DramaVersion,
  position: {episode:string;scene:string;shot:string}) {
  const project = reader.project
  const video = version.file_refs.find(f => f.purpose === 'video')
  const id = version.change_record_file_id
  if (!project || !video || !id || version.purpose !== 'shot_video') return
  const fixed = video.content_ref.version_id
  const record = reader.file(id)
  if (record.role !== 'record' || version.key !== 'take-'+fixed) return
  const [doc, media] = await Promise.all([reader.document(id),reader.download(video.file_id)])
  if (doc.mime !== 'application/json') return
  const data = JSON.parse(doc.text)
  const run = data?.run_ref
  if (run?.service_id !== 'video' || typeof run.run_id !== 'string' || !run.run_id ||
      (record.path !== 'Candidates/'+fixed+'.json' && record.path !== await takeRecordPath(run.run_id)) ||
      data.episode_key !== position.episode || data.scene_key !== position.scene || data.shot_key !== position.shot ||
      data.input_revision_id !== version.basis_revision_id || data.version_id !== fixed ||
      media.version.version_id !== fixed || data.sha256 !== media.version.sha256 || data.size !== media.version.size) return
  const link=shotRunLink(project.project_id,project.manifest.run_refs || [],run,version.key)
  if (link) return {link, run:{service_id:run.service_id,run_id:run.run_id} as RunRef}
}

// undefined preserves the old shot relation. A null result means there was
// a specific take to verify, so falling back to another shot would be wrong.
export async function takeForRun(reader:ProjectReader, run:RunRef, key?:string, signal?:AbortSignal) {
  const drama = reader.content?.ai_short_drama, project = reader.project
  if (!drama || !project || run.service_id !== 'video') return key ? null : undefined
  let recordID:string|undefined
  if (key) {
    if (!key.startsWith('take-') || !isDramaKey(key)) return null
  } else {
    const path = await takeRecordPath(run.run_id)
    const records = project.manifest.files.filter(f=>f.path === path)
    if (!records.length) return
    if (records.length !== 1 || records[0].role !== 'record') return null
    recordID = records[0].file_id
  }
  const matches = drama.episodes.flatMap(ep => ep.scenes.flatMap(scene => scene.shots.flatMap(shot =>
    shot.versions.filter(v=>v.purpose === 'shot_video' && (key ? v.key === key : v.change_record_file_id === recordID))
      .map(version=>({ep,scene,shot,version})))))
  if (matches.length !== 1 || signal?.aborted) return null
  const {ep,scene,shot,version} = matches[0]
  const position = {episode:ep.key,scene:scene.key,shot:shot.key}
  const verified = await verifiedTakeRun(reader, version, position)
  if (!verified || verified.link !== shotRunLink(project.project_id,project.manifest.run_refs || [],run,version.key)) return null
  const label = runLabel(run)
  return {
    key:version.key, position,
    location:label(ep.title,ep.key,'第 '+(drama.episodes.indexOf(ep)+1)+' 集')+' · '+
      label(scene.title,scene.key,'第 '+(ep.scenes.indexOf(scene)+1)+' 场'),
    title:label(shot.title,shot.key,'镜头 '+(scene.shots.indexOf(shot)+1))+' · '+version.label,
    selected:shot.selected_versions.some(v=>v.purpose==='shot_video' && v.version_key===version.key),
    href:dramaHref({projectId:project.project_id,tab:'production',view:'quality',...position,query:{version:version.key}})
  }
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

const runLabel = (run:RunRef) => (title:string, original:string, fallback:string) =>
  title && title !== original && !(run.run_id.length > 5 && title.includes(run.run_id)) &&
  !/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i.test(title)
    ? title : fallback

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
        const label = runLabel(shot.run_ref)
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
export function runPageItems(data:unknown,project:string,revision:string,offset:number,refs:RunRef[]) {
  const v=data as {project_id:string;revision_id:string;offset:number;total:number;items:(RunRef&{state:string;task_id?:string})[]}
  if (v?.project_id!==project||v.revision_id!==revision||v.offset!==offset||v.total!==refs.length||
    !Array.isArray(v.items)||v.items.length!==Math.min(6,refs.length-offset)) throw Error('任务范围不一致')
  return v.items.map((item,i)=>{
    const ref=refs[offset+i]
    if (item.service_id!==ref.service_id||item.run_id!==ref.run_id)throw Error('任务范围不一致')
    const label=statusLabel(item.state)
    if (ref.service_id==='video' && ref.run_id.startsWith('video_order_')) {
      const task=item.task_id
      if (!/^video_order_[0-9a-f]{32}$/.test(ref.run_id) || item.state!=='completed' ||
          typeof task!=='string' || !/^video_task_[0-9a-f]{32}$/.test(task)) {
        return {label:statusLabel('unknown'),task:''}
      }
      return {label,task}
    }
    return {label,task:ref.run_id}
  })
}

export function runStates(data:unknown,project:string,revision:string,offset:number,refs:RunRef[]) {
  return runPageItems(data,project,revision,offset,refs).map(item=>item.label)
}
