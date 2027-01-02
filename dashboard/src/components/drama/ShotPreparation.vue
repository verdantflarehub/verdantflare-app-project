<script setup lang="ts">
import {computed, nextTick, onBeforeUnmount, onMounted, ref, watch} from 'vue'
import {useHost} from '../../platform/host'
import {ProjectReader, readerError} from '../../platform/project-reader'
import {type EditChanges,createProjectEditor,verifyEditReadback} from '../../platform/project-edit'
import {deliveryUploader, type SavedUpload} from '../../platform/delivery-import'
import {rangeChanges,shotRange} from '../../platform/shot-range'
import {projectAspect} from '../../platform/shot-video'
import {frameIdentity,shotFrames} from '../../platform/shot-work'
import type {LookTarget,LookEdit} from '../../platform/shot-looks'
import {dramaDocumentVersion,previewSelectable,workbench,mediaKind,type WorkbenchChange} from '../../platform/workbench'
import WorkbenchGeneration from '../WorkbenchGeneration.vue'
import FrameRegion from './FrameRegion.vue'
import ProjectMedia from '../ProjectMedia.vue'

// Keyed by revision and shot coordinates. A pending write is always checked by
// its original commit id, even after the page has been reopened.
const props=defineProps<{reader:ProjectReader; description?:string; adopted?:string; draft?:string; look?:LookEdit & {label:string;description:string;portrait?:boolean}; range?:ReturnType<typeof shotRange>; frame?:Partial<LookTarget> & {original:string|null}}>()
const emit=defineEmits<{candidate:[file:string];saved:[];locked:[value:boolean];updated:[reader:ProjectReader];draft:[key:string,value:string]}>()
const {appSDK,dashboardHost}=useHost()
const project=computed(()=>props.reader.project!)
const board=computed(()=>workbench(project.value))
const range=props.range, frame=props.frame
const requirement=ref(props.draft ?? range?.requirement ?? ''), file=ref('')
watch(requirement,value=>{if(range?.object)emit('draft',range.object,value)})
const look=props.look
const key=range?.object || (look?.default ? ['look',look.material,look.state].join('/') : frame && look ? ['look',frame.episode,frame.scene,frame.shot,look.material].join('/') :
  frame && frame.shot && !frame.episode && !frame.scene ? 'frame/'+frame.shot :
  frame ? ['frame',frame.episode,frame.scene,frame.shot].join('/') : '')
const row=computed(()=>board.value[key] || {})
const files=computed(()=>project.value.manifest.files)
const original=computed(()=>files.value.find(f=>f.file_id===frame?.original))
const docVersion=computed(()=>dramaDocumentVersion(project.value))
const canGenerate=computed(()=>!!docVersion.value && ((frame && !frame.original) || (original.value && /[.](png|jpe?g|webp)$/i.test(original.value.path))))
const sameLook=computed(()=>!look || (row.value.look_state?.value===look.state && row.value.look_version?.value===(look.version||'')))
const single=props.adopted!==undefined
const sameBase=!single || row.value.reference?.value===(frame?.original||'') && row.value.source?.value===docVersion.value
const prompt=ref((sameBase && sameLook.value && row.value.prompt?.value) || look?.description || props.description || '')
const generating=ref(false), uploading=ref(false)
const guide=ref(!sameBase || !sameLook.value || !frame?.original || row.value.guide?.value===frame?.original ? '' : row.value.guide?.value || '')
const region=ref(sameBase && sameLook.value && row.value.reference?.value===frame?.original ? row.value.region?.value||'' : '')
if(single){
  const {stationId,installationId,organizationId,userId}=appSDK.context.get()
  const draftKey='project.board:'+JSON.stringify([stationId,installationId,organizationId,userId,project.value.project_id,key,docVersion.value,original.value?.content_ref.version_id])
  try {
    const draft=JSON.parse(sessionStorage.getItem(draftKey)||'null')
    if(typeof draft?.prompt==='string' && typeof draft.region==='string' && typeof draft.guide==='string'){
      prompt.value=draft.prompt
      if(original.value){
        guide.value=files.value.find(f=>f.file_id===draft.guide && f.content_ref.version_id===draft.guideVersion)?.file_id||''
        region.value=draft.region
      }
    }
  }catch{/* Browser storage can be disabled. */}
  watch([prompt,guide,region],([prompt,guide,region])=>{
    const guideVersion=files.value.find(f=>f.file_id===guide)?.content_ref.version_id
    try{sessionStorage.setItem(draftKey,JSON.stringify({prompt,guide,guideVersion,region}))}catch{/* Keep the current edit in memory. */}
  },{flush:'sync'})
}
const selecting=ref(!!region.value),validRegion=ref(false),inpaint=ref(false)
const canSelect=computed(()=>inpaint.value && original.value && /[.](png|jpe?g)$/i.test(original.value.path))
function toggleRegion(){
  selecting.value=!selecting.value
  region.value=''
  validRegion.value=false
}
const picker=ref<HTMLInputElement>()
const transfer=ref<SavedUpload>()
let uploader:ReturnType<typeof deliveryUploader>|undefined
const preview=computed(()=>({
  ...row.value,
  region:{value:region.value,version:row.value.region?.version||'',human:true},
  guide:{value:guide.value,version:row.value.guide?.version||'',human:true},
  prompt:{value:prompt.value,version:row.value.prompt?.version||'',human:true},
  reference:{value:frame?.original||'',file_version:original.value?.content_ref.version_id,
    version:row.value.reference?.version||'',human:true}
}))
const changed=computed(()=>!sameLook.value || (selecting.value && !region.value) || (row.value.region?.value||'')!==region.value ||
  (row.value.guide?.value||'')!==guide.value || row.value.prompt?.value!==prompt.value || row.value.source?.value!==docVersion.value ||
  row.value.reference?.value!==(frame?.original||'') || row.value.reference?.file_version!==original.value?.content_ref.version_id)
const priorImages=computed(()=>{
  const options=new Map<string,{key:string;label:string}>()
  if(!look?.default)return options
  const g=props.reader.content?.ai_short_drama?.globals.find(g=>g.key===look.material)
  for(const v of g?.versions || []){
    if(v.state_key!==look.state || v.review.state==='rejected' || v.key===look.version)continue
    const pictures=v.file_refs.filter(f=>f.purpose==='image')
    if(pictures.length===1 && pictures[0].file_id!==frame?.original)options.set(pictures[0].file_id,v)
  }
  return options
})
const images=computed(()=>files.value.filter(f=>(!look || /[.](png|jpe?g|webp)$/i.test(f.path)) && mediaKind(f.path)==='image' && f.file_id!==frame?.original &&
  (!f.path.startsWith('workbench/candidate/') || priorImages.value.has(f.file_id))))
const selected=computed(()=>files.value.find(f=>f.file_id===file.value))
const chosen=computed(()=>single ? original.value : selected.value)
const canGuide=computed(()=>canGenerate.value && !!original.value && selected.value && selected.value.file_id!==guide.value &&
  selected.value.content_ref.version_id!==original.value?.content_ref.version_id &&
  !selected.value.path.startsWith('workbench/candidate/') && /[.](png|jpe?g|webp)$/i.test(selected.value.path))
const candidate=computed(()=>{
  if(!sameLook.value)return
  const saved=row.value.candidate
  if(!saved || !saved.file_version)return
  const receipt=frameResult(row.value.generation?.value)
  if(receipt?.outputs.some(o=>o.artifactId==='vfa1_'+saved.file_version))return saved.value
})
watch(candidate,(id,prior)=>{
  if(single)return
  if(id && id!==frame?.original)file.value=id
  else if(file.value===prior)file.value=''
},{immediate:true})
const stale=computed(()=>{
  if(!single)return !!file.value && file.value===candidate.value &&
    (changed.value || !previewSelectable(project.value,board.value,key,file.value))
  const image=original.value,generation=row.value.generation
  if(!image || image.file_id===props.adopted)return false
  const version=image.content_ref.version_id
  if(!generation?.candidate_inputs?.[version])return false
  const verified=generation.verified_outputs?.includes(version) &&
    frameResult(generation.value)?.outputs.some(o=>o.artifactId==='vfa1_'+version)
  return (!verified && candidate.value!==image.file_id) || !previewSelectable(project.value,board.value,key,image.file_id)
})
const candidateCaption=computed(()=>{
  if(!look || !candidate.value || file.value!==candidate.value)return '待选新图'
  const outputs=frameResult(row.value.generation?.value)?.outputs || []
  const index=outputs.findIndex(o=>o.artifactId==='vfa1_'+row.value.candidate?.file_version)
  return outputs.length>1 && index>=0 ? '候选 '+(index+1)+' / '+outputs.length : '待选新图'
})
function imageLabel(path:string,index:number) {
  return path.startsWith('workbench/') ? '项目图片 '+(index+1) : path.split('/').pop()
}
function setGuide(id:string){
  guide.value=id
  file.value=!single && candidate.value!==frame?.original ? candidate.value||'' : ''
}
const edits=computed(()=>range && requirement.value.trim() ? rangeChanges(board.value,range,requirement.value) : [])
const rangeProblem=computed(()=>{
  if(!range?.rows || !range.object)return ''
  const [,episode,scene]=range.object.split('/')
  for(const {shot} of range.rows){
    const pin=board.value[['frame',episode,scene,shot.key].join('/')]?.adopted
    if(!pin?.human || !pin.file_version || pin.value!==shot.image_file_id)
      return shot.key+' 尚未确认拍摄用图，请先在这一镜选用分镜图。'
  }
  if(!Number.isInteger(range.seconds))return '合计 '+range.seconds+' 秒，请调整为整秒后再合拍。'
  return ''
})
const rangeClip=computed(()=>{
  const pick=row.value.candidate
  if(!range || !pick?.human || !pick.file_version ||
      !/^[0-9a-f]{64}$/.test(row.value.generation?.candidate_inputs?.[pick.file_version]||''))return
  return files.value.find(f=>f.file_id===pick.value && f.content_ref.version_id===pick.file_version && mediaKind(f.path)==='video')
})
const actionLabel=computed(()=>{
  if(range)return '保存合拍要求'
  if(!props.look)return '用这张分镜图'
  if(props.look.default)return props.look.portrait?'采用新定妆':'采用新造型'
  const [first]=props.look.shots
  return props.look.shots.length===1 && first.shot===frame?.shot && first.scene===frame.scene && first.episode===frame.episode
    ?'应用到本镜':'应用到 '+props.look.shots.length+' 镜'
})
// Existing storyboard files are not themselves a human choice. Let the
// user pin an untouched board in place, once, using the normal frame edit.
const confirmOriginal=computed(()=>{
  const p=project.value, content=props.reader.content
  if(!single || !frame?.shot || !original.value || row.value.adopted || !canGenerate.value ||
    !p.can_write || p.head_revision_id!==p.revision_id || p.production_phase ||
    files.value.some(f=>f.path.startsWith('Production/')))return false
  const id=original.value.file_id
  if(content?.creative_video){
    const shot=content.creative_video.shots.find(s=>s.key===frame.shot)
    return shot?.storyboard_file_id===id && !shot.take_keys.length
  }
  if(content?.video){
    const shot=content.video.storyboards.find(s=>s.key===frame.shot)
    return shot?.image_file_id===id && !shot.result_file_ids.length
  }
  const shot=content?.ai_short_drama?.episodes.find(e=>e.key===frame.episode)
    ?.scenes.find(s=>s.key===frame.scene)?.shots.find(s=>s.key===frame.shot)
  return shot?.image_file_id===id && !shot.run_ref && !shot.selected_result_file_id && !shot.result_file_ids.length &&
    !shot.versions.length && !shot.selected_versions.length && !shot.generation_record_file_ids?.length &&
    (!shot.review || shot.review.state==='unreviewed' && !shot.review.record_file_id)
})
const ready=computed(()=>range ? edits.value.length>0 : (!props.look || props.look.default || !!props.look.shots.length) && !!chosen.value && !stale.value &&
  (chosen.value.file_id!==(single?props.adopted:frame?.original) || confirmOriginal.value))
const busy=ref(false), pending=ref(false), retry=ref(false), failed=ref(false), message=ref(''), blocked=ref(false)
watch(()=>busy.value || uploading.value || pending.value || generating.value,v=>emit('locked',v))
let editor:ReturnType<typeof createProjectEditor>|undefined, alive=true
onMounted(()=>{
  try{
    editor=createProjectEditor(appSDK,window.localStorage,project.value.project_id)
    const prior=editor.pending()?.request.changes
    if(frame){
      uploader=deliveryUploader(appSDK,window.localStorage,project.value.project_id,fetch,key)
      transfer.value=uploader.pending()
      if(!prior && transfer.value?.artifact_id && transfer.value.artifact_id==='vfa1_'+row.value.upload?.file_version)finishUpload()
    }
    if(!prior)return
    if(prior.workbench?.some(c=>c.object===(range?.object || key)) || (frame && (prior.set_shot_frame?.object===key || prior.set_shot_look?.image?.object===key))){
      if(range){
        const saved=prior.workbench?.find(c=>c.object===range.object && c.field==='requirement' && c.action==='edit')
        if(saved?.value!==undefined)requirement.value=saved.value
      }
      pending.value=true
      message.value='上次保存尚未核对，请先查原提交。'
    }else{blocked.value=true;message.value='请先回原页面核对上次保存。'}
  }catch{blocked.value=true;message.value='无法核对本地保存记录。'}
})
// Only clear a transfer after reading the exact attached version. Never
// repeat the binary upload to recover a missing project edit response.
function finishUpload(){
  const saved=row.value.upload
  if(!saved?.file_version)return
  if(single)emit('candidate',saved.value)
  else if(saved.value!==frame?.original)file.value=saved.value
  else message.value='上传的是本镜原图。'
  const receipt=transfer.value
  if(receipt && receipt.artifact_id==='vfa1_'+saved.file_version){
    uploader?.clear(receipt)
    transfer.value=undefined
  }
}
function stopUpload(){
  if(!transfer.value || !uploader || busy.value || uploading.value || pending.value || generating.value)return
  if(!window.confirm('停止恢复这次上传？已保存的项目图片和当前分镜都会保留。'))return
  try{
    uploader.clear(transfer.value)
    transfer.value=undefined
    message.value=''
  }catch{message.value='上传记录已变化，请重开本镜。'}
}
async function upload(event?:Event){
  if(!uploader || busy.value || generating.value || uploading.value || pending.value || blocked.value)return
  const input=event?.target as HTMLInputElement|undefined
  const picked=input?.files?.[0]
  if(input)input.value=''
  if(input && !picked)return
  uploading.value=true
  message.value=''
  try{
    const prior=uploader.pending()
    if(picked && !['image/png','image/jpeg','image/webp'].includes(picked.type))throw Error('请上传 JPG、PNG 或 WebP 图片。')
    const receipt=picked ? await uploader.transfer(picked,prior?.expected_revision_id||project.value.revision_id,'other','') : prior
    if(!alive || !receipt?.artifact_id)return
    transfer.value=receipt
    if(receipt.expected_revision_id!==project.value.revision_id &&
      !window.confirm('项目已更新，仍要把此前上传的图片加入本镜对照吗？'))return
    await persist({workbench:[{object:key,field:'upload',action:'attach',base:row.value.upload?.version,
      value:receipt.artifact_id,sha256:receipt.sha256}]})
  }catch(e){
    if(alive)message.value=e instanceof Error?e.message:'上传未完成，请重选原件。'
  }finally{
    if(alive){
      uploading.value=false
      try{transfer.value=uploader.pending()}catch{message.value='无法核对上传记录，请重开本镜。'}
    }
  }
}
async function prepare(){
  if(selecting.value && (!canSelect.value || !validRegion.value || !guide.value || !region.value))return false
  if(!canGenerate.value || !docVersion.value || !frame || !prompt.value.trim())return false
  const inputs={source:docVersion.value,prompt:prompt.value,reference:frame.original||'',
    ...(look?{look_state:look.state,look_version:look.version||''}:{}),...(guide.value || row.value.guide ? {guide:guide.value} : {}),
    ...(region.value || row.value.region ? {region:region.value} : {})}
  return persist({workbench:Object.entries(inputs).map(([field,value])=>({
    object:key,field,value,action:'edit',base:row.value[field]?.version,
  }))})
}
function frameResult(value?:string):{taskId:string;outputs:{artifactId:string;sha256:string}[]}|undefined {
  if(!value)return
  try{
    const r=JSON.parse(value)
    if(['completed','succeeded'].includes(r.status) && typeof r.taskId==='string' && r.taskId &&
      Array.isArray(r.outputs) && r.outputs.every((o:Record<string,unknown>)=>
        typeof o.artifactId==='string' && /^vfa1_[0-9a-f-]{36}$/.test(o.artifactId) &&
        typeof o.sha256==='string' && /^[a-f0-9]{64}$/.test(o.sha256)))return r
  }catch{return}
}
async function record(ops:WorkbenchChange[]){
  if(ops.length!==1 || ops[0].object!==key || !await persist({workbench:ops}) || range || ops[0].field!=='generation')return
  const receipt=frameResult(row.value.generation?.value)
  if(receipt?.outputs.length!==1)return
  const {artifactId,sha256}=receipt.outputs[0]
  await persist({workbench:[{object:key,field:'candidate',action:'attach',value:artifactId,
    sha256,task_id:receipt.taskId,base:row.value.candidate?.version}]})
}
function save(){
  if(pending.value)return persist()
  if(!ready.value || generating.value)return
  if(range)return persist({workbench:edits.value})
  const image=chosen.value
  if(props.look && image){
    const {material,state,version,shots}=props.look
    const reuse=priorImages.value.get(image.file_id)?.key
    return persist({set_shot_look:{...(props.look.default?{default:true as const}:{}),...(reuse?{reuse}:{}),material,state,...(version?{version}:{}),shots,
      image:{object:key,file_id:image.file_id,version_id:image.content_ref.version_id}}})
  }
  if(frame && image)return persist({set_shot_frame:{object:key,file_id:image.file_id,version_id:image.content_ref.version_id}})
}
async function persist(payload?:EditChanges):Promise<boolean>{
  if(!editor||busy.value||blocked.value||(!pending.value&&!payload))return false
  busy.value=true;dashboardHost.setDirty(true);message.value=''
  try{
    if(failed.value){await editor.clearTerminal();emit('saved');return false}
    const old=editor.pending()?.request
    const stale=!!old && old.expected_revision_id!==project.value.revision_id
    const check=!!old && (!retry.value||stale)
    if(!old && payload){
      await editor.begin(project.value.revision_id,payload)
      pending.value=true
    }
    if(!alive)return false
    retry.value=false
    const result=await (check?editor.status(stale):editor.submit())
    if(!alive)return false
    if(result.state!=='committed'||!result.revision){
      failed.value=['conflict','failed'].includes(result.state)
      retry.value=!stale && result.state==='preparing'
      message.value=failed.value?'项目已变化，请重新读取。':'保存结果待核对。'
      return false
    }
    const verify=new ProjectReader(project.value.project_id,result.revision)
    let transferred=false
    try{
      await verify.load()
      const req=editor.pending()!.request
      if(verify.project?.parent_revision_id!==req.expected_revision_id)throw Error('项目版本不符。')
      await verifyEditReadback(req,verify.project!,id=>verify.document(id))
      if(!alive)return false
      await editor.clearTerminal()
      if(!alive)return false
      pending.value=false
      if((frame || range) && req.changes.workbench && verify.project.revision_id===verify.project.head_revision_id){
        transferred=true
        emit('updated',verify)
        await nextTick()
        if(frame && req.changes.workbench.some(c=>c.field==='candidate')){
          if(!single)file.value=candidate.value||''
          else if(candidate.value && (!changed.value || (frameResult(row.value.generation?.value)?.outputs.length||0)>1)){
            emit('candidate',candidate.value)
          }
        }
        if(alive && req.changes.workbench.some(c=>c.field==='upload'))finishUpload()
        return alive && project.value.revision_id===result.revision
      }
      emit('saved')
      return false
    }finally{if(!transferred)verify.dispose()}
  }catch(e){
    if(!alive)return false
    failed.value=['conflict','failed'].includes(editor.state())
    retry.value=e instanceof Error && e.name==='EditNotReceived' && !failed.value
    message.value=failed.value?'项目已变化或保存失败，请重读后核对。':readerError(e)
    return false
  }finally{if(alive){busy.value=false;dashboardHost.setDirty(false)}}
}
async function copy(){
  if(!range?.object || !range.rows || busy.value || blocked.value || pending.value || ready.value || !requirement.value.trim())return
  const {project_id,revision_id}=project.value
  const [,episode,scene]=range.object.split('/')
  const note=requirement.value
  busy.value=true
  const latest=new ProjectReader(project_id)
  try{
    await latest.load()
    if(!alive)return
    const head=latest.project
    if(!head?.can_write || head.production_phase || head.head_revision_id!==revision_id || head.revision_id!==revision_id ||
       project.value.project_id!==project_id || project.value.revision_id!==revision_id || requirement.value!==note || ready.value){
      message.value='项目已变化，请重读后再委托。';return
    }
    const work=workbench(head)
    const saved=work[range.object]
    if(!saved?.order?.human || !saved.requirement?.human || saved.order.value!==range.order || saved.requirement.value!==note){
      message.value='请重新核对已保存的合拍范围和共同要求。';return
    }
    // Pin the frames shown for each original shot, never the search preview.
    // Project accepts a shared file once, with all of its uses in the purpose.
    const byID=new Map(files.value.map(f=>[f.file_id,f]))
    const current=new Map(head.manifest.files.map(f=>[f.file_id,f]))
    const body=latest.content?.ai_short_drama
    const fresh=body && shotRange(body,episode,range.rows.map(({shot})=>({scene,shot:shot.key})),work)
    if(dramaDocumentVersion(head)!==docVersion.value || (docVersion.value && !body) ||
       (fresh && (fresh.order!==range.order || fresh.seconds!==range.seconds ||
         JSON.stringify(fresh.rows)!==JSON.stringify(range.rows)))){
      message.value='分镜或造型已变化，请重读后再委托。';return
    }
    const uses=new Map<string,{frames:string[],looks:Set<string>}>(), missing:string[]=[]
    function usage(file:string){
      const use=uses.get(file) ?? {frames:[] as string[],looks:new Set<string>()}
      uses.set(file,use)
      return use
    }
    for(const {shot,images} of range.rows){
      const key=['frame',episode,scene,shot.key].join('/')
      const frames=shotFrames(shot,byID,board.value[key]?.adopted)
      const checked=shotFrames(shot,current,work[key]?.adopted)
      if(frames.length!==checked.length || frames.some(({file},i)=>
        frameIdentity(byID.get(file))!==frameIdentity(current.get(checked[i].file)))){
        message.value='现用画面已变化，请重读后再委托。';return
      }
      if(!frames.length)missing.push(shot.key)
      for(const {file} of frames)usage(file).frames.push(shot.key)
      for(const {file_id,content_ref,purpose} of images){
        const expected=frameIdentity({file_id,content_ref,path:''})
        const file=current.get(file_id)
        if(!expected || !file || mediaKind(file.path)!=='image' ||
            frameIdentity(byID.get(file_id))!==expected || frameIdentity(file)!==expected){
          message.value='现用造型已变化，请重读后再委托。';return
        }
        usage(file_id).looks.add(shot.key+' '+purpose)
      }
    }
    if(uses.size>128){message.value='现用画面和造型超过委托上限，请调整合拍范围。';return}
    const inputs=[...uses].map(([file_id,{frames,looks}])=>({
      file_id,version_id:latest.file(file_id).content_ref.version_id,
      purpose:[...(frames.length?[frames.join('、')+' 现用画面']:[]),...looks].join('；')
    }))
    await navigator.clipboard.writeText([
      '请核对合拍准备。项目 '+project_id+' 修订 '+revision_id+' 范围 '+range.object,
      '按 '+range.order+' 的剧情顺序。共同要求：'+note,
      ...range.rows.flatMap(r=>r.look ? [r.shot.key+' 当前出场与造型\n'+r.look] : []),
      ...(missing.length?['缺少现用画面：'+missing.join('、')+'。请先核对，不代选候选或投送。']:[]),
      '合拍范围 '+JSON.stringify({kind:'crew',stage:'shooting',target_kind:'shot_range',
        episode_key:episode,scene_key:scene,input_revision_id:revision_id,inputs,
        target_key:range.rows[0].shot.key,shot_keys:range.rows.map(r=>r.shot.key),human_required:true}),
      '接手前重读最新项目。逐镜核对动作、对白、人物、造型、参考和人工指定，范围或内容有变化请先指出。仅交回合拍建议，不生成、不拆单、不改选用。'
    ].join('\n'))
    message.value='已复制 VF 委托，尚未派发。'
  }catch{message.value='未能核对或复制，请重试。'}finally{busy.value=false;latest.dispose()}
}
onBeforeUnmount(()=>{emit('locked',false);alive=false;uploader?.dispose();editor?.dispose();if(busy.value)dashboardHost.setDirty(false)})
</script>
<template>
  <div class="prepare">
    <p v-if="single && frame?.original && !canGenerate">这张图无法直接编辑，请上传 JPG、PNG 或 WebP，或从头画。</p>
    <div v-if="frame && canGenerate && !blocked" :hidden="pending && !busy">
      <FrameRegion :key="original?.content_ref.version_id" v-if="selecting && frame.original" :reader="reader" :file="frame.original" :value="region"
        :disabled="busy || uploading || pending || generating" @change="region=$event" @valid="validRegion=$event"/>
      <div class="region-head">
        <label :for="look?'look-requirement':'frame-requirement'">{{single?(frame.original?'修改要求':'画面描述'):(look?look.label:'仅改 '+frame.shot)+' · 修改要求'}}</label>
        <button v-if="canSelect || selecting" class="btn" data-testid="toggle-region" :disabled="busy || uploading || pending || generating" @click="toggleRegion">{{selecting?'清除圈选':'圈选范围'}}</button>
      </div>
        <textarea :id="look?'look-requirement':'frame-requirement'" v-model="prompt" data-testid="frame-prompt" rows="3" :placeholder="look?'例如，只把外衣改为深蓝':'例如，把风灯移到画面右侧'" :disabled="busy || uploading || generating || pending"/>
      <div v-if="guide" class="guide">
        <ProjectMedia :key="guide" :reader="reader" :file-id="guide" kind="image" label="本次参考图" thumbnail contain/>
        <small>参考图 · {{look?'保留原造型':'保留本镜原图'}}</small>
        <button type="button" class="btn" data-testid="remove-guide" :disabled="busy || uploading || generating || pending" @click="setGuide('')">移除参考</button>
      </div>
      <WorkbenchGeneration :project="project" :object="key" medium="image" :fields="preview"
        :project-aspect="single ? projectAspect(reader.content) : undefined"
        :selecting="selecting" :selection-valid="validRegion && !!canSelect" @inpaint="inpaint=$event"
        :disabled="busy || uploading || pending || (!!props.look && !props.look.default && !props.look.shots.length)" :unsaved="changed" :prepare="prepare" @record="record" @pending="generating=$event"/>
    </div>
    <template v-if="range || !pending">
      <template v-if="range">
        <ProjectMedia v-if="rangeClip" :reader="reader" kind="video" label="合拍样片" :file-id="rangeClip.file_id" data-testid="range-clip"/>
        <label>共同要求<textarea v-model="requirement" data-testid="range-note" :readonly="pending" :disabled="busy || generating" rows="4"/></label>
        <small v-if="!pending && rangeProblem">{{rangeProblem}}</small>
        <WorkbenchGeneration v-if="!blocked && row.requirement?.human && row.order?.human && (!rangeProblem || row.generation)"
          :key="row.requirement.version" :project="project" :object="key" medium="video" :fields="row"
          :shot-seconds="range.seconds" :project-aspect="projectAspect(reader.content)"
          :disabled="busy || pending" :unsaved="requirement!==row.requirement.value" @record="record" @pending="generating=$event"/>
      </template>
      <template v-else-if="frame">
        <div v-if="!blocked" class="sources">
          <input ref="picker" type="file" hidden accept="image/png,image/jpeg,image/webp" data-testid="frame-upload" @change="upload"/>
          <button type="button" class="btn" :disabled="busy || uploading || generating" data-testid="pick-frame"
            @click="transfer?.artifact_id ? upload() : picker?.click()">{{uploading?'正在上传…':transfer?.artifact_id?'继续加入对照':transfer?'重选原件':'上传替代图'}}</button>
          <select v-if="images.length && (!single || original)" v-model="file" aria-label="选择项目图片" data-testid="frame-file" :disabled="busy || uploading || generating">
            <option value="">{{single?"添加参考图":"从项目选图"}}</option>
            <option v-if="!single && candidate && candidate!==frame.original" :value="candidate">{{look?.default?'本次生成的候选':'本镜生成的候选'}}</option>
            <option v-for="(image,index) in images" :key="image.file_id" :value="image.file_id">{{priorImages.get(image.file_id)?.label || (row.upload?.value===image.file_id?'本次上传的图片':imageLabel(image.path,index))}}</option>
          </select>
        </div>
        <div v-if="transfer && !uploading" class="sources">
          <small>上次上传 · {{transfer.filename}}</small>
          <button class="btn" :disabled="busy || generating" data-testid="stop-transfer" @click="stopUpload">放弃恢复</button>
        </div>
        <small v-if="stale">要求或原图已变化，此候选只供对照。</small>
        <small v-if="look && !frame.original && !file">当前状态没有固定原图，可按文字生成或上传。</small>
        <div v-if="look?.default && frame.original && !file" class="current-default">
          <ProjectMedia :reader="reader" :file-id="frame.original" kind="image" label="当前使用" thumbnail contain/>
          <small>当前使用</small>
        </div>
        <div v-if="file" class="comparison" :class="{single:single || look && !frame.original,shared:look?.default}">
          <figure v-for="(id,i) in (single?[file]:[frame.original,file])" v-show="!look || id" :key="i">
            <figcaption>{{single?'参考图':i?candidateCaption:look?.default?'当前使用':look?'原造型':'原图'}}</figcaption>
            <ProjectMedia v-if="id" :key="id" :reader="reader" :file-id="id" kind="image" :label="i?'替代图':'原图'" thumbnail contain/>
            <small v-else>暂无原图</small>
          </figure>
        </div>
      </template>
    </template>
    <div v-if="!blocked && (pending||ready||canGuide)" class="actions" :class="{shared:look?.default}">
      <button v-if="canGuide && !pending" class="btn" data-testid="use-guide" :disabled="busy || uploading || generating" @click="setGuide(file)">{{guide?'更换参考图':'用作参考图'}}</button>
      <button v-if="pending||ready" class="btn primary" :disabled="busy || uploading || generating" data-testid="save-preparation" @click="save">
        {{failed?'重读项目':pending?retry?'重试原单':'查询保存结果':actionLabel}}
      </button>
    </div>
    <button v-if="range && !pending && !blocked && !ready && requirement.trim()" class="btn" data-testid="copy-range" :disabled="busy || generating" @click="copy">复制 VF 委托</button>
    <small v-if="message" role="status">{{message}}</small>
  </div>
</template>
<style scoped>
.prepare {display:grid;gap:10px;min-width:0}
.region-head {display:flex;align-items:center;justify-content:space-between;gap:6px}
.actions {display:flex;gap:8px}
.actions button {flex:1}
.sources small {overflow-wrap:anywhere}
.sources,.guide {display:flex;align-items:center;gap:8px;flex-wrap:wrap;min-width:0}
.sources select {flex:1;min-width:120px;margin:0}
.guide {margin-bottom:12px}
.guide > :first-child {width:78px}
.guide small {flex:1}
textarea {margin-bottom:12px}
textarea,select {display:block;box-sizing:border-box;width:100%;padding:9px;margin-top:6px;border-radius:8px;border:1px solid var(--line);background:var(--shell-panel);color:inherit;font:inherit}
.actions.shared {width:min(100%,960px);justify-self:center}
.current-default {display:grid;gap:4px;width:min(160px,100%)}
.comparison {display:grid;grid-template-columns:1fr 1fr;gap:8px}
.comparison.single {grid-template-columns:1fr}
.comparison.shared {width:min(100%,960px);justify-self:center}
.comparison.shared.single {width:min(100%,476px)}
figure {margin:0;min-width:0}
small,figcaption {color:var(--muted);line-height:1.6}
</style>
