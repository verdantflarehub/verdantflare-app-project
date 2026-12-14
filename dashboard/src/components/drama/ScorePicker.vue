<script setup lang="ts">
import {onBeforeUnmount,ref} from 'vue'
import {collectProjects} from '../../platform/project-management'
import {callTool} from '../../platform/mcp'
import {dramaHref} from '../../platform/drama-route'
import type {ProjectItem} from '../../platform/project-content'
const projects=ref<ProjectItem[]>([]),open=ref(false),loading=ref(false),error=ref(false)
let token=0
async function toggle(){
  open.value=!open.value
  const id=++token
  if(!open.value)return
  loading.value=true
  error.value=false
  projects.value=[]
  try{
    const items=await collectProjects('ai_short_drama',args=>callTool('project.list',{...args,require_write:true}),()=>id===token)
    if(id===token)projects.value=items.filter(p=>p.can_write===true)
  }catch{if(id===token)error.value=true}
  finally{if(id===token)loading.value=false}
}
onBeforeUnmount(()=>{++token})
</script>
<template>
 <section class="score-picker">
  <button class="btn" data-testid="pick-score-project" :aria-expanded="open" @click="toggle">为短剧配乐</button>
  <template v-if="open">
   <p v-if="loading" role="status">正在读取可编辑的短剧…</p>
   <p v-else-if="error" role="alert">暂时无法读取短剧，请重新打开选择。</p>
   <p v-else-if="!projects.length">没有可编辑的短剧，请联系项目所有者。</p>
   <template v-else>
    <p>选择已有短剧，新建配乐或继续制作。</p>
    <nav aria-label="选择配乐项目">
     <RouterLink v-for="p in projects" :key="p.project_id" :to="dramaHref({projectId:p.project_id,tab:'music',kind:'music',query:{}})">{{p.name}}</RouterLink>
    </nav>
   </template>
  </template>
 </section>
</template>
<style scoped>
.score-picker {margin:12px 0}
nav {display:grid;grid-template-columns:repeat(auto-fill,minmax(190px,1fr));gap:8px;max-height:40vh;overflow:auto}
a {padding:12px 16px;color:var(--ink);background:var(--shell-panel);border:1px solid var(--line);border-radius:10px;overflow-wrap:anywhere}
a:hover {border-color:var(--accent)}
</style>
