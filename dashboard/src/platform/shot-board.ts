import type {DramaShot,ProjectFile} from './project-content.ts'
import type {WorkField} from './workbench.ts'
import {shotDisplayFiles} from './drama-presentation.ts'

// Construct the gallery from one shot, never from the scene's thumbnail list.
export function boardImages(shot:Pick<DramaShot,'image_file_id'|'versions'>,files:Map<string,ProjectFile>,row:Record<string,WorkField>={}) {
  const images=new Map<string,string>()
  function add(id?:string|null,version?:string) {
    const file=id && files.get(id)
    if(!file || !file.content_ref?.version_id || (version && version!==file.content_ref.version_id) ||
       file.path.startsWith('workbench/mask/') || !/\.(png|jpe?g|webp|gif|avif)$/i.test(file.path))return
    const key=file.content_ref.version_id
    if(!images.has(key))images.set(key,file.file_id)
  }
  if(!row.adopted?.human || row.adopted.value===shot.image_file_id && row.adopted.file_version)
    add(shot.image_file_id,row.adopted?.file_version)
  for(const v of shot.versions || []) {
    if(v.purpose!=='storyboard')continue
    for(const r of shotDisplayFiles(v)) {
      if(!['image','storyboard','preview'].includes(r.purpose))continue
      const f=files.get(r.file_id)
      if(f && r.content_ref?.version_id && r.content_ref.artifact_id===f.content_ref.artifact_id &&
        r.content_ref.store_id===f.content_ref.store_id)add(r.file_id,r.content_ref.version_id)
    }
  }
  for(const field of [row.adopted,row.upload]){
    if(!field?.human)continue
    for(const [id,version] of Object.entries(field.frame_history||{}))if(version)add(id,version)
    if(field.file_version)add(field.value,field.file_version)
  }
  const verified=row.generation?.candidate_inputs
  if(verified)for(const file of files.values())if(verified[file.content_ref.version_id])add(file.file_id)
  return [...images.values()]
}
