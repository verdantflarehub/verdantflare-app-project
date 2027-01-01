<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, provide, ref, shallowReactive, shallowRef, triggerRef, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { callTool } from '../platform/mcp'
import { groupedFileLabels } from '../platform/file-purpose'
import { isProjectID, ProjectReader, readerError, projectContentView, type Detail, type ProjectItem } from '../platform/project-reader'
import { formatsFor, formats, creationDestinations } from '../platform/project-create'
import { videoStages, isVideoFamily, inDirectory } from '../platform/project-management'
import type { AssetView } from '../platform/workbench-assets'
import { hasShot, takeReloadShot } from '../platform/shot-navigation'
import ProjectWorkbench from '../components/ProjectWorkbench.vue'
import { types as workTypes, type WorkbenchDraft } from '../platform/workbench'
import { accessStatus } from '../platform/client'
import DramaIcon from '../components/drama/DramaIcon.vue'
import {emptyStage} from '../platform/work-structure'
import VideoOverview from '../components/video/VideoOverview.vue'
import ProjectMedia from '../components/ProjectMedia.vue'
import CharacterReferences from '../components/CharacterReferences.vue'
import CharacterResults from '../components/CharacterResults.vue'
import ScorePicker from '../components/drama/ScorePicker.vue'
import MusicDetail from '../components/MusicDetail.vue'
import MusicCards from '../components/MusicCards.vue'
import { musicReturnRoute } from '../platform/music-production'
import ProjectPrompt from '../components/ProjectPrompt.vue'
import ImageProject from '../components/ImageProject.vue'
import { materialDetailVersion, materialVersionLabel } from '../platform/drama-presentation'
import { appearance } from '../platform/shot-looks'
import type { RecentTask } from '../platform/drama-card'
import ProjectCover from '../components/ProjectCover.vue'
import { useHost } from '../platform/host'
import DramaCatalogChat from '../components/drama/DramaCatalogChat.vue'
import DramaStageNav from '../components/drama/DramaStageNav.vue'
import ShortDramaProject from '../components/drama/ShortDramaProject.vue'
import CreativeVideoProject from '../components/creative/CreativeVideoProject.vue'
import CreativeVideoEditor from '../components/creative/CreativeVideoEditor.vue'
import ShortVideoProject from '../components/video/ShortVideoProject.vue'
import { projectCategories, isCategory, projectMenus, businessKey, commonMenus, collectProjects, selectProjects, restoredListView } from '../platform/project-management'
import ProjectShared from '../components/ProjectShared.vue'
import CreateProjectPage from './CreateProjectPage.vue'
import ProjectEditDialog from '../components/ProjectEditDialog.vue'
import ProjectLifecycleDialog from '../components/ProjectLifecycleDialog.vue'
import { hasProjectEditRecovery } from '../platform/project-edit'
import { dramaCharacterReturnRoute, sourceReturnCategory } from '../platform/project-source'
import { continuityTargets, dramaBreadcrumb, dramaBrowserTarget, dramaHref, parseDramaPath } from '../platform/drama-route.ts'
import CharacterAssignDramaDialog from '../components/CharacterAssignDramaDialog.vue'
import CharacterReviewDialog from '../components/CharacterReviewDialog.vue'
import CharacterGallery from '../components/CharacterGallery.vue'
import { clearGalleryCache, extFilter, type ExtFilter } from '../platform/character-cards'

const props = defineProps<{ testReader?: ProjectReader }>()
const route = useRoute(), router = useRouter()
function closeImageMenu(event: Event) {
  if (event.type === 'keydown' || (event.target as HTMLElement).closest('a,button')) {
    const menu = event.currentTarget as HTMLDetailsElement
    menu.open = false
    if (event.type === 'keydown') menu.querySelector('summary')?.focus()
  }
}
const { appSDK, dashboardHost } = useHost()
const query = (key: string) => typeof route.query[key] === 'string' ? route.query[key] as string : ''
const dramaLocation = computed(() => parseDramaPath(route.fullPath))
const dramaParam = (key: string) => {
  const loc = dramaLocation.value
  if (loc) {
    if (key === 'find' || key === 'q') return loc.query.q || ''
    if (key === 'status' || key === 'version' || key === 'revision') return loc.query[key] || ''
    const val = (loc as unknown as Record<string, string | undefined>)[key]
    if (typeof val === 'string' && val) return val
  }
  return query(key)
}
const projectID = computed(() => dramaLocation.value?.projectId || query('project'))
const filter = computed(() => {
  if (dramaLocation.value) return 'ai_short_drama'
  const category = query('category')
  // Older Studio hosts open the work directory with a default character filter.
  if (category === 'character' && !projectID.value) return 'ai_short_drama'
  return category==='creative_video'?'video':isCategory(category) ? category : 'ai_short_drama'
})
const search = computed(() => dramaLocation.value?.query.q || query('q'))
const sort = computed(() => query('sort') === 'name' ? 'name' : 'updated')
const categories = projectCategories
const categoryName = (key: string) => categories.find(c => c.key === key)?.label || '项目'
const listCategory = computed(() => categories.find(c => c.key === filter.value) ?? {label:'项目管理',description:''})
const visibleCount = computed(() => Math.max(12, Math.min(100000, Number(query('shown')) || 12)))
const creating = ref(false), createDialog = ref<HTMLDialogElement>()
watch(creating, async open => { await nextTick(); if (open) createDialog.value?.showModal(); else createDialog.value?.close() })
const editingReader = shallowRef<ProjectReader>(), editingMode = ref<'rename' | 'cover' | 'extension'>('rename'), editLoading = ref(false), editRecovery = ref(false)
function pendingEdit(id: string) { try { return hasProjectEditRecovery(appSDK.context.get(), window.localStorage, id) } catch { return true } }
let editGeneration = 0
async function editProject(item: ProjectItem, mode: 'rename' | 'cover' | 'extension') {
  const token = ++editGeneration; editingReader.value?.dispose(); editingReader.value = undefined; editLoading.value = true; listError.value = ''
  const next = new ProjectReader(item.project_id, item.head_revision_id)
  try { await next.load(); if (!alive || token !== editGeneration) { next.dispose(); return }; if (!next.project?.can_write && !pendingEdit(item.project_id)) throw new Error('当前身份没有编辑权限。'); editingMode.value = mode; editingReader.value = next }
  catch (cause) { next.dispose(); if (alive && token === editGeneration) listError.value = readerError(cause) }
  finally { if (alive && token === editGeneration) editLoading.value = false }
}
function closeEdit() { editGeneration++; editingReader.value?.dispose(); editingReader.value = undefined; editRecovery.value = !!projectID.value && pendingEdit(projectID.value) }
const catalogMessage=ref('')
function catalogChanged(message=''){catalogMessage.value=message;reloadProject()}
function reloadProject() { clearGalleryCache(); if (projectID.value) void loadProject(); else void loadList() }
provide('reloadProject', reloadProject)
const auditionPositions = new Map<string, number>()
provide('auditionPositions', auditionPositions)
function savedEdit() { closeEdit(); reloadProject() }
function editCurrent(mode: 'rename' | 'cover' | 'extension') { if (project.value) void editProject({ project_id: project.value.project_id, head_revision_id: project.value.revision_id, name: project.value.manifest.name, category: project.value.manifest.category }, mode) }
const lifecycleDialog = ref<InstanceType<typeof ProjectLifecycleDialog>>()
const deletedFilter = computed(() => query('deleted') === 'true')
async function removeFromCatalog(item: ProjectItem) {
  if (projectID.value || deletedFilter.value || filter.value !== 'ai_short_drama' || !lifecycleDialog.value) throw Error('请重新打开短剧列表。')
  await lifecycleDialog.value.confirmCatalogDelete(item)
}
async function lifecycleChanged() { if (projectID.value) await router.replace(listLink.value); else await loadList() }
function deleteCurrent() { if (project.value) lifecycleDialog.value?.open({ project_id: project.value.project_id, head_revision_id: project.value.head_revision_id!, name: project.value.manifest.name, category: project.value.manifest.category, can_delete: project.value.can_delete, lifecycle_version: project.value.lifecycle_version }, 'delete') }
const reader = shallowRef<ProjectReader | null>(props.testReader || null), loading = ref(false), error = ref('')
const navigationError = ref('')
let navigationRequest: AbortController | undefined
const items = ref<ProjectItem[]>([]), listLoading = ref(false), listError = ref(''), listReady = ref(false)
let request = 0, listRequest = 0, alive = true, signedOut = false, hidden = false
const project = computed(() => reader.value?.project), content = computed(() => projectContentView(project.value || null, reader.value?.content || null))
const image = computed(() => content.value?.image)
const character = computed(() => content.value?.character), music = computed(() => content.value?.music), video = computed(() => content.value?.video), drama = computed(() => content.value?.ai_short_drama), creative = computed(() => content.value?.creative_video)
const tabs = computed(() => {
  const menus = projectMenus(project.value?.manifest.category || '')
  return drama.value ? [{ key: 'overview', label: '概览' }, ...menus] : menus
})
const activeTab = computed(() => {
  const dramaTab = dramaLocation.value?.tab
  if (dramaTab && dramaTab !== 'list') return tabs.value.find(t => t.key === dramaTab) || tabs.value[0]
  return tabs.value.find(t => t.key === businessKey(project.value?.manifest.category || '', query('tab'), query('kind'))) || tabs.value[0]
})
const creationLabel = computed(() => ({
  script:'剧本创作', image:'创作', music:'创作', video:'拍摄', creative_video:'拍摄', ai_short_drama:'拍摄',
}[project.value?.manifest.category || ''] || '创作'))
const hasDesk = computed(()=>!!project.value && Object.hasOwn(workTypes,project.value.manifest.category))
const deskPage = computed(()=>{
  if(!hasDesk.value)return ''
  const tab=dramaLocation.value?.tab || query('tab')
  // Legacy video links also use the overview from the stage menu.
  if (isVideoFamily(project.value!.manifest.category) && (tab === 'panorama' || tab === 'assets')) return ''
  if(tab==='assets')return 'panorama'
  if(tab==='desk'||tab==='panorama')return tab
  if(!tab && !query('item'))return 'desk'
  return ''
})
const assetView = ref<AssetView>()
watch(projectID, () => { assetView.value = undefined })
const focusObject=ref('')
const shotVersion=ref('')
watch([projectID,focusObject],()=>{ shotVersion.value='' },{flush:'sync'})
watch([projectID,()=>query('target')],([id,key],[prior])=>{
  if (id && prior===id && isVideoFamily(query('category')) && query('tab')!=='desk' && !key) return
  if (id && query('tab')==='desk' && isVideoFamily(query('category')) &&
      (query('category')==='creative_video' ? /^shot\/[a-zA-Z0-9_-]{1,96}$/ : /^board\/[a-zA-Z0-9_-]{1,128}$/).test(key)) {
    focusObject.value=key
    return
  }
  focusObject.value = id && query('tab')==='desk' && ['music','script'].includes(query('category')) &&
    /^[A-Za-z0-9_-]{1,128}(\/[A-Za-z0-9_-]{1,128}){0,4}$/.test(key) ? key : ''
},{immediate:true})
// A shot number can repeat across episodes. Restore only the exact shot that is
// still present in the same project when leaving its professional view.
watch(dramaLocation, (next, from) => {
  if (from?.tab === 'desk') shotVersion.value = ''
  if ((next?.tab !== 'desk' && next?.tab !== 'panorama') || from?.tab !== 'production' || !from.shot ||
      from.projectId !== next.projectId || project.value?.project_id !== next.projectId) return
  const scene = reader.value?.content?.ai_short_drama?.episodes.find(ep => ep.key === from.episode)
    ?.scenes.find(sc => sc.key === from.scene)
  if (scene?.shots.some(sh => sh.key === from.shot)) {
    focusObject.value = ['shot', from.episode, from.scene, from.shot].join('/')
    shotVersion.value = from.query.version || ''
  }
})
const desk = shallowRef<InstanceType<typeof ProjectWorkbench>>()
const shotDrafts = shallowReactive(new Map<string, WorkbenchDraft>())
function confirmExit() {
  return !shotDrafts.size || window.confirm('还有未保存的镜头修改，放弃这些修改并退出项目？')
}
let suspendedDraft: WorkbenchDraft | undefined
function captureDraft() {
  if (!desk.value || signedOut) return
  const draft = desk.value.captureDraft()
  if (draft?.project !== projectID.value) return
  suspendedDraft = draft
  focusObject.value = draft.object
}
function forgetDraft() {
  suspendedDraft = undefined
  if (shotDrafts.size) {
    shotDrafts.clear()
    dashboardHost.setDirty(false)
  }
}
watch(projectID,forgetDraft)
function acceptReader(next:ProjectReader){
  if(next.projectID!==projectID.value||hidden||signedOut||!alive){next.dispose();return}
  reader.value?.dispose()
  reader.value=next
  editRecovery.value=pendingEdit(next.projectID)
}
const objectDetail = computed(() => ['item', 'material', 'setup', 'shot', 'continuity', 'deliverable', 'file', 'fixed', 'run', 'reference', 'candidate', 'lighting', 'package'].some(key => !!dramaParam(key)))
const shared = computed(() => commonMenus.some(t => t.key === activeTab.value?.key))
const dramaMaterial = computed(() => drama.value?.globals.find(g => g.key === dramaParam('material')))
const dramaSetup = computed(() => {
  const owner = dramaMaterial.value
  const key = dramaParam('setup')
  if (!owner || owner.kind !== 'location' || !key) return undefined
  return owner.setups.find(s => s.key === key && (!dramaParam('state') || s.state_key === dramaParam('state'))) || owner.setups.find(s => s.key === key)
})
const dramaState = computed(() => {
  const owner = dramaMaterial.value
  if (!owner) return undefined
  if (dramaParam('lighting')) return owner.states.find(s => s.key === dramaParam('lighting'))
  if (dramaParam('state')) return owner.states.find(s => s.key === dramaParam('state'))
  if (dramaSetup.value) return owner.states.find(s => s.key === dramaSetup.value?.state_key)
  if (appearance(owner)) {
    const paths = new Map(project.value?.manifest.files.map(f => [f.file_id, f.path]))
    const version = materialDetailVersion(owner, dramaParam('version'), id => paths.get(id))
    return owner.states.find(s => s.key === version?.state_key) || owner.states[0]
  }
  return owner.states[0]
})
const childOwnsHeading = computed(() => Boolean(
  drama.value &&
  projectID.value &&
  !loading.value &&
  !error.value &&
  !shared.value &&
  !dramaParam('lighting') &&
  dramaMaterial.value?.kind === 'location' &&
  activeTab.value?.key !== 'script' &&
  (!dramaParam('state') || Boolean(dramaState.value)) &&
  (!dramaParam('setup') || Boolean(dramaSetup.value)),
))
const dramaKindName = computed(() => ({ script: '剧本正文', character: '人物卡片', wardrobe: '服装造型', prop: '道具', location: '场景', sound: '声音', music: '配乐' }[dramaMaterial.value?.kind || 'character']))
const dramaEpisode = computed(() => dramaParam('episode') ? drama.value?.episodes.find(ep => ep.key === dramaParam('episode')) : drama.value?.episodes[0])
const dramaScene = computed(() => dramaEpisode.value?.scenes.find(scene => scene.key === dramaParam('scene')))
const dramaShot = computed(() => dramaScene.value?.shots.find(shot => shot.key === dramaParam('shot')))
const dramaDeliverable = computed(() => drama.value?.deliverables.find(d => d.key === dramaParam('deliverable')))
const dramaVersionLabel = computed(() => {
  const vKey = dramaParam('version')
  if (!vKey) return undefined
  if (dramaMaterial.value) return materialVersionLabel(dramaMaterial.value, vKey, dramaParam('state'))
  if (dramaShot.value) return dramaShot.value.versions.find(v => v.key === vKey)?.label || vKey
  if (dramaDeliverable.value) return dramaDeliverable.value.versions.find(v => v.key === vKey)?.label || vKey
  return vKey
})
const fileTitle = computed(() => {
  const files = project.value?.manifest.files || []
  const id = dramaParam('file')
  return groupedFileLabels(files,content.value?.ai_short_drama).get(id)?.title || files.find(f => f.file_id === id)?.path || '文件详情'
})
const dramaSharedDetail = computed(() => {
  if (dramaParam('file')) return fileTitle.value
  if (dramaParam('fixed')) return '固定修订详情'
  if (dramaParam('run')) return '任务详情'
  if (dramaParam('reference')) return '固定来源引用'
  if (dramaParam('candidate')) return drama.value?.world_candidates.find(c => c.key === dramaParam('candidate'))?.name || '入库候选'
  return undefined
})
const continuityTitle = computed(() => {
  const key = dramaParam('continuity')
  if (!key || !drama.value) return undefined
  const shots = drama.value.episodes.flatMap(episode => episode.scenes.flatMap(scene =>
    scene.shots.map(shot => ({ key: shot.key, title: shot.title, episode, scene }))))
  const rows = continuityTargets(shots, key, dramaParam('episode'), dramaParam('scene'))
  return rows.length === 1 ? rows[0].title : rows.length ? '选择场次' : '连续性详情'
})
const dramaListOrigin = ref('')
const dramaCrumbs = computed(() => {
  if (!drama.value || !project.value || !dramaLocation.value) return []
  return dramaBreadcrumb(dramaLocation.value, {
    work: project.value.manifest.name,
    material: dramaMaterial.value?.name,
    episode: dramaEpisode.value?.title,
    scene: dramaScene.value?.title,
    shot: continuityTitle.value || dramaShot.value?.title,
    deliverable: dramaDeliverable.value?.title,
    state: dramaState.value?.name,
    setup: dramaSetup.value?.label || dramaParam('setup') || undefined,
    version: dramaVersionLabel.value,
    detail: dramaSharedDetail.value,
  }).map((item, i) => ({
    label: item.label,
    to: i === 1 && dramaListOrigin.value ? dramaListOrigin.value : dramaHref(item.to),
  }))
})
const entries = computed<Detail[]>(() => {
  switch (activeTab.value?.key) {
    case 'voice': return music.value?.voice.models || []
    case 'extensions': return character.value?.extensions || []
    case 'songs': return music.value?.songs || []
    case 'mvs': return music.value?.mvs || []
    case 'storyboards': return video.value?.storyboards || []
    default: return []
  }
})
const visibleEntries = computed(() => entries.value.filter(e => (e.title + ' ' + (e.overview || '')).toLocaleLowerCase().includes(query('find').trim().toLocaleLowerCase())))
const detail = computed(() => entries.value.find(d => d.key === query('item')))
const reviewShot = computed(() => dramaParam('view') === 'quality' && !!dramaShot.value && !dramaParam('version'))
const objectTitle = computed(() => dramaParam('file') ? fileTitle.value
  : dramaParam('fixed') ? '固定修订详情' : dramaParam('run') ? '任务详情' : dramaParam('reference') ? '固定来源引用' : dramaParam('candidate') ? drama.value?.world_candidates.find(c => c.key === dramaParam('candidate'))?.name || '入库候选'
  : dramaParam('lighting') ? '环境与灯光' : dramaParam('package') ? '交付包'
  : dramaParam('setup') ? dramaSetup.value?.label || '戏份布景详情'
  : dramaParam('material') ? dramaMaterial.value?.name || '资料详情'
  : reviewShot.value ? '选片'
  : dramaParam('view')==='editing' ? '剪辑'
  : dramaParam('shot') ? dramaShot.value?.versions.find(v => v.key === dramaParam('version'))?.label || dramaShot.value?.title || '镜头详情'
  : dramaParam('deliverable') ? dramaDeliverable.value?.title || '成果详情'
  : dramaParam('continuity') ? continuityTitle.value
  : query('item') && activeTab.value?.key === 'cast' ? video.value?.cast.find(c => c.key === query('item'))?.name || '片中角色详情'
  : image.value?.works.find(w => w.key === query('item'))?.title || detail.value?.title)
const dramaSubtitle = computed(() => {
  if (!drama.value) return ''
  if(deskPage.value&&!drama.value.episodes.length)return ''
  if (dramaSetup.value) return ['戏份布景', dramaMaterial.value?.name, dramaState.value?.name].filter(Boolean).join(' · ')
  if (dramaMaterial.value) return [dramaKindName.value, dramaState.value?.name, dramaVersionLabel.value ? `版本 ${dramaVersionLabel.value}` : ''].filter(Boolean).join(' · ')
  if (reviewShot.value || dramaParam('view')==='editing') return [dramaEpisode.value?.title,dramaScene.value?.title].filter(Boolean).join(' · ')
  if (dramaShot.value) return [dramaEpisode.value?.title, dramaScene.value?.title, dramaShot.value.duration_seconds != null ? `${dramaShot.value.duration_seconds} 秒` : '', dramaVersionLabel.value ? `版本 ${dramaVersionLabel.value}` : ''].filter(Boolean).join(' · ')
  if (dramaDeliverable.value) {
    const item = dramaDeliverable.value
    const selected = item.versions.find(v => v.key === item.selected_version_key)
    const key = dramaParam('version')
    const shown = key ? item.versions.find(v => v.key === key) : item.selected_version_key ? selected : item.versions.at(-1)
    if (!key && item.selected_version_key && !selected) return '当前修订缺少选用版'
    if (key && !shown) return '当前修订没有此成果版本'
    if (!shown) return item.delivery_record_file_ids.length ? '本项有交付记录' : '尚未登记实际交付回执'
    if (shown === selected) return '项目选用 · ' + shown.label
    return '正在查看 · ' + shown.label + (selected ? '　/　项目选用 · ' + selected.label : '　/　尚未选用')
  }
  const scenes = drama.value.episodes.reduce((n, e) => n + e.scenes.length, 0)
  const shots = drama.value.episodes.reduce((n, e) => n + e.scenes.reduce((n, s) => n + s.shots.length, 0), 0)
  const section = (deskPage.value==='panorama'?'全景':deskPage.value?creationLabel.value:'') || (dramaLocation.value?.tab === 'music' ? '项目配乐' :
    dramaLocation.value?.tab === 'overview' ? '概览' : (activeTab.value?.label || '概览'))
  const base = `${drama.value.episodes.length} 集 · ${scenes} 场 · ${shots} 镜 · ${section}`
  if (dramaParam('view') === 'spaces') return `${base} · 场景白模与灯光`
  if (dramaScene.value) return [base, dramaEpisode.value?.title, dramaScene.value.title].filter(Boolean).join(' · ')
  return base
})
const namespace= computed(()=>query('scope')||(!query('category')&&!dramaLocation.value&&search.value?'search':''))
const family = computed(()=>isVideoFamily(project.value?.manifest.category||''))
const allowCreation=ref(false)
const otherTypes=computed(()=>[...new Set(items.value.map(i=>i.category).filter(k=>!isCategory(k)))])
const typeTitles:Record<string,string>={scene:'片场',blender:'三维工程',world:'世界工程',digital_world:'数字世界工程',reference:'参考资料',tryon:'试衣', 'game-art':'游戏美术','blender-exam':'三维练习',comfyui_t4:'图像工作流',test:'测试作品'}
const directoryFormats=computed(()=>formatsFor(filter.value==='video'?'creative_video':filter.value))
const formatTitle=(item:ProjectItem)=>item.production_format && Object.hasOwn(formats,item.production_format)
  ? formats[item.production_format as keyof typeof formats] : typeTitles[item.category]||categoryName(item.category)
const filtered = computed(() => selectProjects(items.value.filter(item=>inDirectory(item,filter.value,namespace.value,query('format'))), search.value, sort.value))
const shown = computed(() => filtered.value.slice(0, visibleCount.value))
const displayTime = (time?: string) => time && Number.isFinite(Date.parse(time)) ? new Date(time).toLocaleString('zh-CN') : '更新时间未知'
const resultKind = computed(() => ['extensions', 'works'].includes(activeTab.value?.key || '') ? 'image' : ['songs', 'voice'].includes(activeTab.value?.key || '') ? 'audio' : 'video')
const fromProject = computed(() => isProjectID(query('from')) && isProjectID(query('fromRevision')) ? { id: query('from'), revision: query('fromRevision'), name: query('fromName') || '创意视频' } : null)
const fromSourceReference = computed(() => /^project:(cast|character|music|production|mvcast):[^\u0000-\u001f\u007f]+$/.test(query('fromReference')) ? query('fromReference') : undefined)
const fromDramaReturn = computed(() => dramaCharacterReturnRoute(route.query.fromDrama))
const assigningToDrama = ref(false)
const reviewingCharacter = ref(false)
watch(() => projectID.value, () => {
  assigningToDrama.value = false
  reviewingCharacter.value = false
})
function characterAssigned(target: { dramaProjectId: string; dramaRevisionId: string; characterKey: string }) {
  assigningToDrama.value = false
  void router.push({ path: `/ai_short_drama/${target.dramaProjectId}/materials/character/${target.characterKey}` })
}
function characterReviewed() {
  reviewingCharacter.value = false
  reloadProject()
}
const value = (text?: string | null) => text?.trim() ? text : '未填写'
const duration = (seconds?: number | null) => seconds == null ? '时长未填写' : `${seconds} 秒`
function link(change: Record<string, string | undefined>) {
  const clean = { ...(query('tab')==='desk' && (isVideoFamily(query('category')) || ['script','music'].includes(query('category'))) ? {target:undefined} : {}), ...change, revision:undefined, fixed:undefined }
  const drama = dramaBrowserTarget(route.fullPath, clean)
  if (drama) return drama
  return { path: '/projects', query: { ...route.query, publish: undefined, publication: undefined, ...clean } }
}
const listLink = computed(() => link({ fromMusic: undefined, category: project.value?.manifest.category || filter.value, file: undefined, fixed: undefined, run: undefined, reference: undefined, candidate: undefined, lighting: undefined, edit: undefined, variant: undefined, package: undefined, project: undefined, revision: undefined, tab: undefined, item: undefined, episode: undefined, scene: undefined, shot: undefined, from: undefined, fromRevision: undefined, fromName: undefined, fromItem: undefined, fromReference: undefined, fromCategory: undefined, material: undefined, state: undefined, setup: undefined, version: undefined, compare: undefined, deliverable: undefined, kind: undefined, find: undefined, fileType: undefined, status: undefined, view: undefined, purpose: undefined, segment: undefined, continuity: undefined, returnMaterial: undefined, extFilter: undefined }))
// A link carries a position, never a grant. Both the project and the movie
// are read again on entry, even after returning to the same list.
let recentTask: RecentTask | undefined
let movieClick: {project:string; key:string} | undefined
function rememberMovie(event:MouseEvent, project:string, key:string) {
  if (!event.button && !event.ctrlKey && !event.shiftKey && !event.altKey && !event.metaKey)
    movieClick = {project, key}
}
function openProject(item: ProjectItem, stage?: 'desk' | 'overview') { return link({ category:item.category, file: undefined, fixed: undefined, run: undefined, reference: undefined, candidate: undefined, lighting: undefined, edit: undefined, variant: undefined, package: undefined, project: item.project_id, revision: undefined, tab: stage ?? (item.category==='ai_short_drama'?'panorama':Object.hasOwn(workTypes,item.category)?'desk':undefined), item: undefined, episode: undefined, scene: undefined, shot: undefined, material: undefined, state: undefined, setup: undefined, version: undefined, compare: undefined, deliverable: undefined, kind: undefined, find: undefined, fileType: undefined, status: undefined, view: undefined, purpose: undefined, segment: undefined, continuity: undefined, returnMaterial: undefined, extFilter: undefined }) }
const galleryFilter = computed(() => extFilter(query('extFilter')))
function galleryFilterLink(next: ExtFilter) { return link({ extFilter: next === 'all' ? undefined : next }) }
function galleryAlbumLink(key: string) { return link({ tab: 'extensions', item: key }) }
const focusByPath = new Map<string, string>()
function rememberSource(event: MouseEvent) {
  const source = (event.target as Element).closest<HTMLAnchorElement>('a[href]')
  if (dramaLocation.value && source) focusByPath.set(route.fullPath, source.getAttribute('href') || '')
}
const positions = new Map<string, number>()
const listViews = new Map<string, { q?: string; sort?: string; shown?: string }>()
const businessViews = new Map<string, Record<string, string>>()
const businessViewKeys = ['item', 'episode', 'scene', 'shot', 'material', 'state', 'setup', 'version', 'compare', 'deliverable', 'kind', 'find', 'fileType', 'status', 'view', 'purpose', 'segment', 'continuity', 'returnMaterial', 'file', 'fixed', 'run', 'reference', 'candidate', 'lighting', 'edit', 'variant', 'package', 'extFilter']
function businessViewKey(project: string, tab: string) { return JSON.stringify([project, tab]) }
const stageMenu = ref<HTMLElement>()
watch([stageMenu, () => route.fullPath], () => {
  const menu = stageMenu.value
  if (!menu || menu.scrollWidth <= menu.clientWidth) return
  const active = menu.querySelector<HTMLElement>('[aria-current="step"]')
  if (active) menu.scrollLeft += active.getBoundingClientRect().left - menu.getBoundingClientRect().left + (active.offsetWidth - menu.clientWidth)/2
}, {flush:'post'})
function filmDeskLink() {
  const legacy = project.value?.manifest.category === 'video'
  const key = query(legacy ? 'item' : 'shot')
  const shot = legacy ? reader.value?.content?.video?.storyboards : reader.value?.content?.creative_video?.shots
  const target = key && shot?.some(t => t.key === key) ? (legacy ? 'board/' : 'shot/') + key : focusObject.value
  return menuLink('desk', {target: target || ''})
}
function focusWork(key:string) {
  focusObject.value = key
  if (family.value && deskPage.value === 'desk' && key !== query('target') && /^(shot|board)\/[A-Za-z0-9_-]+$/.test(key))
    void router.replace({path:route.path,query:{...route.query,target:key}})
}
function menuLink(tab: string, position?: Record<string, string>) {
  if (position) return link({ ...Object.fromEntries(businessViewKeys.map(key => [key, undefined])), tab, ...position })
  if (dramaLocation.value) return link({ ...Object.fromEntries(businessViewKeys.map(key => [key, undefined])), tab })
  return link({ ...Object.fromEntries(businessViewKeys.map(key => [key, undefined])), tab, ...(businessViews.get(businessViewKey(projectID.value, tab)) || {}) })
}
const scope = appSDK.context.get()
const scrollStorageKey = `project.scroll:${JSON.stringify([scope.userId, scope.organizationId, scope.stationId, scope.installationId, scope.contextRevision])}`
const reloadKey = scrollStorageKey + ':shooting'
function rememberShot(event: PageTransitionEvent) {
  if (event.persisted || hidden || signedOut || deskPage.value !== 'desk' ||
      !projectID.value || project.value?.project_id !== projectID.value ||
      !hasShot(reader.value?.content ?? null, focusObject.value)) return
  try {
    sessionStorage.setItem(reloadKey, JSON.stringify({
      project: projectID.value, path: appSDK.navigation.get().path, focus: focusObject.value, at: Date.now(),
    }))
  } catch { /* The current address remains usable without storage. */ }
}
if (typeof window !== 'undefined') {
  const tabWindow = window
  tabWindow.addEventListener?.('pagehide', rememberShot)
  onBeforeUnmount(() => tabWindow.removeEventListener?.('pagehide', rememberShot))
}
let reloadFocus: string | undefined
try {
  reloadFocus = takeReloadShot(sessionStorage, reloadKey, projectID.value, appSDK.navigation.get().path)
} catch { /* Missing or unreadable tab state. */ }
const viewsKey = scrollStorageKey + ':views'
const businessViewsKey = scrollStorageKey + ':business'
try { const stored: unknown = JSON.parse(sessionStorage.getItem(businessViewsKey) || '[]'); if (Array.isArray(stored)) for (const entry of stored.slice(-80)) { if (!Array.isArray(entry) || typeof entry[0] !== 'string' || entry[0].length > 512 || !entry[1] || typeof entry[1] !== 'object') continue; const view = Object.fromEntries(Object.entries(entry[1]).filter(([key, value]) => businessViewKeys.includes(key) && typeof value === 'string' && value.length <= 4096)) as Record<string, string>; businessViews.set(entry[0], view) } } catch { /* Keep in memory. */ }
try { const stored = JSON.parse(sessionStorage.getItem(viewsKey) || '{}'); for (const [category, view] of Object.entries(stored)) { if (isCategory(category) && view && typeof view === 'object') { const v = view as Record<string, unknown>; listViews.set(category, { q: typeof v.q === 'string' ? v.q.slice(0, 256) : undefined, sort: v.sort === 'name' ? 'name' : undefined, shown: typeof v.shown === 'string' && /^\d{1,6}$/.test(v.shown) ? v.shown : undefined }) } } } catch { /* Storage is optional. */ }
try {
  const stored: unknown = JSON.parse(sessionStorage.getItem(scrollStorageKey) || '[]')
  if (Array.isArray(stored)) for (const entry of stored.slice(-60)) {
    if (Array.isArray(entry) && typeof entry[0] === 'string' && entry[0].length <= 4096 && typeof entry[1] === 'number' && Number.isFinite(entry[1]) && entry[1] >= 0) positions.set(entry[0], entry[1])
  }
} catch { /* Navigation works without browser storage. */ }
onBeforeRouteLeave((_to, from) => {
  if (!confirmExit()) return false
  positions.set(from.fullPath, dashboardHost.getScroll())
  try { sessionStorage.setItem(scrollStorageKey, JSON.stringify([...positions])) } catch { /* Retain current navigation context. */ }
})
onBeforeRouteUpdate((to, from) => {
  const destination = parseDramaPath(to.fullPath)?.projectId || to.query.project
  if (destination !== projectID.value && !confirmExit()) return false
  if (!from.query.project && isCategory(String(from.query.category))) { listViews.set(String(from.query.category), { q: typeof from.query.q === 'string' ? from.query.q : undefined, sort: typeof from.query.sort === 'string' ? from.query.sort : undefined, shown: typeof from.query.shown === 'string' ? from.query.shown : undefined }); try { sessionStorage.setItem(viewsKey, JSON.stringify(Object.fromEntries(listViews))); sessionStorage.setItem(viewsKey + ':last', String(from.query.category)) } catch { /* Keep in memory. */ } }
  if (signedOut) return
  const fromDrama = parseDramaPath(from.fullPath)
  const fromProject = fromDrama?.projectId || (typeof from.query.project === 'string' ? from.query.project : '')
  if (fromProject) {
    const fromTab = fromDrama?.tab && fromDrama.tab !== 'list' && fromDrama.tab !== 'overview' ? fromDrama.tab : businessKey(String(from.query.category), String(from.query.tab || ''), String(from.query.kind || ''))
    const key = businessViewKey(fromProject, fromTab)
    businessViews.delete(key); businessViews.set(key, Object.fromEntries(businessViewKeys.flatMap(key => typeof from.query[key] === 'string' ? [[key, from.query[key]]] : [])) as Record<string, string>)
    while (businessViews.size > 80) businessViews.delete(businessViews.keys().next().value!)
    try { sessionStorage.setItem(businessViewsKey, JSON.stringify([...businessViews])) } catch { /* Keep in memory. */ }
  }
  positions.delete(from.fullPath); positions.set(from.fullPath, dashboardHost.getScroll())
  while (positions.size > 60) positions.delete(positions.keys().next().value!)
  try { sessionStorage.setItem(scrollStorageKey, JSON.stringify([...positions])) } catch { /* Keep in-memory positions. */ }
  const view = restoredListView(to.query, from.query, listViews)
  if (view) return { path: to.path, query: { ...to.query, ...view } }
})
async function restoreScroll() {
  await nextTick()
  if (!alive) return
  dashboardHost.restoreScroll(positions.get(route.fullPath) || 0)
  const href = focusByPath.get(route.fullPath)
  if (href) {
    Array.from(document.querySelectorAll<HTMLAnchorElement>('.project-browser a[href]'))
      .find(a => a.getAttribute('href') === href)?.focus({ preventScroll: true })
  }
}
// Keep search, sort and scroll state across navigation, never a prior grant.
function clearList() {
  listRequest++
  listLoading.value = false; listReady.value = false; items.value = []; listError.value = ''
}
// A visible card reopens the exact revision after listing. A newer denial
// takes effect immediately, but a cover can never grant additional access.
function coverAccess(item: ProjectItem, rights: Pick<ProjectItem, 'can_write' | 'can_delete'> | 401 | 403) {
  if (!items.value.includes(item)) return
  if (rights === 401) { logout(); return }
  if (rights === 403) { items.value = items.value.filter(row => row !== item); return }
  const lostWrite = item.can_write && rights.can_write === false
  const lostDelete = item.can_delete && rights.can_delete === false
  if (!lostWrite && !lostDelete) return
  if (lostWrite) item.can_write = false
  if (lostDelete) item.can_delete = false
  triggerRef(items)
}
async function loadList() {
  if (!alive || signedOut || hidden || projectID.value) return
  clearList()
  const current = listRequest, category = filter.value
  if (category && !isCategory(category)) return
  listLoading.value = true
  try {
    allowCreation.value=false
    const all = await collectProjects(undefined, async args => {
      const result = await callTool<{items:ProjectItem[],next_cursor?:string}>('project.list',{...args, deleted:deletedFilter.value, ...(!args.cursor&&!deletedFilter.value?{include_creation_groups:true}:{})})
      if(!args.cursor&&current===listRequest&&!deletedFilter.value){
        try { allowCreation.value=creationDestinations(result).length>0 } catch { allowCreation.value=false }
      }
      return result
    }, () => alive && !signedOut && current === listRequest)
    if (!alive || current !== listRequest) return
    items.value = all; listReady.value = true
  } catch (cause) { if (alive && current === listRequest) listError.value = readerError(cause) }
  finally { if (alive && current === listRequest) { listLoading.value = false; void restoreScroll() } }
}
async function loadProject() {
  captureDraft()
  const chosen = movieClick
  movieClick = undefined
  const restore = reloadFocus
  reloadFocus = undefined
  const initialRoute = route.fullPath
  if (props.testReader) { reader.value = props.testReader; return }
  const current = ++request
  reader.value?.dispose(); reader.value = null; error.value = ''; loading.value = false; editRecovery.value = false
  if (signedOut || hidden) return
  if (!projectID.value) { void loadList(); return }
  clearList()
  loading.value = true
  recentTask = undefined
  const next = new ProjectReader(projectID.value)
  reader.value = next
  try {
    await next.load()
    if (!alive || current !== request) return
    const opened = next.project!
    recentTask = opened.latest_video_run_id && opened.revision_id === opened.head_revision_id
      ? {project:opened.project_id, revision:opened.revision_id, run:opened.latest_video_run_id} : undefined
    if (!next.project?.can_write || next.project.production_phase) forgetDraft()
    triggerRef(reader)
    editRecovery.value = pendingEdit(projectID.value)
    const pinnedCategory = dramaLocation.value?.projectId ? next.project!.manifest.category === 'ai_short_drama' : query('category') === next.project!.manifest.category
    const hasLegacyRevision = Boolean(query('revision') || dramaLocation.value?.query.revision)
    if (chosen?.project === opened.project_id && initialRoute === route.fullPath && dramaLocation.value?.tab === 'desk' && pinnedCategory)
      focusObject.value = chosen.key
    else if (restore && pinnedCategory && !hasLegacyRevision && initialRoute === route.fullPath &&
        deskPage.value === 'desk' && hasShot(next.content, restore)) focusWork(restore)
    if (!pinnedCategory || hasLegacyRevision) await router.replace(link({ revision: undefined, category: next.project!.manifest.category }))
  } catch (cause) { if (alive && current === request) { if (accessStatus(cause)) { forgetDraft(); auditionPositions.clear() }; next.dispose(); reader.value = null; error.value = readerError(cause) } }
  finally { if (alive && current === request) { loading.value = false; void restoreScroll() } }
}
function logout() {
  recentTask = movieClick = undefined
  dramaListOrigin.value = ''
  assetView.value = undefined
  forgetDraft()
  signedOut = true; request++; listRequest++; reader.value?.dispose(); reader.value = null
  closeEdit(); items.value = []; listReady.value = false; loading.value = false; listLoading.value = false
  catalogMessage.value=''
  auditionPositions.clear(); positions.clear(); listViews.clear(); businessViews.clear(); clearGalleryCache()
  try { sessionStorage.removeItem(reloadKey); sessionStorage.removeItem(scrollStorageKey); sessionStorage.removeItem(viewsKey); sessionStorage.removeItem(viewsKey + ':last'); sessionStorage.removeItem(businessViewsKey) } catch { /* Storage can be disabled. */ }
  error.value = '当前会话已退出，请登录后刷新。'; listError.value = error.value
}
function retry() { signedOut = false; clearGalleryCache(); if (projectID.value) void loadProject(); else void loadList() }
function creativeSaved() { reloadProject(); void router.replace(link({ tab: query('tab') || 'brief' })) }
watch([projectID, filter, deletedFilter], ([id], [previous]) => {
  if (!id || id !== previous) void loadProject()
}, { immediate: true })
watch(() => route.fullPath, (next, previous) => {
  catalogMessage.value=''
  const from = parseDramaPath(previous), to = parseDramaPath(next)
  if (to?.projectId !== from?.projectId)
    dramaListOrigin.value = from?.tab === 'list' && to?.projectId ? previous : ''
  if (to?.view === 'editing' && from?.view === 'editing' && to.projectId === from.projectId &&
      to.query.revision === from.query.revision && to.episode === from.episode) return
  // Selecting a storyboard card changes its notes in place, not the page position.
  if (to?.view === 'boards' && from?.view === 'boards' && to.shot && !to.query.version && !from.query.version &&
      to.projectId === from.projectId && to.episode === from.episode && to.scene === from.scene) return
  if (!loading.value && !listLoading.value) void restoreScroll()
})
const stopContext = appSDK.context.subscribe(next => { if (JSON.stringify([next.userId, next.organizationId, next.stationId, next.installationId, next.contextRevision]) !== JSON.stringify([scope.userId, scope.organizationId, scope.stationId, scope.installationId, scope.contextRevision])) logout() })
const unsubscribe = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden' || event === 'dispose') {
    navigationRequest?.abort()
    if (!signedOut) { positions.set(route.fullPath, dashboardHost.getScroll()); try { sessionStorage.setItem(scrollStorageKey, JSON.stringify([...positions])) } catch { /* Keep in memory. */ } }
  }
  if (event === 'dispose') logout()
  if (event === 'hidden') { recentTask = movieClick = undefined; captureDraft(); hidden = true; clearList(); editGeneration++; editingReader.value?.dispose(); editingReader.value = undefined; editLoading.value = false; request++; reader.value?.dispose(); reader.value = null; loading.value = false }
  if (event === 'active') { hidden = false; if (projectID.value) void loadProject(); else void loadList() }
})
const isImeComposing = ref(false), activeCardIndex = ref(0)
function onSearchKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
}
function onProjectSearchInput(e: Event) {
  if (isImeComposing.value) return
  void router.replace(link({ q: (e.target as HTMLInputElement).value || undefined, shown: undefined }))
}
function onProjectSearchCompositionEnd(e: CompositionEvent) {
  isImeComposing.value = false
  void router.replace(link({ q: (e.target as HTMLInputElement).value || undefined, shown: undefined }))
}
function onBusinessFindInput(e: Event) {
  if (isImeComposing.value) return
  void router.replace(link({ find: (e.target as HTMLInputElement).value || undefined }))
}
function onBusinessFindCompositionEnd(e: CompositionEvent) {
  isImeComposing.value = false
  void router.replace(link({ find: (e.target as HTMLInputElement).value || undefined }))
}
function onGridKeydown(e: KeyboardEvent) {
  if (e.isComposing || e.keyCode === 229) return
  if (!['ArrowRight', 'ArrowLeft', 'ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
  const grid = e.currentTarget as HTMLElement | null
  if (!grid) return
  const cards = Array.from(grid.querySelectorAll<HTMLElement>('.project-card'))
  const current = (e.target as HTMLElement | null)?.closest<HTMLElement>('.project-card')
  const idx = current ? cards.indexOf(current) : activeCardIndex.value
  if (idx < 0 || !cards.length) return
  e.preventDefault()
  const cols = Math.max(1, getComputedStyle(grid).gridTemplateColumns.split(' ').filter(Boolean).length || 3)
  let next = idx
  if (e.key === 'ArrowRight') next = Math.min(cards.length - 1, idx + 1)
  else if (e.key === 'ArrowLeft') next = Math.max(0, idx - 1)
  else if (e.key === 'ArrowDown') next = Math.min(cards.length - 1, idx + cols)
  else if (e.key === 'ArrowUp') next = Math.max(0, idx - cols)
  else if (e.key === 'Home') next = 0
  else if (e.key === 'End') next = cards.length - 1
  activeCardIndex.value = next
  const card = cards[next]
  if (card) (card.querySelector<HTMLElement>('.card-main') || card).focus()
}
onBeforeUnmount(() => { forgetDraft(); closeEdit(); alive = false; request++; listRequest++; navigationRequest?.abort(); reader.value?.dispose(); unsubscribe(); stopContext() })
</script>

<template>
  <main class="main project-browser" @click.capture="rememberSource" :class="{ 'drama-browser': drama, 'video-browser': video }">
    <div class="workspace">
      <nav class="breadcrumbs" aria-label="面包屑">
        <template v-if="dramaCrumbs.length">
          <template v-for="(item, index) in dramaCrumbs" :key="`${index}:${item.label}`">
            <RouterLink v-if="index < dramaCrumbs.length - 1" :to="item.to">{{ item.label }}</RouterLink>
            <span v-else aria-current="page">{{ item.label }}</span>
            <span v-if="index < dramaCrumbs.length - 1">/</span>
          </template>
        </template>
        <template v-else>
          <RouterLink to="/projects">项目管理</RouterLink><span>/</span>
          <template v-if="projectID">
          <template v-if="fromProject"><RouterLink :to="link({ category: sourceReturnCategory(query('fromCategory')), project: fromProject.id, revision: fromProject.revision, tab: fromSourceReference ? 'references' : 'cast', item: fromSourceReference ? undefined : query('fromItem') || undefined, reference: fromSourceReference, from: undefined, fromRevision: undefined, fromName: undefined, fromItem: undefined, fromReference: undefined, fromCategory: undefined })">{{ fromProject.name }}</RouterLink><span>/</span></template>
          <template v-if="fromDramaReturn"><RouterLink to="/ai_short_drama">短剧制作</RouterLink><span>/</span>
            <RouterLink data-testid="return-to-drama-character" :to="fromDramaReturn">短剧人物</RouterLink><span>/</span>
          </template>
          <RouterLink v-else :to="{ ...listLink, query: { ...listLink.query, category: project?.manifest.category || filter || undefined } }">{{ categoryName(project?.manifest.category || filter) }}</RouterLink><span>/</span>
          <template v-if="objectDetail"><RouterLink :to="link({ item: undefined, material: undefined, shot: undefined, scene: undefined, continuity: undefined, deliverable: undefined, file: undefined, fixed: undefined, run: undefined, reference: undefined, candidate: undefined, lighting: undefined, package: undefined, state: undefined, version: undefined, compare: undefined, tab: undefined, kind: undefined, extFilter: undefined })">{{ project?.manifest.name || '项目' }}</RouterLink><span>/</span><RouterLink :to="link({ item: undefined, material: undefined, shot: undefined, scene: undefined, continuity: undefined, deliverable: undefined, file: undefined, fixed: undefined, run: undefined, reference: undefined, candidate: undefined, lighting: undefined, package: undefined, state: undefined, version: undefined, compare: undefined })">{{ activeTab?.label }}</RouterLink><span>/</span><span aria-current="page">{{ objectTitle || '详情' }}</span></template>
          <span v-else aria-current="page">{{ project?.manifest.name || '项目' }}</span>
          </template>
          <span v-else aria-current="page">{{ listCategory.label }}</span>
        </template>
      </nav>
      <ProjectLifecycleDialog v-if="!projectID || project?.manifest.category!=='ai_short_drama'" ref="lifecycleDialog" @changed="lifecycleChanged" />
      <header v-if="!childOwnsHeading" class="heading">
        <div class="heading-left"><h1>{{ projectID ? (objectTitle || project?.manifest.name || '项目') : listCategory.label }}</h1><p v-if="drama" class="tabular-nums" :class="{ 'delivery-subtitle': dramaDeliverable }">{{ dramaSubtitle }}</p><p v-else-if="!projectID">{{ listCategory.description }}</p></div>
        <div v-if="character||!projectID" class="reference-row">
          <button v-if="character && projectID" class="btn" data-testid="project-refresh" :disabled="loading" @click="retry">刷新</button>
          <button v-if="character && projectID" class="btn primary" data-testid="assign-character-to-drama" @click="assigningToDrama = true">用于影视剧人物</button>
          <button v-if="character && project?.can_write" class="btn" data-testid="open-character-review" @click="reviewingCharacter = true">补录审定依据</button>
          <button v-if="!projectID && !deletedFilter && allowCreation" class="btn primary" @click="creating = true">＋ 新建项目</button>
        </div>
      </header>

      <div v-if="project && editRecovery" class="revision-notice"><p>有一项原保存结果待确认，可在此固定修订继续查询和恢复。</p><button class="btn" :disabled="editLoading" @click="editCurrent('rename')">查询或恢复原保存</button></div>
      <template v-if="!projectID">
        <p v-if="catalogMessage" role="status">{{catalogMessage}}</p>
        <ScorePicker v-if="filter==='music' && !deletedFilter" />
        <div class="list-tools project-list-tools">
          <select aria-label="查找范围" :value="namespace" @change="router.replace(link({scope:($event.target as HTMLSelectElement).value||undefined,shown:undefined,format:undefined}))">
            <option value="">本分类</option><option value="search">跨类查找</option>
            <option v-for="kind in otherTypes" :key="kind" :value="'type-'+kind">{{ typeTitles[kind]||'其他作品' }}</option>
          </select>
          <select v-if="!namespace&&directoryFormats.length" aria-label="作品形式" :value="query('format')" @change="router.replace(link({format:($event.target as HTMLSelectElement).value||undefined,shown:undefined}))">
            <option value="">全部形式</option><option v-for="key in directoryFormats" :key="key" :value="key">{{ formats[key] }}</option>
          </select>
          <input :value="search" type="search" aria-label="搜索项目名称" placeholder="搜索项目名称" @compositionstart="isImeComposing = true" @compositionend="onProjectSearchCompositionEnd" @keydown="onSearchKeydown" @input="onProjectSearchInput">
          <div class="list-summary"><label class="list-sort"><span class="muted">范围</span><select aria-label="项目范围" :value="deletedFilter ? 'deleted' : 'active'" @change="router.replace(link({ deleted: ($event.target as HTMLSelectElement).value === 'deleted' ? 'true' : undefined, shown: undefined }))"><option value="active">当前项目</option><option value="deleted">已删除项目</option></select></label>
            <span class="muted tabular-nums" role="status">{{ listLoading ? '正在读取完整项目目录…' : listReady ? '共 ' + filtered.length + ' 个项目' : '' }}</span>
            <label class="list-sort"><span class="muted">排序</span><select aria-label="项目排序" :value="sort" @change="router.replace(link({ sort: ($event.target as HTMLSelectElement).value, shown: undefined }))"><option value="updated">最近更新</option><option value="name">名称</option></select></label>
          </div>
        </div>
        <div v-if="listError" class="state error" role="alert">{{ listError }}<button class="btn" @click="retry">重试</button></div>
        <div v-if="listLoading && !items.length" class="state" role="status">正在读取项目…</div>
        <div v-else-if="!filtered.length && !listError && !listLoading" class="state">{{ search ? '没有匹配的项目。' : filter ? '暂无' + listCategory.label + '项目。' : '暂无可访问的项目。' }}</div>
        <div class="cards project-grid" data-roving-grid="true" @keydown="onGridKeydown">
          <article v-for="(item, index) in shown" :key="item.project_id" class="project-card-wrap"><div v-if="deletedFilter" class="project-card roving-item" :tabindex="index === activeCardIndex ? 0 : -1"><div class="card-text"><small>已删除</small><h2>{{ item.name }}</h2><button v-if="item.can_delete" class="btn" @click="lifecycleDialog?.open(item, 'restore')">恢复项目</button></div></div><div v-else :key="`${item.project_id}:${item.head_revision_id}`" class="project-card">
            <ProjectCover v-slot="{ movie, status }" :project="item" :recent="recentTask" @access="coverAccess">
              <div class="card-text">
                <RouterLink class="card-main roving-item" :tabindex="index === activeCardIndex ? 0 : -1" :to="openProject(item)" @focus="activeCardIndex = index">
                  <small>{{ formatTitle(item) }}</small><h2 :title="item.name">{{ item.name }}</h2>
                </RouterLink>
                <RouterLink v-if="movie" class="play-card" data-testid="card-movie" :to="openProject(item,'desk')" :title="movie.label"
                  @focus="activeCardIndex = index" @click.capture="rememberMovie($event, item.project_id, movie.key)">
                  <span aria-hidden="true">▶ </span>{{ movie.label }}
                </RouterLink>
                <RouterLink v-else-if="isVideoFamily(item.category)" class="play-card" data-testid="card-panorama"
                  :to="openProject(item,'overview')" @focus="activeCardIndex = index">项目全景 <span aria-hidden="true">↗</span></RouterLink>
                <small v-else-if="item.category==='ai_short_drama'" class="cover-progress" :data-testid="status ? 'card-progress' : undefined">{{ status }}</small>
                <small class="tabular-nums">{{ item.updated_at ? '更新于 ' : '' }}{{ displayTime(item.updated_at) }}</small>
              </div>
            </ProjectCover>
          </div><details v-if="!deletedFilter && (item.can_write || item.can_delete)" class="card-menu"><summary :aria-label="item.name + ' 的操作'">···</summary><button v-if="item.can_write" :disabled="editLoading" @click="editProject(item, 'rename')">重命名</button><button v-if="item.can_write" :disabled="editLoading" @click="editProject(item, 'cover')">修改封面</button><DramaCatalogChat v-if="item.category==='ai_short_drama' && filter==='ai_short_drama' && !signedOut" :items="[item]" :visible="[item]" :ready="listReady && !listLoading && !listError" :remove="removeFromCatalog" @changed="catalogChanged" /><button v-if="item.can_delete" :data-testid="'delete-card-'+index" @click="lifecycleDialog?.open(item, 'delete')">删除项目</button></details></article>
        </div>
        <div v-if="filtered.length > visibleCount" class="more"><span class="tabular-nums">已显示 {{ shown.length }} / {{ filtered.length }} 个项目</span><button class="btn" :disabled="listLoading" @click="router.replace(link({ shown: String(visibleCount + 12) }))">加载更多</button></div>
      </template>
      <div v-else-if="loading" class="state" role="status">正在读取项目…</div>
      <div v-else-if="error" class="state error" role="alert">{{ error }}<button class="btn" @click="retry">重试</button></div>
      <template v-else-if="project && reader">
        <div v-if="navigationError" class="state error" role="alert">{{ navigationError }}</div>
        <RouterLink v-if="musicReturnRoute(route.query.fromMusic)" class="btn" :to="musicReturnRoute(route.query.fromMusic)!">返回来源作品</RouterLink>
        <DramaStageNav v-if="drama && dramaLocation" :location="dramaLocation" :focus="focusObject" />
        <nav v-else-if="family" ref="stageMenu" class="business-tabs family-stages" aria-label="作品阶段">
          <RouterLink v-for="stage in videoStages" :key="stage.key"
            :to="stage.key==='shots' ? filmDeskLink() : menuLink(stage.key)"
            :aria-current="stage.key===(deskPage==='desk'?'shots':deskPage==='panorama'?'overview':activeTab?.key)?'step':undefined"
            :class="{active:stage.key===(deskPage==='desk'?'shots':deskPage==='panorama'?'overview':activeTab?.key)}">
            <DramaIcon :kind="stage.icon"/>{{ stage.label }}</RouterLink>
        </nav>
        <nav v-else-if="hasDesk || !objectDetail || image" class="business-tabs" aria-label="项目业务">
          <template v-if="hasDesk">
            <RouterLink :to="menuLink('panorama')" :class="{active:deskPage==='panorama'}">全景</RouterLink>
            <RouterLink :to="menuLink('desk')" :class="{active:deskPage==='desk'}">{{creationLabel}}</RouterLink>
          </template>
          <RouterLink v-for="tab in tabs.filter(t=>!['desk','runs','references'].includes(t.key))" :key="tab.key" :class="{active:!deskPage && activeTab?.key===tab.key}" :to="menuLink(tab.key)">{{tab.label}}</RouterLink>
        </nav>
        <ProjectWorkbench v-if="deskPage" ref="desk" :suspended="suspendedDraft" :shot-drafts="shotDrafts" @resumed="suspendedDraft = undefined" :key="project.project_id" :reader="reader" :page="deskPage" :link="menuLink" :shot-version="shotVersion" :focus="focusObject" @update:focus="focusWork" v-model:asset-view="assetView" @saved="acceptReader" @denied="logout" />
        <template v-else>
        <nav v-if="!character&&!objectDetail" class="work-tools" aria-label="作品资料">
          <RouterLink v-if="family && activeTab?.key==='delivery'" :to="menuLink('files')">工程与文件</RouterLink>
          <RouterLink v-if="activeTab?.key==='files'" :to="{path:'/workspace',query:{project:projectID}}">本机工作副本</RouterLink>
          <RouterLink v-if="project.manifest.run_refs?.length&&['files','overview','shots'].includes(activeTab?.key||'')" :to="menuLink('runs')">制作任务 · {{project.manifest.run_refs.length}}</RouterLink>

        </nav>
        <ProjectShared v-if="shared" :reader="reader" :tab="activeTab!.key" />
        <VideoOverview v-else-if="family&&activeTab?.key==='overview'" :focus="focusObject" :reader="reader" :link="menuLink" />
        <template v-else-if="!reader.content && project.manifest.category === 'creative_video'">
          <CreativeVideoEditor v-if="activeTab?.key==='brief' && project.can_write && project.head_revision_id===project.revision_id" :reader="reader" @saved="creativeSaved" />
          <section v-else class="panel">
            <h2>{{ activeTab?.label }}</h2>
            <p class="muted">{{emptyStage(activeTab?.key)}}</p>
            <RouterLink v-if="activeTab?.key!=='brief' && project.can_write && project.head_revision_id===project.revision_id" :to="menuLink('brief')">填写任务书</RouterLink>
            <RouterLink v-if="project.manifest.files.length" class="btn" :to="menuLink('files')">工程与文件</RouterLink>
          </section>
        </template>
        <div v-else-if="!content" class="state">暂无业务内容。</div>
        <ShortDramaProject v-else-if="drama" @shoot="focusObject = $event" @updated="acceptReader" @saved="reloadProject" :reader="reader" :tab="dramaLocation?.tab === 'overview' ? 'overview' : (activeTab?.key || 'script')" hide-crumb />
        <CreativeVideoProject v-else-if="creative" @updated="acceptReader" :reader="reader" :tab="activeTab?.key || 'overview'" @saved="creativeSaved" />
        <ImageProject v-else-if="image" :reader="reader" :tab="activeTab?.key || 'works'" />
        <ShortVideoProject v-else-if="video" @updated="acceptReader" :reader="reader" :tab="activeTab?.key || 'storyboards'" />
        <div v-else-if="query('item') && !detail" class="state">当前项目修订中没有这项内容。</div>
        <MusicDetail v-else-if="detail && music && (activeTab?.key === 'voice' || activeTab?.key === 'songs' || activeTab?.key === 'mvs')" :key="project.revision_id + ':' + activeTab.key + ':' + detail.key" :reader="reader" :detail="detail" :group="activeTab.key" @saved="() => { reloadProject(); router.replace(link({ version: undefined })) }" />
        <article v-else-if="detail" :key="`${project.revision_id}:${activeTab?.key}:${detail.key}`" class="sections">
          <section class="panel"><h2>概述</h2><p class="prose">{{ value(detail.overview) }}</p><p v-if="detail.duration_seconds != null" class="muted tabular-nums">{{ duration(detail.duration_seconds) }}</p><dl v-if="detail.fields.length" class="fields"><template v-for="(field, i) in detail.fields" :key="i"><dt>{{ field.label }}</dt><dd>{{ value(field.value) }}</dd></template></dl></section>
          <section class="panel"><h2>参考图</h2><div v-if="detail.reference_file_ids.length" class="reference-row"><ProjectMedia v-for="(id, i) in detail.reference_file_ids" :key="`${id}:${i}`" :reader="reader" :file-id="id" kind="image" :label="`参考图 ${i + 1}`" /></div><p v-else class="muted">未添加图片</p><ProjectPrompt :text="detail.prompt" /></section>
          <section v-if="activeTab?.key === 'songs'" class="panel"><h2>歌词</h2><p class="prose">{{ value(detail.lyrics) }}</p></section>
          <section class="panel"><h2>{{ resultKind === 'image' ? '结果图' : resultKind === 'audio' ? '歌曲' : '结果视频' }}</h2><CharacterResults v-if="character" :reader="reader" :detail="detail" /><div v-else class="sections"><ProjectMedia v-for="(id, i) in detail.result_file_ids" :key="`${id}:${i}`" :reader="reader" :file-id="id" :kind="resultKind" :label="`${detail.title} ${i + 1}`" /><ProjectMedia v-if="!detail.result_file_ids.length" :reader="reader" :kind="resultKind" :label="detail.title" /></div></section>
          <section v-if="detail.file_ids.length" class="panel"><h2>文件</h2><ProjectMedia v-for="id in detail.file_ids" :key="id" :reader="reader" :file-id="id" kind="file" :label="reader.file(id).path" /></section>
        </article>
        <div v-else :key="`${project.revision_id}:${activeTab?.key}`" class="sections">
          <template v-if="character && activeTab?.key === 'setting'">
            <section class="panel"><h2>基本信息</h2><div class="character-basic"><div><ProjectMedia :reader="reader" :file-id="character.portrait_file_id" kind="image" label="半身照" /><ProjectPrompt :text="character.portrait_prompt" /></div><div><dl class="fields"><dt>姓名</dt><dd>{{ value(character.name) }}</dd><dt>概述</dt><dd>{{ value(content.overview) }}</dd><template v-for="(field, i) in character.fields" :key="i"><dt>{{ field.label }}</dt><dd>{{ value(field.value) }}</dd></template></dl></div></div></section>
            <section class="panel"><h2>角色设定图</h2><ProjectMedia :reader="reader" :file-id="character.sheet_file_id" kind="image" label="角色设定图" /><ProjectPrompt :text="character.sheet_prompt" /></section>
            <CharacterReferences :reader="reader" :groups="character.reference_groups || []" />
            <section v-if="character.reference_reviews?.length" class="panel" data-testid="character-reference-reviews">
              <h2>已审定参考记录</h2>
              <dl v-for="rev in character.reference_reviews" :key="rev.key" class="fields">
                <dt>审定记录</dt><dd>{{ rev.key }} · 审定人 {{ rev.approved_by }} · {{ displayTime(rev.approved_at) }}</dd>
                <dt>覆盖参考</dt><dd class="tabular-nums">{{ rev.files.length }} 张 · <RouterLink :to="link({ tab: 'files', file: rev.basis_file_id })">查看审定依据</RouterLink></dd>
              </dl>
            </section>
            <section v-if="character.import_sources?.length" class="panel" data-testid="character-import-sources">
              <h2>短剧导入出处</h2>
              <dl v-for="imp in character.import_sources" :key="imp.key" class="fields">
                <dt>来源短剧</dt>
                <dd>
                  <RouterLink :to="{ path: `/ai_short_drama/${imp.source_project_id}/materials/character/${imp.source_character_key}` }">
                    项目 {{ imp.source_project_id }} · 人物 {{ imp.source_character_key }}
                  </RouterLink>
                </dd>
                <dt>导入文件</dt><dd class="tabular-nums">{{ imp.files.length }} 张 · {{ displayTime(imp.imported_at) }}</dd>
              </dl>
            </section>
          </template>
          <template v-else-if="music && activeTab?.key === 'voice'">
            <section class="panel"><h2>基本信息</h2><dl class="fields"><dt>姓名</dt><dd>{{ value(music.voice.name || music.artist) }}</dd><dt>专辑</dt><dd>{{ value(music.name) }}</dd><dt>概述</dt><dd>{{ value(music.voice.description || content.overview) }}</dd></dl></section>
            <section class="panel"><h2>干声录音</h2><p v-if="!music.voice.recordings.length" class="muted">未添加音频</p><article v-for="recording in music.voice.recordings" :key="recording.key" class="voice-item"><h3>{{ recording.title }}</h3><p class="prose">{{ value(recording.overview) }}</p><ProjectMedia v-for="id in recording.result_file_ids" :key="id" :reader="reader" :file-id="id" kind="audio" :label="recording.title" /><RouterLink v-for="id in recording.result_file_ids" :key="'source:' + id" class="btn" :to="link({ tab: 'files', file: id })">查看固定录音来源</RouterLink><ProjectMedia v-if="!recording.result_file_ids.length" :reader="reader" kind="audio" :label="recording.title" /></article></section>
            <section class="panel"><h2>人声模型</h2><p v-if="!music.voice.models.length" class="muted">未添加人声模型</p><article v-for="model in music.voice.models" :key="model.key" class="voice-item"><h3><RouterLink :to="link({ tab: 'voice', item: model.key })">{{ model.title }} · 查看版本 →</RouterLink></h3><p class="prose">{{ value(model.overview) }}</p><dl v-if="model.fields.length" class="fields"><template v-for="(field, i) in model.fields" :key="i"><dt>{{ field.label }}</dt><dd>{{ value(field.value) }}</dd></template></dl><ProjectMedia v-for="id in model.file_ids" :key="id" :reader="reader" :file-id="id" kind="file" :label="reader.file(id).path" /><p v-if="!model.file_ids.length" class="muted">未添加模型文件</p><ProjectMedia v-for="id in model.result_file_ids" :key="id" :reader="reader" :file-id="id" kind="audio" :label="`${model.title}试听`" /></article></section>
          </template>
          <CharacterGallery v-else-if="character && activeTab?.key === 'extensions'" :project-id="project.project_id" :revision-id="project.revision_id" @ready="restoreScroll" :filter="galleryFilter" :can-write="project.can_write === true" :filter-link="galleryFilterLink" :album-link="galleryAlbumLink" @create="editCurrent('extension')" />
          <template v-else>
            <p v-if="music || image" class="prose">{{ value(content.overview) }}</p>
            <div class="list-tools"><input type="search" :value="query('find')" :aria-label="'搜索' + activeTab?.label" placeholder="搜索名称或概述" @compositionstart="isImeComposing = true" @compositionend="onBusinessFindCompositionEnd" @keydown="onSearchKeydown" @input="onBusinessFindInput"><button v-if="character && project.can_write && activeTab?.key === 'extensions'" class="btn" @click="editCurrent('extension')">新建扩展</button></div><div v-if="!visibleEntries.length" class="state">暂无{{ activeTab?.label }}内容。</div>
            <MusicCards v-if="music && (activeTab?.key === 'songs' || activeTab?.key === 'mvs')" :reader="reader" :entries="visibleEntries" :group="activeTab.key" /><div v-else class="cards project-grid" data-roving-grid="true" @keydown="onGridKeydown"><RouterLink v-for="(entry, index) in visibleEntries" :key="entry.key" class="project-card roving-item" :tabindex="index === activeCardIndex ? 0 : -1" :to="link({ tab: activeTab?.key, item: entry.key })" @focus="activeCardIndex = index"><ProjectMedia v-if="entry.image_file_id || activeTab?.key !== 'songs'" :reader="reader" :file-id="entry.image_file_id" kind="image" :label="entry.title" thumbnail :edge="640" /><div v-else class="song-glyph" aria-hidden="true">♫</div><div class="card-text"><small v-if="activeTab?.key === 'storyboards'" class="tabular-nums">{{ String(index + 1).padStart(2, '0') }} · {{ duration(entry.duration_seconds) }}</small><h2>{{ entry.title }}</h2><p>{{ value(entry.overview) }}</p></div></RouterLink></div>
          </template>
        </div>
      </template>
      </template>
      <ProjectEditDialog v-if="editingReader" :reader="editingReader" :mode="editingMode" @close="closeEdit" @saved="savedEdit" />
      <CharacterAssignDramaDialog v-if="assigningToDrama && reader && character" :key="`${project?.project_id}:${project?.revision_id}`" :character-reader="reader" @close="assigningToDrama = false" @assigned="characterAssigned" />
      <CharacterReviewDialog v-if="reviewingCharacter && reader && character" :key="`${project?.project_id}:${project?.revision_id}`" :reader="reader" @close="reviewingCharacter = false" @reviewed="characterReviewed" />
      <dialog ref="createDialog" class="create-dialog" @cancel.prevent="creating = false"><template v-if="creating"><button class="btn dialog-close" @click="creating = false">关闭</button><CreateProjectPage :modal="true" :initial-category="filter" @close="creating = false" /></template></dialog>
    </div>
  </main>
</template>

<style scoped>
.delivery-subtitle { text-wrap: balance; overflow-wrap: anywhere; }
.family-stages a {display:inline-flex;align-items:center;gap:7px;white-space:nowrap}
.business-tabs.family-stages {flex-wrap:nowrap;overflow-x:auto;max-width:100%}
.family-stages a {flex:none}
.work-tools:not(:empty){display:flex;align-items:center;flex-wrap:wrap;gap:14px;margin:8px 0 16px;font-size:14px}
.work-tools a{color:var(--accent)}
.project-list-tools{flex-wrap:wrap}

.image-overview{max-width:1100px;white-space:pre-wrap;overflow-wrap:anywhere}.image-management{position:relative;flex-shrink:0}.image-management>summary{cursor:pointer;font-size:13px;color:var(--muted);padding:8px 12px;border:1px solid var(--line);border-radius:8px}.image-management-menu{position:absolute;right:0;top:100%;z-index:20;min-width:180px;padding:8px;display:grid;gap:2px;background:var(--panel);border:1px solid var(--line);border-radius:10px;box-shadow:var(--vf-shadow-card-hover)}.image-management-menu>a,.image-management-menu>button{display:block;text-align:left;padding:8px 12px;font-size:13px;border-radius:6px;cursor:pointer}.image-management-menu>a:hover,.image-management-menu>button:hover{background:var(--subtle)}.image-management-menu hr{width:100%;border:0;border-top:1px solid var(--line);margin:6px 0}
.drama-browser { line-height:1.55; }
.drama-browser .business-tabs { gap: 7px; border-bottom: 0.5px solid var(--vf-hairline-outer, var(--line)); padding-bottom: 8px; margin: 0 0 16px; }
.drama-browser .business-tabs a { padding: 7px 12px; border: 0; border-radius: 8px; }
.drama-browser .business-tabs a.active { background: var(--paper); color: var(--button-ink); }
.drama-browser :deep(a:focus-visible), .drama-browser :deep(button:focus-visible), .drama-browser :deep(input:focus-visible), .drama-browser :deep(select:focus-visible), .drama-browser :deep(textarea:focus-visible), .drama-browser :deep(summary:focus-visible) { outline:2px solid var(--accent); outline-offset:3px; }
.drama-browser :deep(.btn:hover) { border-color:var(--accent); }
.revision-notice { display:flex; align-items:center; justify-content:space-between; gap:16px; border-left:2px solid var(--accent); background:var(--shell-panel); box-shadow:var(--vf-shadow-card); padding:12px 16px; margin-bottom:22px; font-size:13px; border-radius:8px; }
.revision-notice p { color:var(--muted); font-size:12px; margin-top:5px; line-height:1.8; }
.revision-notice .btn { flex-shrink:0; }
@media(max-width:800px) { .revision-notice { flex-wrap:wrap; } }

.project-browser { overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
.tabular-nums { font-variant-numeric: tabular-nums; }
.create-dialog { position:fixed; inset:10vh 0 auto; margin:auto; width:min(640px, calc(100vw - 32px)); border:0.5px solid var(--vf-hairline-outer, var(--line)); border-radius:12px; color:var(--ink); background:var(--panel); box-shadow:var(--vf-shadow-card-hover); padding:20px; z-index:20; max-height:90vh; overflow:auto; }
.create-dialog::backdrop { background:var(--aside); opacity:.85; }
.project-card-wrap { position:relative; min-width:0; }
.project-card-wrap .card-text { padding-right:62px; }
.project-card-wrap .project-card { position:relative; height:100%; }
.card-main { display:block; }
.card-main::after { content:""; position:absolute; inset:0; }
.project-card-wrap .project-card:focus-within { outline:2px solid var(--accent); outline-offset:2px; }
.project-card-wrap .card-text h2 { display:-webkit-box; -webkit-line-clamp:2; -webkit-box-orient:vertical; overflow:hidden; }
.play-card, .cover-progress { display:block; width:fit-content; max-width:100%; line-height:32px; overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
.play-card { position:relative; z-index:1; font-size:14px; font-weight:500; color:var(--accent); }
.play-card:hover, .play-card:focus-visible { text-decoration:underline; }
.cover-progress { min-height:32px; }
@media (pointer:coarse) { .play-card, .cover-progress { min-height:44px; line-height:44px; } }
.card-menu[open] { z-index:2; }
.card-menu { position:absolute; right:14px; bottom:14px; border:0.5px solid var(--vf-hairline-outer, var(--line)); border-radius:8px; background:var(--panel); box-shadow:var(--vf-shadow-card); padding:2px 8px; }
.card-menu summary { cursor:pointer; list-style:none; font-size:18px; }
.card-menu button { display:block; padding:8px 12px; font-size:12px; }
.card-menu button:hover { color:var(--accent); }
.dialog-close { float:right; }
.list-tools select { border:0.5px solid var(--vf-hairline-outer, var(--line)); padding:9px; border-radius:8px; color:var(--ink); background:var(--panel); box-shadow:var(--vf-shadow-card); }
.eyebrow { color: var(--accent); font-size: 11px; font-weight: 700; letter-spacing: .14em; }
.breadcrumbs { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; margin-bottom: 6px; font-size: 13px; color: var(--muted); }
.breadcrumbs a:hover { color: var(--accent); }
.breadcrumbs [aria-current] { color: var(--ink); }
.heading { gap: 16px; }
.business-tabs { display: flex; gap: 6px; flex-wrap: wrap; margin-bottom: 16px; }
.business-tabs a { border: 0.5px solid transparent; padding: 7px 12px; border-radius: 8px; color: var(--muted); transition: color 150ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1)), border-color 150ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1)); }
.business-tabs a.active { color: var(--accent); background: var(--panel); border-color: var(--vf-hairline-outer, var(--line)); box-shadow: var(--vf-shadow-card); }
.list-tools { display: flex; justify-content: space-between; gap: 16px; flex-wrap: wrap; align-items: center; margin-bottom: 16px; }
.project-list-tools { justify-content: flex-start; }
.list-summary { display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 16px; margin-left: auto; max-width: 100%; }
.list-summary > [role="status"] { white-space: nowrap; }
.list-sort { display: inline-flex; align-items: center; gap: 8px; white-space: nowrap; }
.list-tools .business-tabs { margin: 0; }
input { width: 250px; max-width: 100%; padding: 10px 14px; border: 0.5px solid var(--vf-hairline-outer, var(--line)); border-radius: 8px; color: var(--ink); background: var(--panel); box-shadow: var(--vf-shadow-card); }
.cards, .project-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 20px; }
.project-card, .revision-item, .asset-card {
  display: block;
  min-width: 0;
  border: 0.5px solid var(--vf-hairline-outer, var(--line));
  border-radius: 14px;
  overflow: hidden;
  background: var(--panel);
  box-shadow: var(--vf-shadow-card);
  transition: transform 220ms var(--vf-ease-spring, cubic-bezier(0.22, 1, 0.36, 1)), box-shadow 220ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1)), border-color 160ms var(--vf-ease-out, cubic-bezier(0.16, 1, 0.3, 1));
}
a.project-card:hover, .project-card:has(a:hover) { border-color: var(--accent); box-shadow: var(--vf-shadow-card-hover); transform: translateY(-2px); }
.project-card:focus-visible, .roving-item:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.card-text { padding: 18px; }
.card-text h2 { font-size: 18px; margin: 4px 0 8px; }
.card-text p { color: var(--muted); display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
small, .muted { color: var(--muted); }
.song-glyph { aspect-ratio: 16 / 10; display: grid; place-items: center; font-size: 56px; line-height: 1; color: var(--accent); background: var(--subtle); }
.sections { display: grid; gap: 16px; }
.panel { padding: 20px; min-width: 0; background: var(--panel); border: 0.5px solid var(--vf-hairline-outer, var(--line)); border-radius: 12px; box-shadow: var(--vf-shadow-card); }
.panel > h2 { font-size: 18px; margin-bottom: 16px; }
.prose { white-space: pre-wrap; line-height: 1.8; }
.character-basic { display: grid; grid-template-columns: minmax(180px, 280px) minmax(0, 1fr); gap: 28px; align-items: start; }
.character-basic :deep(.image-open img) { aspect-ratio: 4 / 5; object-fit: cover; object-position: center top; }
.fields { display: grid; grid-template-columns: minmax(80px, 140px) minmax(0, 1fr); }
.fields dt, .fields dd { padding: 12px 10px; border-bottom: 0.5px solid var(--vf-hairline-outer, var(--line)); white-space: pre-wrap; }
.fields dt { color: var(--muted); }
.reference-row { display: flex; gap: 16px; overflow-x: auto; padding-bottom: 8px; }
.reference-row.catalog-actions { overflow:visible; align-items:center; flex-shrink:0; gap:10px; padding-bottom:0; }
.reference-row > :deep(.project-media) { flex: 0 0 220px; }
.reference-row :deep(.image-open img) { height: 240px; object-fit: cover; object-position: center top; }
.voice-item + .voice-item { border-top: 0.5px solid var(--vf-hairline-outer, var(--line)); padding-top: 24px; margin-top: 24px; }
.voice-item h3, .voice-item .prose, .voice-item .fields { margin-bottom: 14px; }
.voice-item :deep(.project-media) + :deep(.project-media) { margin-top: 14px; }
.video-meta { margin: 8px 0 18px; }
.drama-back { justify-self: start; }
.drama-grid { display: grid; grid-template-columns: minmax(220px, 300px) minmax(0, 1fr); gap: 24px; align-items: start; }
.drama-episodes { display: grid; gap: 7px; }
.drama-episodes a { display: grid; padding: 12px 14px; border: 0.5px solid var(--vf-hairline-outer, var(--line)); border-radius: 6px; background: var(--panel); box-shadow: var(--vf-shadow-card); }
.drama-episodes a.active { border-color: var(--accent); box-shadow: inset 3px 0 var(--accent); }
.drama-episodes small { color: var(--muted); }
.drama-section-head { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; }
.drama-scene, .drama-continuity, .drama-run, .drama-delivery { border-top: 0.5px solid var(--vf-hairline-outer, var(--line)); padding: 18px 0; }
.drama-scene h3, .drama-continuity h3, .drama-delivery h3 { margin-bottom: 5px; }
.drama-shots { display: grid; gap: 6px; margin-top: 12px; }
.drama-shots a { display: grid; grid-template-columns: 95px minmax(0, 1fr) auto; gap: 12px; align-items: center; border: 0.5px solid var(--vf-hairline-outer, var(--line)); border-radius: 6px; padding: 10px 12px; background: var(--panel); box-shadow: var(--vf-shadow-card); }
.drama-shots a:hover { border-color: var(--accent); }
.drama-detail { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(250px, .8fr); gap: 24px; align-items: start; }
.drama-refs { display: flex; flex-wrap: wrap; gap: 7px; }
.drama-continuity .reference-row { margin-top: 10px; }
.drama-run { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 8px; }
.drama-delivery-files { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 20px; margin-top: 12px; }
.drama-delivery-files small { display: block; margin-bottom: 8px; }
.state { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding: 30px; border: 1px dashed var(--line); border-radius: 12px; color: var(--muted); margin-bottom: 20px; }
.error { color: var(--danger); }
.more { display: flex; justify-content: center; gap: 16px; align-items: center; margin-top: 24px; color: var(--muted); }
@media (max-width: 1150px) { .cards, .project-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } .character-basic { grid-template-columns: minmax(140px, 220px) minmax(0, 1fr); gap: 18px; } .drama-grid, .drama-detail { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 700px) { .cards, .project-grid, .character-basic, .drama-delivery-files { grid-template-columns: minmax(0, 1fr); } .panel { padding: 17px; } .fields { grid-template-columns: 84px minmax(0, 1fr); } .business-tabs a { padding: 8px 10px; } .list-tools, input { width: 100%; } .reference-row > :deep(.project-media) { flex-basis: 190px; } .drama-shots a { grid-template-columns: 70px minmax(0, 1fr); } .drama-shots a .muted:last-child { grid-column: 2; } }
.video-browser .business-tabs { gap:7px; border-bottom:0.5px solid var(--vf-hairline-outer, var(--line)); padding-bottom:8px; margin:0 0 16px; }
.video-browser .business-tabs a { padding:7px 12px; border:0; border-radius:8px; }
.video-browser .business-tabs a.active { background:var(--paper); color:var(--button-ink); }
</style>
