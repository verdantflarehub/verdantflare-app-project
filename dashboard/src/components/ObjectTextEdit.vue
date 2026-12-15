<script setup lang="ts">
import {computed,inject,ref,watch} from 'vue'
import type {ProjectReader} from '../platform/project-reader'
import type {ObjectText} from '../platform/object-text'
import ProjectEditDialog from './ProjectEditDialog.vue'
const props=defineProps<{reader:ProjectReader;target:ObjectText}>()
const reload=inject<()=>void>('reloadProject')
const project=computed(()=>props.reader.project)
const open=ref(false)
watch(()=>[props.reader,props.target.kind,props.target.key,project.value?.revision_id,project.value?.can_write],()=>{open.value=false})
function saved(){open.value=false;reload?.()}
</script>
<template>
  <template v-if="project?.can_write===true && project.revision_id===project.head_revision_id">
    <button type="button" class="btn" :aria-label="'MCP 对话 · '+target.title" @click="open=true">MCP 对话</button>
    <ProjectEditDialog v-if="open" :reader="reader" mode="object-text" :text-target="target" @close="open=false" @saved="saved"/>
  </template>
</template>
