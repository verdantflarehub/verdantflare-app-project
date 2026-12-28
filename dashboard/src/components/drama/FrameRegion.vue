<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import type {ProjectReader} from '../../platform/project-reader'
import {frameRegion,readFrameRegion,type FramePoint,type FrameRegion} from '../../platform/frame-region'

const props=defineProps<{reader:ProjectReader;file:string;value:string;disabled:boolean}>()
const emit=defineEmits<{change:[value:string];valid:[ok:boolean]}>()
const source=ref(''),error=ref(''),photo=ref<HTMLImageElement>(),loaded=ref(false)
const saved=computed(()=>readFrameRegion(props.value))
const drag=ref<{id:number;start:FramePoint;box?:FrameRegion}>()
const box=computed(()=>drag.value ? drag.value.box : saved.value)
const valid=computed(()=>loaded.value && !drag.value && !!saved.value && saved.value.width===photo.value?.naturalWidth &&
  saved.value.height===photo.value.naturalHeight)
watch(valid,ok=>emit('valid',ok),{immediate:true})
watch(()=>props.reader,async(reader,_,cleanup)=>{
  let live=true
  cleanup(()=>{live=false})
  // The parent keys this view by the immutable source version. Saving a
  // selection replaces the reader, but the decoded pixels are still valid.
  error.value='';drag.value=undefined
  try {
    const url=await reader.media(props.file,'image')
    if(!live)return
    source.value=url
    if(photo.value?.src===new URL(url,location.href).href && photo.value.complete && photo.value.naturalWidth)loaded.value=true
  }catch{if(live){loaded.value=false;error.value='原图读取失败，请重开本镜。'}}
},{immediate:true})
const style=computed(()=>{
  const r=box.value
  if(r)return {left:100*r.x/r.width+'%',top:100*r.y/r.height+'%',width:100*r.w/r.width+'%',height:100*r.h/r.height+'%'}
})
function point(e:PointerEvent){
  const rect=photo.value!.getBoundingClientRect()
  return {x:(e.clientX-rect.left)/rect.width,y:(e.clientY-rect.top)/rect.height}
}
function start(e:PointerEvent){
  if(props.disabled || !loaded.value || !e.isPrimary || e.button!==0 || drag.value)return
  photo.value!.setPointerCapture(e.pointerId)
  drag.value={id:e.pointerId,start:point(e)}
  error.value=''
}
function move(e:PointerEvent){
  if(drag.value?.id!==e.pointerId)return
  const img=photo.value!
  drag.value.box=frameRegion(img.naturalWidth,img.naturalHeight,drag.value.start,point(e))
}
function finish(e:PointerEvent){
  if(drag.value?.id!==e.pointerId)return
  move(e)
  const selected=drag.value.box
  drag.value=undefined
  if(props.disabled)return
  if(!selected){error.value='请重新框选，选区不能是空白或整张图。';emit('change','');return}
  emit('change',JSON.stringify(selected))
}
</script>
<template>
  <div class="selection">
    <div v-if="source" class="canvas">
      <img ref="photo" :src="source" alt="在原图上拖动圈选修改范围" data-testid="region-image" draggable="false"
        @load="loaded=true" @error="loaded=false;error='原图加载失败，请重开本镜。'"
        @pointerdown.prevent="start" @pointermove="move" @pointerup="finish" @lostpointercapture="drag=undefined" @pointercancel="drag=undefined"/>
      <span v-if="box" :style="style" data-testid="region-box"/>
    </div>
    <small role="status">{{error || (!loaded?'正在读取原图…':box?('选区 '+box.w+' × '+box.h+' 像素 · 拖动可重选'):'在图上拖动，框住要修改的位置')}}</small>
  </div>
</template>
<style scoped>
.selection {display:grid;justify-items:center;gap:6px;min-width:0;margin-bottom:8px}
.canvas {position:relative;max-width:100%;overflow:hidden;border-radius:8px}
img {display:block;max-width:100%;max-height:38vh;cursor:crosshair;touch-action:none;user-select:none;-webkit-user-drag:none}
span {position:absolute;pointer-events:none;box-sizing:border-box;border:2px solid white;outline:1px solid #08776f;background:#13d7bf26;box-shadow:0 0 0 100vmax #07141b61}
small {color:var(--muted)}
</style>
