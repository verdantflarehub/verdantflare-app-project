<script setup lang="ts">
import {computed,ref,onBeforeUnmount,watch} from 'vue'
import {worldTarget} from '../platform/route-links'
import {useHost} from '../platform/host'
import type {AssetRef} from '../platform/project-content'
const props=defineProps<{refs?:AssetRef[];target?:string;label?:string;direct?:{asset_id?:string|null;asset_version_id?:string|null}}>()

const matches=computed<AssetRef[]>(()=>{
  const source=props.direct
  if(source?.asset_id && source.asset_version_id)return [{asset_id:source.asset_id,asset_version_id:source.asset_version_id,purpose:props.label||'固定来源'}]
  return props.target ? props.refs?.filter(r=>r.target===props.target)??[] : []
})
const error=ref(false)
let request:AbortController|undefined
function cancel(){request?.abort();error.value=false}
watch(matches,cancel)
onBeforeUnmount(cancel)
async function open(source:AssetRef){
  cancel()
  const controller=request=new AbortController()
  try{
    const dest=worldTarget(source.asset_id,source.asset_version_id)
    await useHost().appSDK.capabilities.call('navigation.openApp',{appId:dest.appId,path:dest.path},{signal:controller.signal})
  }catch{if(!controller.signal.aborted)error.value=true}
}
</script>
<template>
  <div v-if="matches.length" class="material-source">
    <button v-for="(source,i) in matches" :key="i" class="btn" type="button" @click="open(source)" :title="source.purpose">数字世界 · {{label || source.purpose}}<template v-if="label && !direct"> · {{source.purpose}}</template></button>
    <span v-if="error" role="alert">来源暂不可用，请核对权限后重试。</span>
  </div>
</template>
<style scoped>.material-source{display:flex;align-items:center;gap:8px;flex-wrap:wrap}.material-source button{font-size:13px;overflow-wrap:anywhere;white-space:normal}</style>
