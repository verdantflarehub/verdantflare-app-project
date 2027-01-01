<script setup lang="ts">
import { computed,ref } from 'vue'
import { type DramaGlobal, type DramaState } from '../../platform/project-content'
import type { ProjectReader } from '../../platform/project-reader'
import { defaultLookImpact, defaultLookVersion, lookOriginal, shotId } from '../../platform/shot-looks'
import ShotPreparation from './ShotPreparation.vue'

const props=defineProps<{reader:ProjectReader;material:DramaGlobal;state:DramaState}>()
const emit=defineEmits<{updated:[reader:ProjectReader];saved:[]}>()
const opened=ref(false)
const version=computed(()=>defaultLookVersion(props.material,props.state.key))
const original=computed(()=>lookOriginal(props.material,props.state.key,version.value,
  id=>props.reader.project?.manifest.files.find(f=>f.file_id===id)?.path))
const impact=computed(()=>defaultLookImpact(props.reader.content!.ai_short_drama!,props.material.key,props.state.key))
const portrait=computed(()=>props.material.kind==='character')
const look=computed(()=>{
  const g=props.material,s=props.state,label=g.name+' · '+s.name
  return {material:g.key,state:s.key,version:version.value,shots:[],label,portrait:portrait.value,default:true as const,
    description:[label,g.description,...s.marks.map(m=>m.description)].filter(Boolean).join('，')}
})
</script>
<template>
  <details class="default-look panel" data-testid="default-look" @toggle="opened ||= ($event.target as HTMLDetailsElement).open">
    <summary>{{portrait?'修改形象':'修改服装'}} · {{state.name}}</summary>
    <template v-if="opened">
      <p>仅更新{{material.name}}的「{{state.name}}」。保留原片和本镜手改。</p>
      <div v-if="impact.update.length || impact.kept.length" class="impact">
        <strong>跟随更新 {{impact.update.length}} 镜</strong>
        <span v-for="e in impact.update" :key="shotId(e.target)">{{e.scene}} · {{e.title}}{{e.hasPicture?' · 请核对画面':''}}</span>
        <template v-if="impact.kept.length">
          <strong>保留手改或固定版本 {{impact.kept.length}} 镜</strong>
          <span v-for="e in impact.kept" :key="'keep/'+shotId(e.target)">{{e.scene}} · {{e.title}}</span>
        </template>
      </div>
      <ShotPreparation :reader="reader" :look="look" :frame="{original:original||null}"
        @updated="emit('updated',$event)" @saved="emit('saved')"/>
    </template>
  </details>
</template>
<style scoped>
.default-look {min-width:0;overflow-wrap:anywhere}
summary {font-weight:600;cursor:pointer}
p,.impact {font-size:13px;line-height:1.55}
.impact {display:grid;gap:3px;max-height:156px;overflow:auto;margin-block:12px;padding:10px;background:var(--accent-soft);border-radius:8px}
.impact strong {color:var(--accent)}
.impact span+strong {margin-top:6px}
</style>
