<script setup lang="ts">
import { computed, ref, watch, type ComputedRef } from 'vue'
import { dramaHref,scoreReferenceKey,type DramaView } from '../../platform/drama-route'
import DramaIcon from './DramaIcon.vue'
const props=defineProps<{location:DramaView;focus?:string}>()
const stages=[
  ['overview','全景','overview','panorama'],
  ['script','剧本开发','script','script'],
  ['materials','拍摄备料','character','character'],
  ['boards','分镜设计','boards','production'],
  ['shoot','拍摄','film','desk'],
  ['quality','选片','quality','production'],
  ['editing','剪辑','editing','production'],
  ['delivery','成片交付','delivery','delivery']
]
const cue=computed(()=>scoreReferenceKey(props.location))
const takeTask=computed(()=>props.location.tab==='runs' && props.location.query.run && props.location.query.version?.startsWith('take-'))
const stage=computed(()=>{
  const {tab,view}=props.location
  if(tab==='desk')return 'shoot'
  if(tab==='panorama'||tab==='assets')return 'overview'
  if(tab==='production')return view && ['quality','boards','editing'].includes(view)?view:'shoot'
  if(tab==='overview'||tab==='script')return tab
  if(tab==='music'||cue.value)return 'editing'
  if(tab==='continuity'||takeTask.value)return 'quality'
  if(tab==='runs')return 'overview'
  if(['files','references','delivery'].includes(tab))return 'delivery'
  return 'materials'
})
const groups:Record<string,string[][]>={
  script:[['script','全剧剧本'],['bio','人物小传']],
  materials:[['character','人物'],['wardrobe','服装造型'],['prop','道具'],['location','场景'],['sound','声音']],
  editing:[['editing','剪辑与后期'],['music','项目配乐']],
  quality:[['quality','拍摄视频'],['continuity','镜头衔接']],
  delivery:[['delivery','成果与交付'],['files','文件'],]
}
const current=computed(()=>cue.value?'music':props.location.tab==='script'&&props.location.kind==='character'?'bio':
  props.location.tab==='production'||takeTask.value?stage.value:props.location.tab)

// Scroll only the menu, never the document or the shot player.
function followCurrent(selection: ComputedRef<string | undefined>) {
  const menu = ref<HTMLElement>()
  watch([menu, selection], ([row], _, cleanup) => {
    if (!row) return
    const reveal = () => {
      const item = row.querySelector('a[aria-current="step"], a[aria-current="page"]')
      if (!item || row.scrollWidth <= row.clientWidth) return
      const { left, right } = item.getBoundingClientRect()
      const bounds = row.getBoundingClientRect()
      if (left < bounds.left || right > bounds.right) {
        row.scrollLeft += (left + right - bounds.left - bounds.right) / 2
      }
    }
    reveal()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(reveal)
    observer.observe(row)
    cleanup(() => observer.disconnect())
  }, { flush: 'post' })
  return menu
}
const stageMenu = followCurrent(stage)
const sectionMenu = followCurrent(current)

function path(key:string,tab=key) {
  const view:DramaView={projectId:props.location.projectId,tab,query:{}}
  if (tab==='music' && cue.value) view.material=cue.value
  if (key==='bio') { view.tab='script';view.kind='character' }
  if (['boards','quality','editing'].includes(key)) { view.tab='production';view.view=key }
  if (tab==='music' || groups.materials.some(([id])=>id===tab)) view.kind=tab
  if (['boards','quality','editing'].includes(key) && ['desk','panorama'].includes(props.location.tab) && props.focus?.startsWith('shot/')) {
    const [,episode,scene,shot]=props.focus.split('/')
    if(episode && scene && shot)Object.assign(view,{episode,scene,shot})
  }
  if (['boards', 'quality', 'editing'].includes(key) && props.location.tab === 'production') {
    const { episode, scene, shot } = props.location
    Object.assign(view, { episode, scene, shot })
  }
  if (key==='boards' || key==='quality') {
    delete view.shot
    if (props.location.tab !== 'production' || props.location.view !== key) delete view.scene
  }
  return dramaHref(view)
}
</script>
<template>
  <nav ref="stageMenu" class="stages" aria-label="影视剧制作阶段">
    <RouterLink v-for="[key,name,icon,tab] in stages" :key="key" :to="path(key,tab)"
        :aria-current="stage===key?'step':undefined">
      <DramaIcon :kind="icon"/>{{name}}
    </RouterLink>
  </nav>
  <nav v-if="groups[stage]" ref="sectionMenu" class="sections" aria-label="阶段内容">
    <RouterLink v-for="[id,label] in groups[stage]" :key="id" :to="path(id)"
        :aria-current="current===id?'page':undefined">{{label}}</RouterLink>
  </nav>
</template>
<style scoped>
nav {display:flex;align-items:stretch;gap:4px;min-width:0;max-width:100%;overflow-x:auto;scrollbar-width:thin}
.stages {border-bottom:1px solid var(--line);margin:0 0 14px}
nav a {flex:0 0 auto;display:inline-flex;align-items:center;justify-content:center;gap:7px;min-height:44px;white-space:nowrap;padding-inline:clamp(9px,1.1vw,20px);color:var(--muted);font-size:14px;text-decoration:none}
.stages a {border-bottom:2px solid transparent}
.stages a[aria-current] {color:var(--ink);font-weight:600;border-bottom-color:var(--accent)}
nav a:hover,nav a:focus-visible {background:var(--subtle);color:var(--ink)}
nav a:focus-visible {outline:2px solid var(--accent);outline-offset:-3px}
svg {width:18px;height:18px}
.sections {margin:0 0 15px}
.sections a {font-size:13px;border-radius:8px}
.sections a[aria-current] {color:var(--ink);background:var(--subtle);font-weight:600}
</style>
