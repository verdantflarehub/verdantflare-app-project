<script setup lang="ts">
import {computed} from 'vue'
import type {ProjectReader} from '../platform/project-reader'
import type {RouteLocationRaw} from 'vue-router'
import {unassignedSources} from '../platform/material-source'

const props=defineProps<{reader:ProjectReader;to:RouteLocationRaw}>()
const count=computed(()=>unassignedSources(props.reader.content,props.reader.project?.manifest.asset_refs||[]).length)
</script>
<template>
  <RouterLink v-if="count" class="btn" :to="to">待归属参考 · {{ count }}</RouterLink>
</template>
