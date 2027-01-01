<script setup lang="ts">
import UnassignedSources from "../UnassignedSources.vue"
import {manuscriptIndex} from '../../platform/manuscript'
import { followScriptScene } from '../../platform/script-position'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ProjectReader, projectContentView, type DramaGlobal } from '../../platform/project-reader'
import ProjectMedia from '../ProjectMedia.vue'
import DramaEditPanel from './DramaEditPanel.vue'
import type { DramaChoice } from '../../platform/drama-edit'
import { useHost } from '../../platform/host'
import DramaProse from './DramaProse.vue'
import { findMaterial } from '../../platform/drama-search'
import { materialPreview, dramaText } from '../../platform/drama-presentation'
import DramaDocument from './DramaDocument.vue'
import DramaTips from './DramaTips.vue'
import ScoreStart from './ScoreStart.vue'
import DramaOverview from './DramaOverview.vue'
import DramaMaterialDetail from './DramaMaterialDetail.vue'
import DramaShotDetail from './DramaShotDetail.vue'
import DramaEditingView from './DramaEditingView.vue'
import DramaDeliveryView from './DramaDeliveryView.vue'
import DramaProductionView from './DramaProductionView.vue'
import DramaCharacterSourceCard from './DramaCharacterSourceCard.vue'
import { continuityTargets, dramaBreadcrumb, dramaHref, parseDramaPath, rememberDramaListContext, type DramaView } from '../../platform/drama-route.ts'

const emit = defineEmits<{ shoot: [key:string]; saved: []; updated: [reader:ProjectReader] }>()
const props = defineProps<{ reader: ProjectReader; tab: string; hideCrumb?: boolean }>()
const tab = computed(() => ['character', 'wardrobe', 'prop', 'location', 'sound', 'music'].includes(props.tab) ? 'materials' : props.tab === 'continuity' ? 'script' : props.tab)
const route = useRoute(), router = useRouter()
const dramaView = computed(() => parseDramaPath(route.fullPath))

function q(key: string) {
  const view = dramaView.value
  if (view) {
    if (key === 'find') return view.query.q || ''
    if (key === 'status') return view.query.status || ''
    if (key === 'version') return view.query.version || ''
    return String((view as unknown as Record<string, string | undefined>)[key] || '')
  }
  if (key === 'find') return typeof route.query.q === 'string' ? route.query.q : typeof route.query.find === 'string' ? route.query.find as string : ''
  return typeof route.query[key] === 'string' ? route.query[key] as string : ''
}

const searchDraft = ref(q('find'))
watch(() => q('find'), value => { searchDraft.value = value })
function search() { void router.replace(link({ find: searchDraft.value || undefined })) }

const project = computed(() => props.reader.project!)
const filePaths = computed(() => new Map(project.value.manifest.files.map(f => [f.file_id, f.path])))
const filePath = (id: string) => filePaths.value.get(id)
const drama = computed(() => projectContentView(project.value, props.reader.content)!.ai_short_drama!)
const kinds = [
  { key: 'script', label: '剧本正文' },
  { key: 'character', label: '人物卡片' },
  { key: 'wardrobe', label: '服装造型' },
  { key: 'prop', label: '道具' },
  { key: 'location', label: '场景' },
  { key: 'sound', label: '声音' },
  { key: 'music', label: '配乐' },
]

const material = computed(() => drama.value.globals.find(g => g.key === q('material')))
const activeSetup = computed(() => material.value?.setups?.find(s => s.key === q('setup')))
const state = computed(() => {
  const owner = material.value
  if (!owner) return undefined
  if (q('lighting')) return owner.states.find(s => s.key === q('lighting'))
  if (q('state')) return owner.states.find(s => s.key === q('state'))
  if (activeSetup.value) return owner.states.find(s => s.key === activeSetup.value?.state_key)
  const latest = [...owner.versions].reverse().find(v => !q('state') || v.state_key === q('state'))
  const version = q('version') ? owner.versions.find(v => v.key === q('version')) : latest
  return owner.states.find(s => s.key === (q('state') || version?.state_key)) || owner.states[0]
})

const episode = computed(() => q('episode') ? drama.value.episodes.find(e => e.key === q('episode')) : drama.value.episodes[0])
const scene = computed(() => episode.value?.scenes.find(s => s.key === q('scene')))
const shot = computed(() => scene.value?.shots.find(s => s.key === q('shot')))
const delivery = computed(() => drama.value.deliverables.find(d => d.key === q('deliverable')))

const scriptKinds = [
  { key: 'script', label: '剧本正文' },
  { key: 'character', label: '人物小传' },
  { key: 'location', label: '地点与场次' },
  { key: 'wardrobe', label: '服装造型' },
  { key: 'prop', label: '道具设定' },
  { key: 'continuity', label: '逐镜连续性' },
  { key: 'sound', label: '声音' },
  { key: 'music', label: '配乐' },
]

const biography = computed(() => tab.value === 'script' && q('kind') === 'character')
const activeKind = computed(() => biography.value ? 'character' : material.value?.kind || (['character', 'wardrobe', 'prop', 'location', 'continuity', 'sound', 'music'].includes(props.tab) ? props.tab : q('kind')) || (tab.value === 'script' ? 'script' : 'character'))
const rail = computed(() => tab.value === 'script' ? scriptKinds : kinds.filter(k => k.key !== 'script'))
const railTitle = computed(() => tab.value === 'script' ? '剧本与设定' : '素材设定')
const showRail = computed(() => false)
const activeName = computed(() => rail.value.find(k => k.key === activeKind.value)?.label || '设定')
const matches = (text: string) => !q('find') || text.toLocaleLowerCase().includes(q('find').toLocaleLowerCase())
const materialMatches = computed(() => new Map(drama.value.globals
  .filter(g=>g.kind===activeKind.value).map(g=>[g, findMaterial(g,q('find'))])))
const matchedState = (g:DramaGlobal) => materialMatches.value.get(g)?.state
const cardPreview = (g:DramaGlobal) => materialPreview(g,filePath,matchedState(g))
const filtered = computed(() => drama.value.globals.filter(g => {
  const match = materialMatches.value.get(g)
  if (!match) return false
  const ready = match.state
    ? g.versions.some(v=>v.state_key===match.state) || (g.states.length===1 && !!g.file_ids.length)
    : !!(g.versions.length || g.file_ids.length)
  return q('status')==='ready' ? ready : q('status')!=='missing' || !ready
}))
const continuityFiles = computed(() => new Set(drama.value.continuity.flatMap(c => [...c.reference_file_ids, ...c.definition_refs.map(r => r.file_id)])))
// Count shots without a chapter too. A legacy link cannot disambiguate them.
const continuityShots = computed(() => drama.value.episodes.flatMap(episode =>
  episode.scenes.flatMap(scene => scene.shots.map(sh => ({
    key: sh.key, title: sh.title, episode, scene,
    refs: sh.definition_refs.filter(r => continuityFiles.value.has(r.file_id) && r.anchor),
  })))))
const continuityMatches = computed(() => continuityTargets(
  continuityShots.value, q('continuity'), q('episode'), q('scene'),
))
const continuityEntry = computed(() => {
  const rows = continuityMatches.value
  return rows.length === 1 && rows[0].refs.length ? rows[0] : undefined
})
const continuityEntries = computed(() => continuityShots.value.filter(entry => entry.refs.length))
const visibleContinuity = computed(() => q('continuity') ? continuityMatches.value :
  continuityEntries.value.filter(e => matches([e.title, e.episode.title, e.scene.title, e.key].join(' '))))
const visibleEpisodes = computed(() => q('episode') ? drama.value.episodes.filter(ep => ep.key === q('episode')) : drama.value.episodes)
const shotDetail=ref<InstanceType<typeof DramaShotDetail>>()
const dialogPanel=ref<InstanceType<typeof DramaEditPanel>>()
const sources = computed(()=>manuscriptIndex(drama.value,project.value))
const editableIds = computed(()=>new Set(editChoices.value.map(c=>c.documentId)))
function canEditFile(id:string|null|undefined){return !!id&&!dialogPanel.value?.stale&&editableIds.value.has(id)}
function openDocument(id:string){dialogPanel.value?.openDocument(id)}
const board = computed(() => tab.value === 'production' && q('view') === 'boards' && !q('version'))
const editChoices = computed<DramaChoice[]>(() => {
  if (board.value || q('view') === 'editing') return []
  const current = project.value
  if (!current.can_write || current.revision_id !== current.head_revision_id || !props.reader.content ||
      q('version') || q('setup') || q('lighting') || q('package') || q('continuity')) return []
  if (biography.value && !q('state') && material.value?.kind === 'character') {
    return [...sources.value.choice({kind:'biography',key:material.value.key},material.value.name+' · 小传原文'),
      { target: { kind: 'material', key: material.value.key }, label: material.value.name + ' · 小传摘要', original: material.value.description || '' },
      { target: {kind:'new_look', key:material.value.key}, label:material.value.name+' · 新增形象', original:'' }]
  }
  if (material.value && tab.value === 'materials' && material.value.kind === props.tab) {
    const owner = material.value
    const key = owner.key
    if (!owner.states.length && !q('state'))
      return [{target: {kind:'material', key}, label:owner.name, original:owner.description || ''}]
    const currentState = state.value
    if (!currentState || currentState.key !== q('state')) return []
    const prefix = owner.name + ' · ' + currentState.name + ' · '
    const scope = {key, state:currentState.key}
    const person = owner.kind === 'character'
    const items: DramaChoice[] = [{
      target: {kind:'state_name', ...scope},
      label:prefix + (person?'形象名称':'状态名称'), original:currentState.name
    }]
    if (person && !currentState.marks.some(m => m.key === 'look_note' ||
        (m.kind === '造型设定' && m.part === '整体' && m.side === '不区分'))) {
      items.push({target:{kind:'look_note', ...scope},label:prefix+'造型设定',original:''})
    }
    for (const [i, mark] of currentState.marks.entries()) {
      const name = [mark.kind, mark.part, mark.side].filter(v => !['整体','不区分','按原文'].includes(v)).join(' · ')
      items.push({target:{kind:'state_mark', ...scope, mark:mark.key},
        label:prefix+(currentState.marks.length>1 ? (i+1)+' · ' : '')+(name || '细节'), original:mark.description})
    }
    return items
  }
  if (delivery.value && tab.value === 'delivery') {
    return [{ target: { kind: 'deliverable', key: delivery.value.key }, label: delivery.value.title, original: delivery.value.description || '' }]
  }
  if (!(tab.value === 'script' && activeKind.value === 'script') && !(tab.value === 'production' && shot.value)) return []
  const choices: DramaChoice[] = []
  const manuscript=tab.value==='script'&&!q('scene')&&!q('shot')
  if(manuscript&&!q('episode'))choices.push(...sources.value.choice({kind:'screenplay',key:'full'},'全剧原稿'))
  for (const ep of visibleEpisodes.value) {
    if(manuscript)choices.push(...sources.value.choice({kind:'episode_script',key:ep.key},ep.title+' · 本集原稿'))
    for (const sc of ep.scenes) {
      if (q('scene') && sc.key !== q('scene')) continue
      for (const sh of sc.shots) {
        if (q('shot') && sh.key !== q('shot')) continue
        choices.push({ target: { kind: 'shot', episode: ep.key, scene: sc.key, key: sh.key },
          label: [ep.title, sc.title, sh.title, '镜头说明'].join(' · '), original: sh.overview || '' })
      }
    }
  }
  return choices
})
const { appSDK, dashboardHost } = useHost()
const selectionList=ref<{path:string;scroll:number}>()
function rememberSelection(path:string,scroll:number){selectionList.value={path,scroll}}
watch(()=>route.fullPath,path=>{
  if(selectionList.value?.path===path)dashboardHost.restoreScroll(selectionList.value.scroll)
  if(!q('shot') || q('view')!=='quality')selectionList.value=undefined
},{flush:'post'})
const scope = appSDK.context.get()
function chapterKey(key: string) {
  return 'drama.chapter.' + JSON.stringify([scope.userId, scope.organizationId, project.value.project_id, project.value.revision_id, route.fullPath, key])
}
function chapterOpen(key: string) {
  try { return sessionStorage.getItem(chapterKey(key)) !== 'closed' } catch { return true }
}
function rememberChapter(key: string, event: Event) {
  const chapter = event.currentTarget as HTMLDetailsElement
  if (!chapter.isConnected) return
  try { sessionStorage.setItem(chapterKey(key), chapter.open ? 'open' : 'closed') } catch { /* The browser retains the current fold. */ }
}
const readerRoot = ref<HTMLElement>()
watch([readerRoot, () => route.fullPath, visibleEpisodes], ([root], _, cleanup) => {
  if (root && !q('scene')) cleanup(followScriptScene(root))
}, { flush: 'post' })
function jumpScene(ep: string, sceneKey: string) {
  const target = Array.from(readerRoot.value?.querySelectorAll<HTMLElement>('[data-scene]') || [])
    .find(node => node.dataset.episode === ep && node.dataset.scene === sceneKey)
  if (!target) return
  const chapter = target.closest('details')
  if (chapter) chapter.open = true
  target.focus({ preventScroll: true })
  target.scrollIntoView({ block: 'start' })
}
const human = (text?: string | null) => dramaText(text, drama.value).replace(/\*\*/g, '').replace(/^\s*\||\|\s*$/g, '').replace(/\s*\|\s*/g, ' · ').trim()

function cardStatus(g: DramaGlobal) {
  const state = g.states.find(s=>s.key===matchedState(g))
  if (state) return state.name
  if (g.kind === 'character' && (g.versions.length || g.file_ids.length || g.character_source)) {
    const looks = g.states.length ? g.states.length + ' 个形象' : '人物资料'
    return g.character_source ? looks + ' · 已选角色设计' : looks
  }
  const children = drama.value.globals.filter(child => child.kind === g.kind && child.input_global_keys.includes(g.key))
  if (!g.versions.length && !g.file_ids.length && children.length) return `素材组 · ${children.length} 项独立素材`
  return g.versions.length
    ? `${g.versions.length} 个制作版本 · ${g.selected_versions.length ? '已登记项目选用' : '尚未登记正式选用'}`
    : g.file_ids.length
      ? '已有成果 · 版本关系待整理'
      : (project.value.head_revision_id && project.value.head_revision_id !== project.value.revision_id ? '此历史版本尚未登记制作素材' : '已有文字依据 · 待制作')
}

function previewStatus(g: DramaGlobal) {
  const preview = cardPreview(g), v = preview.version
  return v ? `${g.states.find(s => s.key === v.state_key)?.name || '状态未整理'} · ${v.label} · ${{ unreviewed: '未审核', in_review: '审核中', approved: '此版已有审核记录', rejected: '需修改' }[v.review.state]} · ${preview.selected ? '项目选用' : '未选用'}` : ''
}

function crumbLink(target: DramaView) {
  const href = dramaHref(target)
  const url = new URL(href, 'https://app.invalid')
  return { path: url.pathname, query: Object.fromEntries(url.searchParams) }
}

function categoryLink(kind: string) {
  if (tab.value === 'script' && kind === 'character') return link({ tab: 'script', kind, material: undefined, episode: undefined, scene: undefined, shot: undefined, find: undefined, version: undefined })
  return link({ tab: kind === 'continuity' ? 'continuity' : kind === 'script' ? 'script' : kind, kind, material: undefined, state: undefined, version: undefined, compare: undefined, scene: undefined, shot: undefined, find: undefined, status: undefined, continuity: undefined, returnMaterial: undefined })
}

function shotLink(sceneKey: string, shotKey: string, nextTab = props.tab) {
  return link({ tab: nextTab, episode: episode.value?.key, scene: sceneKey, shot: shotKey, material: undefined, state: undefined, version: undefined, compare: undefined })
}

function currentView(): DramaView {
  const parsed = dramaView.value
  if (parsed?.projectId) return parsed
  const projectId = project.value.project_id
  const kind = material.value?.kind || q('kind') || (['character', 'wardrobe', 'prop', 'location', 'sound', 'music', 'continuity', 'script'].includes(props.tab) ? props.tab : undefined)
  return {
    projectId,
    tab: props.tab || 'overview',
    kind,
    material: q('material') || undefined,
    state: q('state') || undefined,
    setup: q('setup') || undefined,
    episode: q('episode') || undefined,
    scene: q('scene') || undefined,
    shot: q('shot') || undefined,
    deliverable: q('deliverable') || undefined,
    continuity: q('continuity') || undefined,
    lighting: q('lighting') || undefined,
    package: q('package') || undefined,
    view: q('view') || undefined,
    query: {
      revision: q('revision') || undefined,
      version: q('version') || undefined,
      q: q('find') || undefined,
      status: q('status') || undefined,
    },
  }
}

watch(
  () => [route.fullPath, props.tab],
  () => {
    rememberDramaListContext(currentView())
    if (dramaView.value?.projectId && tab.value === 'materials' && material.value && material.value.states.length > 0 && !q('state') && !q('lighting') && state.value?.key) {
      void router.replace(link({ state: state.value.key }))
    }
  },
  { immediate: true }
)

function link(change: Record<string, string | undefined>) {
  const view = { ...currentView(), query: { ...currentView().query } }
  const reset = 'tab' in change || ['material', 'shot', 'deliverable'].some(key => key in change)
  if (reset) { view.lighting = undefined; view.package = undefined; if (!('setup' in change)) view.setup = undefined }
  if ('state' in change && !('setup' in change)) view.setup = undefined
  for (const [key, value] of Object.entries(change)) {
    if (key === 'find') view.query.q = value
    else if (key === 'reference' || key === 'revision' || key === 'version' || key === 'status' || key === 'q') view.query[key] = value
    else if (key === 'tab') view.tab = value || view.tab
    else (view as unknown as Record<string, string | undefined>)[key] = value
  }
  if (view.tab === 'materials') view.tab = view.kind || 'character'
  const href = dramaHref(view)
  const url = new URL(href, 'https://app.invalid')
  return { path: url.pathname, query: Object.fromEntries(url.searchParams) }
}

const versionLabel = computed(() => {
  const vKey = q('version')
  if (!vKey) return undefined
  if (material.value) return material.value.versions.find(v => v.key === vKey)?.label || vKey
  if (shot.value) return shot.value.versions.find(v => v.key === vKey)?.label || vKey
  if (delivery.value) return delivery.value.versions.find(v => v.key === vKey)?.label || vKey
  return vKey
})

const crumbs = computed(() => dramaBreadcrumb(currentView(), {
  work: project.value.manifest.name,
  material: material.value?.name,
  episode: episode.value?.title,
  scene: scene.value?.title,
  shot: q('continuity') ? (continuityMatches.value.length === 1 ? continuityMatches.value[0].title : undefined) : shot.value?.title,
  deliverable: delivery.value?.title,
  state: state.value?.name,
  setup: activeSetup.value?.label || q('setup') || undefined,
  version: versionLabel.value,
}))

function materialLink(g: DramaGlobal, version?: string, stateKey?: string) {
  return link({ tab: g.kind === 'script' ? 'script' : g.kind, material: g.key, state: stateKey, setup: undefined, version, find: undefined, status: undefined, kind: g.kind, compare: undefined, episode: undefined, scene: undefined, shot: undefined, deliverable: undefined, returnMaterial: undefined })
}

const target = computed(() => [props.tab, q('material'), q('state'), q('setup'), q('episode'), q('scene'), q('shot'), q('deliverable'), q('version'), q('continuity')].join('/'))
</script>

<template>
  <div class="short-drama" :class="{ 'with-rail': showRail }">
    <nav v-if="showRail" class="category-rail" :aria-label="railTitle">
      <h2>{{ railTitle }}</h2>
      <RouterLink v-for="k in rail" :key="k.key" :class="{ active: activeKind === k.key }" :to="categoryLink(k.key)">{{ k.label }}</RouterLink>
    </nav>

    <div class="workspace-body">
      <nav v-if="!hideCrumb" class="crumb" aria-label="面包屑">
        <template v-for="(item, index) in crumbs" :key="item.label + index">
          <RouterLink v-if="index < crumbs.length - 1" :to="crumbLink(item.to)">{{ item.label }}</RouterLink>
          <span v-else aria-current="page">{{ item.label }}</span>
          <span v-if="index < crumbs.length - 1">/</span>
        </template>
      </nav>

      <DramaEditPanel ref="dialogPanel" :review-host="shotDetail?.reviewHost" :playing-take="shotDetail?.playingTake" :playing-run="shotDetail?.playingRun" v-if="editChoices.length" :shot-detail="tab === 'production' && !!shot"  :key="JSON.stringify([project.project_id, project.revision_id, route.fullPath])"
        :reader="reader" :choices="editChoices" @saved="emit('saved')" />
      <ScoreStart v-if="!q('version') && !material && tab === 'materials' && activeKind === 'music'"
        :key="JSON.stringify([project.project_id,project.revision_id,route.fullPath])" :reader="reader" @saved="emit('saved')"/>
      <DramaMaterialDetail @updated="emit('updated',$event)"
        v-if="q('lighting') || (q('material') && !biography)"
        :reader="reader"
        :tab="tab"
        :q="q"
        :link="link"
        :material-link="materialLink"
        :target="target"
      />

      <DramaShotDetail :selection-list="selectionList?.path" @shoot="emit('shoot',$event)" ref="shotDetail" :single-selected="dialogPanel?.singleSelected" :reviewable-takes="dialogPanel?.reviewableTakes" @updated="emit('updated',$event)"
        :has-range-review="dialogPanel?.hasRangeReview"
        v-else-if="q('shot') && !board && q('view') !== 'editing'"
        :reader="reader"
        :q="q"
        :link="link"
        :material-link="materialLink"
        :target="target"
      />

      <DramaDeliveryView
        @saved="emit('saved')"
        v-else-if="tab === 'delivery'"
        :reader="reader"
        :q="q"
        :link="link"
        :target="target"
      />

      <DramaOverview
        @refresh="emit('saved')"
        v-else-if="tab === 'overview'"
        :reader="reader"
        :link="link"
      />

      <template v-else-if="tab === 'materials' || tab === 'script'">
      <UnassignedSources v-if="tab==='materials' && !material" :reader="reader" :to="link({tab:'references'})"/>
        <template v-if="tab === 'script' && activeKind === 'script'">
          <p v-if="q('episode') && !episode || q('scene') && !scene" class="empty">{{ q('scene') ? '当前修订没有此剧本场次。' : '当前修订没有此集。' }}</p>
          <div v-else-if="visibleEpisodes.length" ref="readerRoot" class="script-room">
            <nav aria-label="集场目录" class="chapter-index">
              <h2>集场目录</h2>
              <RouterLink v-if="q('episode')" :to="link({ episode: undefined, scene: undefined })">阅读全剧</RouterLink>
              <details v-for="(ep, i) in visibleEpisodes" :key="ep.key" :data-index-episode="ep.key" :open="i === 0">
                <summary>{{ ep.title }}</summary>
                <button v-for="(sc, j) in ep.scenes" :key="sc.key" :data-index-scene="sc.key" :aria-current="sc.key === q('scene') ? 'location' : undefined"
                  @click="q('scene') && q('scene') !== sc.key ? router.push(link({ episode: ep.key, scene: sc.key })) : jumpScene(ep.key, sc.key)">
                  {{ j + 1 }}　{{ sc.title }}
                </button>
              </details>
              <h3>配套设定</h3>
              <RouterLink v-for="k in scriptKinds.filter(k => ['character', 'location', 'wardrobe', 'prop'].includes(k.key))" :key="k.key" class="related-link" :to="categoryLink(k.key)">{{ k.label }}</RouterLink>

            </nav>
            <div>
              <DramaDocument v-if="drama.script_file_id && !q('episode')" :reader="reader" :file-id="drama.script_file_id" title="全剧完整原稿" :editable="canEditFile(drama.script_file_id)" @edit="openDocument" />
              <details v-for="ep in visibleEpisodes" :key="route.fullPath + ep.key" class="manuscript manuscript-chapter"
                :open="chapterOpen(ep.key)" @toggle="rememberChapter(ep.key, $event)">
                <summary><template v-if="!/^第\s*[〇零一二三四五六七八九十百千两0-9]+\s*集/.test(ep.title)">第 {{ drama.episodes.indexOf(ep) + 1 }} 集　</template>{{ ep.title }}　<small>{{ ep.scenes.length }} 场</small></summary>
                <DramaProse v-if="ep.overview" :text="ep.overview" :drama="drama" />
                <section v-for="sc in ep.scenes.filter(row => !q('scene') || row.key === q('scene'))" :key="sc.key"
                  :data-episode="ep.key" :data-scene="sc.key" tabindex="-1">
                  <h3><RouterLink :to="link({ episode: ep.key, scene: sc.key })">{{ sc.title }}</RouterLink></h3>
                  <section v-for="sh in sc.shots" :key="sh.key" class="script-scene" tabindex="0">
                    <header class="scene-heading">
                      <h3>{{ sh.title }}</h3>

                    </header>
                    <DramaProse hide-production-notes :text="sh.overview" :drama="drama" />
                    <div class="scene-links">
                      <RouterLink :to="link({ tab: 'continuity', kind: 'continuity', continuity: sh.key, episode: ep.key, scene: sc.key, find: undefined })">查看接戏依据</RouterLink>
                      <RouterLink :to="link({ tab: 'production', view:'boards', episode: ep.key, scene: sc.key, shot: sh.key, version: undefined })">查看分镜</RouterLink>
                    </div>
                  </section>
                </section>
                <DramaDocument v-if="q('episode') || (ep.script_file_id && ep.script_file_id!==drama.script_file_id)" :reader="reader" :file-id="ep.script_file_id || drama.script_file_id" :title="ep.script_file_id && ep.script_file_id!==drama.script_file_id?'本集原稿':'全剧完整原稿'" :editable="canEditFile(ep.script_file_id)" @edit="openDocument" />
              </details>
            </div>
          </div>
          <div v-else class="empty">
            尚未整理分集剧本。
            <DramaDocument :reader="reader" :file-id="drama.script_file_id" title="剧本正文" :editable="canEditFile(drama.script_file_id)" @edit="openDocument" />
          </div>
        </template>

        <section v-else-if="biography" class="script-room">
          <nav class="chapter-index" aria-label="人物目录">
            <h2>人物小传</h2>
            <RouterLink v-for="person in drama.globals.filter(g => g.kind === 'character')" :key="person.key"
              :aria-current="person.key === material?.key ? 'page' : undefined" :to="link({material:person.key, find:undefined})">{{ person.name }}</RouterLink>
          </nav>
          <article v-if="material?.kind === 'character'" class="manuscript">
            <h2>{{ material.name }}</h2>
            <RouterLink class="related-link" :to="materialLink(material)">{{ material.character_source ? '查看饰演形象与角色设计' : '查看人物与选角' }}</RouterLink>
            <DramaProse :text="material.description" :drama="drama" />
            <DramaDocument v-for="(r,i) in material.definition_refs" :key="i" :reader="reader" :file-id="r.file_id" :anchor="r.anchor" title="人物小传原文" :editable="canEditFile(r.file_id)" @edit="openDocument" initially-expanded />
            <div class="looks-heading">
              <h3>人物造型</h3>
              <button v-if="editChoices.some(c=>c.target.kind==='new_look') && !dialogPanel?.stale"
                class="btn" data-testid="add-look" @click="dialogPanel?.openNewLook()">新增形象</button>
            </div>
            <RouterLink v-for="variant in material.states" :key="variant.key" class="related-link" :to="materialLink(material,undefined,variant.key)">{{ variant.name }}</RouterLink>
            <RouterLink v-if="!material.states.length" class="related-link" :to="materialLink(material)">人物资料</RouterLink>
          </article>
          <p v-else-if="q('material')" class="empty">当前剧本没有这位人物。</p>
          <div v-else class="setting-grid">
            <RouterLink v-for="person in filtered" :key="person.key" class="setting-card material-copy" :to="link({material:person.key})">
              <h3>{{ person.name }}</h3><p>{{ human(person.description) || '查看人物小传原文' }}</p>
            </RouterLink>
            <p v-if="!filtered.length" class="empty">尚未登记人物小传。</p>
          </div>
        </section>
        <template v-else>
          <div class="material-toolbar" role="toolbar" :aria-label="`${activeName}工具栏`">
            <form v-if="!q('continuity')" class="search" @submit.prevent="search">
              <input v-model="searchDraft" type="search" aria-label="搜索当前内容" placeholder="搜索名称、造型或设定">
              <button class="btn toolbar-btn" type="submit">搜索</button>
            </form>
            <select v-if="tab === 'materials'" class="toolbar-select" aria-label="素材筛选" :value="q('status') || 'all'" @change="router.replace(link({ status: ($event.target as HTMLSelectElement).value }))">
              <option value="all">全部素材</option>
              <option value="ready">已有候选或成果</option>
              <option value="missing">待制作</option>
            </select>
            <span v-if="activeKind !== 'script' && activeKind !== 'continuity'" class="muted toolbar-count tabular-nums">共 {{ filtered.length }} 项</span>
            <RouterLink v-if="activeKind === 'location'" class="btn toolbar-btn toolbar-spaces-link" :to="link({ tab: 'production', view: 'spaces', kind: undefined })">场景白模与灯光 →</RouterLink>
          </div>

          <template v-if="activeKind === 'continuity'">
            <template v-if="q('continuity') && continuityMatches.length <= 1">
              <div v-if="continuityEntry" class="reader-layout">
                <article class="manuscript">
                  <span class="eyebrow">{{ continuityEntry.episode.title }} · {{ continuityEntry.scene.title }} · {{ continuityEntry.key }}</span>
                  <h2>{{ continuityEntry.title }}</h2>
                  <DramaDocument v-for="r in continuityEntry.refs" :key="`${r.file_id}:${r.anchor}`" :reader="reader" :file-id="r.file_id" :anchor="r.anchor" title="本镜连续性" initially-expanded />
                </article>
                <aside class="stack">
                  <section class="panel">
                    <h2>相关资料</h2>
                    <RouterLink class="related-link" :to="link({ tab: 'production', episode: continuityEntry.episode.key, scene: continuityEntry.scene.key, shot: continuityEntry.key, continuity: undefined })">查看镜头与固定素材 →</RouterLink>
                    <RouterLink class="related-link" :to="link({ tab: 'script', kind: 'script', episode: continuityEntry.episode.key, scene: undefined, continuity: undefined })">阅读本集剧本 →</RouterLink>
                  </section>
                  <DramaTips :project-id="project.project_id" :revision-id="project.revision_id" :target="target" />
                </aside>
              </div>
              <p v-else class="empty">本镜未关联可定位的连续性章节，请查看完整资料。</p>
            </template>

            <div v-else class="setting-grid">
              <p v-if="q('continuity')" role="status" class="continuity-choice">多个场次使用同一镜号，请选择集和场次。</p>
              <RouterLink v-for="entry in visibleContinuity" :key="`${entry.episode.key}/${entry.scene.key}/${entry.key}`" class="setting-card"
                :to="link({ episode: entry.episode.key, scene: entry.scene.key, continuity: entry.key })">
                <div class="material-copy">
                  <span class="muted">{{ entry.episode.title }} · {{ entry.scene.title }} · {{ entry.key }}</span>
                  <h3>{{ entry.title }}</h3>
                  <p>核对本镜的人物、服装、道具、场景状态与灯光衔接。</p>
                  <span class="read-more">{{ entry.refs.length ? '阅读连续性' : '本镜未关联章节' }} →</span>
                </div>
              </RouterLink>
              <p v-if="continuityEntries.length && !visibleContinuity.length" class="empty">暂无匹配镜头，请调整关键词。</p>
            </div>

            <section v-for="c in drama.continuity" :key="c.key" class="panel">
              <h3>{{ human(c.name) }}</h3>
              <DramaProse :text="c.description" :drama="drama" />
              <DramaDocument v-for="(r, i) in c.definition_refs" :key="`${r.file_id}:${i}`" :reader="reader" :file-id="r.file_id" :anchor="r.anchor" :title="`连续性资料 ${i + 1}`" />
              <DramaDocument v-for="(id, i) in c.reference_file_ids.filter(id => !c.definition_refs.some(r => r.file_id === id))" :key="id" :reader="reader" :file-id="id" :title="`连续性完整原稿 ${i + 1}`" />
            </section>
            <p v-if="!drama.continuity.length" class="empty">连续性设定尚未整理。</p>
          </template>

          <div v-else :class="tab === 'materials' ? ['material-grid', `kind-${activeKind}`] : 'setting-grid'">
            <RouterLink
              v-for="g in filtered"
              :key="g.key"
              :class="tab === 'materials' ? 'material-card' : 'setting-card'"
              :to="link({ material: g.key, kind: g.kind, returnMaterial: undefined, state: tab === 'materials' ? (matchedState(g) || cardPreview(g).version?.state_key || g.states[0]?.key) : undefined, setup: undefined, version: undefined, compare: undefined })"
            >
              <div v-if="tab === 'materials'" class="media-thumb">
                <ProjectMedia v-if="cardPreview(g).fileId" :reader="reader" :file-id="cardPreview(g).fileId" kind="image" :label="g.name" thumbnail contain :edge="640" />
                <DramaCharacterSourceCard v-else-if="g.kind === 'character' && g.character_source && !matchedState(g)" :source="g.character_source" :can-edit="false" compact />
                <span v-else class="material-empty-icon">{{ ({ character: '人', wardrobe: '衣', prop: '物', location: '景', sound: '♪', music: '♫' } as Record<string, string>)[g.kind] }}</span>
                <div v-if="g.kind === 'location'" class="location-card-badges" data-testid="location-card-badges">
                  <span v-if="g.asset_id && g.asset_version_id" class="loc-badge source world" data-testid="location-source-badge">
                    数字世界
                  </span>
                  <span class="loc-badge setups" data-testid="location-setup-count-badge">
                    戏份 {{ g.setups?.length || 0 }}
                  </span>
                </div>
              </div>
              <div class="material-copy">
                <span class="muted">{{ tab === 'materials' ? cardStatus(g) : activeName }}</span>
                <h3>{{ g.name }}</h3>
                <span v-if="tab === 'materials' && g.kind !== 'character' && cardPreview(g).version" class="preview-status">{{ previewStatus(g) }}</span>
                <p>{{ human(g.description) || '查看设定与关联内容' }}</p>
                <span v-if="g.kind !== 'character'" class="read-more">{{ tab === 'materials' ? '查看设定与素材' : '阅读全文' }} →</span>
              </div>
            </RouterLink>
            <p v-if="!filtered.length" class="empty">暂无匹配资料，请调整名称或筛选条件。</p>
          </div>
        </template>
      </template>

      <DramaEditingView v-else-if="tab==='production' && q('view')==='editing'"
        :key="project.project_id+project.revision_id" :reader="reader" :body="drama" :link="link" :q="q" @saved="emit('saved')"/>
      <DramaProductionView @return-to="rememberSelection" @shoot="emit('shoot',$event)" @updated="emit('updated',$event)"
        @saved="emit('saved')"
        v-else-if="tab === 'production'"
        :reader="reader"
        :q="q"
        :link="link"
        :material-link="materialLink"
        :shot-link="shotLink"
      />
    </div>
  </div>
</template>

<style scoped>
.continuity-choice { grid-column: 1 / -1; }
.material-grid.kind-character .material-card {border-radius:12px;box-shadow:var(--vf-shadow-card)}
.material-grid.kind-character .media-thumb {aspect-ratio:1}
.material-grid.kind-character .media-thumb :deep(img) {object-fit:contain;object-position:center}
.material-grid.kind-character .material-copy h3 {order:-1;margin:0 0 4px}
.material-grid.kind-character .material-copy p {margin-top:8px;line-height:1.7;-webkit-line-clamp:2;overflow-wrap:anywhere}
.material-grid.kind-music .material-card .media-thumb {aspect-ratio:3}


.looks-heading { display:flex; align-items:center; gap:12px; flex-wrap:wrap; margin-block:18px 10px }
.looks-heading h3 { margin:0 }
.material-toolbar{display:flex;gap:8px;align-items:center;flex-wrap:wrap;margin:0 0 16px}.material-toolbar label{display:grid;gap:6px;font-size:12px;color:var(--muted)}.material-toolbar select,.toolbar-select{height:36px;padding:0 12px;border:0.5px solid var(--vf-hairline-outer,var(--line));border-radius:8px;background:var(--panel);color:var(--ink);box-shadow:var(--vf-shadow-card);max-width:100%}.toolbar-btn{height:36px;padding:0 14px;white-space:nowrap}.toolbar-count{padding:0 4px;white-space:nowrap}.toolbar-spaces-link{margin-left:auto}.material-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:16px;align-items:stretch}.material-grid.kind-location{grid-template-columns:repeat(auto-fill,minmax(320px,1fr))}.material-card{display:flex;flex-direction:column;background:var(--shell-panel);border:1px solid var(--line);border-radius:8px;overflow:hidden;min-width:0;height:100%}.material-card:hover{border-color:var(--accent)}.material-card .media-thumb{width:100%;aspect-ratio:3/4;height:auto;display:flex;align-items:center;justify-content:center;background:var(--subtle);padding:0;position:relative;overflow:hidden}.material-grid.kind-location .material-card .media-thumb{aspect-ratio:16/10}.material-copy{padding:14px 16px;display:flex;flex-direction:column;flex:1;min-width:0}.material-copy .muted{font-size:12px;line-height:1.4;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.material-copy h3{font-size:16px;margin:6px 0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.material-copy .preview-status{font-size:12px;color:var(--muted);line-height:1.4;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.material-copy p{font-size:13px;color:var(--muted);margin:6px 0 10px;line-height:1.6;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden}
.material-empty-icon{font-size:36px;color:var(--muted);display:grid;place-items:center;width:100%;height:100%;background:var(--subtle)}.material-card .read-more{display:block;margin-top:12px}
.location-card-badges{position:absolute;left:10px;right:10px;bottom:10px;display:flex;align-items:center;justify-content:space-between;gap:8px;pointer-events:none;z-index:2}
.loc-badge{display:inline-flex;align-items:center;padding:3px 9px;border-radius:999px;font-size:11px;font-weight:500;line-height:1.3;background:var(--shell-panel);color:var(--ink);border:1px solid var(--line)}
.loc-badge.world{color:var(--accent);border-color:var(--accent)}
@media(max-width:800px){.material-grid{grid-template-columns:repeat(auto-fill,minmax(160px,1fr));gap:12px}.material-toolbar{align-items:stretch}.material-toolbar label{width:100%}.material-toolbar select{width:100%}}

.short-drama { min-width:0; overflow-wrap:anywhere; }
.with-rail { display:grid; grid-template-columns:162px minmax(0,1fr); gap:26px; align-items:start; }
.workspace-body { min-width:0; }
.category-rail { display:grid; gap:4px; border-right:1px solid var(--line); padding-right:15px; }
.category-rail h2 { font-size:12px; color:var(--muted); margin:3px 8px 12px; }
.category-rail a { padding:10px; font-size:13px; color:var(--muted); border-radius:5px; }
.category-rail a.active { background:var(--shell-button); color:var(--ink); box-shadow:inset 2px 0 var(--accent); }
.panel { background:var(--shell-panel); border:1px solid var(--line); border-radius:8px; padding:20px; min-width:0; }
h2 { font-size:18px; line-height:1.35; margin:0 0 10px; }.panel h2 { font-size:15px; }h3 { font-size:15px; margin:8px 0; }
.muted,small { color:var(--muted); font-size:12px; line-height:1.85; }
.section-head { margin:24px 0 16px; display:flex; align-items:start; justify-content:space-between; gap:20px; }.section-head h2 { margin:3px 0 0; }.workspace-body > .section-head { margin-top:0; }
.stack { display:grid; gap:18px; min-width:0; }
.media-thumb :deep(.project-media) { width:100%; height:100%; aspect-ratio:auto; border-radius:0; background:transparent; border:0; }.media-thumb :deep(.image-open) { width:100%; height:100%; display:block; }.media-thumb :deep(img) { width:100%; height:100%; object-fit:cover; object-position:center 20%; display:block; }.material-grid.kind-location .media-thumb :deep(img) { object-position:center center; }.media-thumb :deep(.media-state) { min-height:0; height:100%; font-size:12px; display:flex; align-items:center; justify-content:center; padding:12px; }
.preview-status { display:block; color:var(--muted); font-size:12px; line-height:1.8; }
.material-copy p { display:-webkit-box; -webkit-box-orient:vertical; -webkit-line-clamp:3; overflow:hidden; }.read-more { display:block; margin-top:12px; color:var(--accent); font-size:12px; }
.setting-grid { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:14px; }
.setting-card { border:1px solid var(--line); border-radius:7px; background:var(--shell-panel); min-width:0; }.setting-card .material-copy { padding:22px; }.setting-card h3 { font-size:18px; margin:12px 0; }.setting-card p { -webkit-line-clamp:4; }
.setting-card:hover { border-color:var(--accent); }
.search { display:flex; gap:8px; flex:1 1 220px; min-width:180px; align-items:center; }.search input { flex:1; min-width:0; height:36px; padding:0 12px; }.search .btn { white-space:nowrap; height:36px; }
.episode-tabs,.scene-links { display:flex; gap:8px; flex-wrap:wrap; }.episode-tabs { margin:18px 0; }.episode-tabs a { border:1px solid var(--line); padding:7px 12px; border-radius:5px; font-size:12px; color:var(--muted); }.episode-tabs a.active { border-color:var(--accent); color:var(--accent); background:transparent; }
.related-link { display:block; color:var(--accent); font-size:13px; line-height:1.7; padding:6px 0; }.scene-links { margin-top:18px; gap:12px; }.scene-links a { color:var(--accent); font-size:12px; }
.empty { color:var(--muted); padding:0; border:0; font-size:13px; line-height:1.8; }
.crumb { display:flex; flex-wrap:wrap; gap:6px 8px; color:var(--muted); font-size:12px; margin-bottom:12px; }
.crumb a { color:var(--muted); }
.reader-layout > .stack { position:sticky; top:16px; align-self:start; gap:16px; }
.btn { justify-self:start; font-size:14px; border-radius:8px; padding:8px 12px; min-height:35px; }
input,select { border:1px solid var(--line); background:var(--panel); color:var(--ink); padding:9px 11px; border-radius:6px; max-width:100%; font:inherit; font-size:13px; }
.eyebrow { color:var(--accent); font-size:11px; letter-spacing:.12em; }
.reader-layout { display:grid; grid-template-columns:minmax(0,1fr) 235px; gap:22px; align-items:start; }.manuscript { padding:32px clamp(20px,3vw,44px); border:1px solid var(--line); border-radius:7px; background:var(--shell-panel); min-width:0; }.manuscript :deep(.drama-prose) { font-size:15px; line-height:1.95; }.manuscript :deep(.drama-prose p) { font-size:15px; line-height:1.95; margin:13px 0; }.manuscript h2 { font-size:22px; }.chapter-heading { border-bottom:1px solid var(--line); padding-bottom:24px; }.chapter-heading h2 { margin:6px 0 12px; font-size:28px; }.script-scene { padding:24px 0; border-bottom:1px solid var(--line); }.scene-heading { display:flex; align-items:center; justify-content:space-between; gap:12px; margin-bottom:16px; }.scene-heading h3 { font-size:19px; margin:0; }
.chapter-nav { display:flex; justify-content:space-between; gap:10px; margin-top:24px; color:var(--accent); font-size:13px; }
@media(max-width:1250px) { .reader-layout { grid-template-columns:minmax(0,1fr); }.reader-layout > aside { grid-template-columns:repeat(2,minmax(0,1fr)); position:static; } }
@media(max-width:800px) { .with-rail { grid-template-columns:minmax(0,1fr); gap:20px; }.category-rail { display:flex; flex-wrap:wrap; border-right:0; border-bottom:1px solid var(--line); padding:0 0 16px; gap:3px; }.category-rail h2 { display:none; }.category-rail a { padding:8px; }.category-rail a.active { box-shadow:none; }.setting-grid,.reader-layout > aside { grid-template-columns:minmax(0,1fr); }.section-head { flex-wrap:wrap; }.panel { padding:16px; }.manuscript { padding:24px 18px; }.chapter-heading h2 { font-size:23px; }.scene-heading h3 { font-size:17px; } }
</style>

<style scoped>
.script-scene:not(:focus-within) .scene-links {display:none}
.script-room > div {min-width:0}
.script-room { display:grid; grid-template-columns:minmax(176px,220px) minmax(0,1fr); gap:24px; align-items:start; container-type:inline-size }
.chapter-index { position:sticky; top:16px; max-height:calc(100vh - 96px); overflow:auto; padding-right:14px; border-right:1px solid var(--line) }
.chapter-index h2 { font-size:14px;font-weight:600; color:var(--muted) }
.chapter-index summary { padding:10px 0; font-weight:600; cursor:pointer }
.chapter-index button { font:inherit; font-size:13px; background:transparent; color:var(--muted); display:block; padding:7px; text-align:left; border:none; border-radius:6px; cursor:pointer }
.chapter-index button:hover,.chapter-index button[aria-current] { color:var(--accent); background:var(--panel) }
.manuscript-chapter { margin-bottom:16px; overflow-wrap:anywhere }
.manuscript-chapter > summary { cursor:pointer; font-weight:600; font-size:20px; line-height:1.6; margin-bottom:12px }
.manuscript-chapter small { color:var(--muted); font-size:13px }
.manuscript-chapter .script-scene { max-width:none; margin:24px 0; font-size:18px }
.manuscript-chapter :deep(.drama-prose) { font:clamp(18px,1.1vw,20px)/1.85 "Songti SC",serif }
.manuscript-chapter [data-scene] { scroll-margin-top:20px }
.workspace-body:has(.drama-dialog) .script-room { grid-template-columns:minmax(0,1fr) }
.workspace-body:has(.drama-dialog) .chapter-index { position:static; max-height:170px }
</style>
