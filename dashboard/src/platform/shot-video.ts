import type {DramaShot,ProjectFile,ProjectOpen} from './project-content.ts'
import {mediaKind} from './workbench.ts'

// Follow the producer's lineage. A review or re-import never makes an older take newer.
export function shotVideo(shot:DramaShot,files:Map<string,ProjectFile>,current?:string) {
  const versions=(shot.versions||[]).filter(v=>v.purpose==='shot_video')
  const parents=new Set(versions.map(v=>v.parent_version_key))
  const registered=new Set<string>(),playable=new Set<string>(),heads=new Set<string>()
  for(const v of versions)for(const r of v.file_refs) {
    if(r.purpose!=='video')continue
    registered.add(r.file_id)
    const file=files.get(r.file_id)
    if(!file || mediaKind(file.path)!=='video' || v.review?.state==='rejected' ||
       !r.content_ref?.version_id || r.content_ref.version_id!==file.content_ref.version_id ||
       r.content_ref.artifact_id!==file.content_ref.artifact_id || r.content_ref.store_id!==file.content_ref.store_id)continue
    playable.add(file.file_id)
    if(!parents.has(v.key))heads.add(file.file_id)
  }
  for(const id of shot.result_file_ids||[])if(!registered.has(id) && mediaKind(files.get(id)?.path||'')==='video'){
    playable.add(id)
    heads.add(id)
  }
  if(heads.size===1)return [...heads][0]
  return [current,shot.selected_result_file_id,...[...playable].reverse()].find(id=>!!id && playable.has(id)) || undefined
}

export function linkedVideo(project:ProjectOpen,shot?:DramaShot){
  const run=shot?.run_ref
  if(!run || run.service_id!=='video' || !/^(video_(?:task|order)_[0-9a-f]{32}|vec-[0-9]{14}-[0-9]{4,})$/.test(run.run_id))return
  if(project.manifest.run_refs?.filter(r=>r.service_id==='video' && r.run_id===run.run_id).length===1)return run.run_id
}
