<script setup lang="ts">
import { computed, onBeforeUnmount, shallowRef, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { dramaBrowserTarget } from '../platform/drama-route'
import { ProjectReader, readerError } from '../platform/project-reader'
import { projectSourceRoute, scoreSongs, type ScoreSong, type ProjectSource } from '../platform/project-source'
import { useHost } from '../platform/host'
import MusicFixedSource from './MusicFixedSource.vue'
import ProjectMedia from './ProjectMedia.vue'

const props = defineProps<{ reader: ProjectReader; source: ProjectSource }>()
const route = useRoute(), { appSDK } = useHost()
const sourceReader = shallowRef<ProjectReader>(), busy = ref(false), error = ref('')
const song = shallowRef<ScoreSong>()
const score = computed(() => props.source.category === 'music' && !props.source.musicInput)
const target = computed(() => {
  const link = projectSourceRoute(props.reader.project!, props.source, route.query)
  if (!score.value) return link
  // Project navigation opens the current head. The player above the link
  // is the only source for the immutable audio used in this drama.
  if (!song.value?.object) return { ...link, query: { ...link.query, revision: undefined } }
  return { ...link, query: { ...link.query, tab: 'desk', target: song.value.object, item: undefined, revision: undefined } }
})
const usage = computed(() => {
  const source = props.source
  if (score.value) {
    const link = dramaBrowserTarget(route.fullPath, { tab: 'music', reference: undefined, material: source.item })
    if (link) return link
  }
  return { path: route.path, query: { ...route.query, reference: undefined, tab: source.ownerGroup || (source.category === 'music' ? 'music' : source.key.startsWith('project:character:') ? 'character' : 'cast'), version: source.ownerVersion, item: source.ownerGroup || (source.category !== 'music' && !source.key.startsWith('project:character:')) ? source.item : undefined, material: source.ownerGroup ? undefined : (source.category === 'music' || source.key.startsWith('project:character:')) ? source.item : undefined } }
})
let generation = 0, alive = true, hidden = false
function clear() { generation++; song.value = undefined; sourceReader.value?.dispose(); sourceReader.value = undefined; busy.value = false }
async function load() {
  clear(); error.value = ''; if (hidden || !alive || props.source.musicInput) return
  const token = generation, source = props.source, next = new ProjectReader(source.project_id, source.revision_id)
  busy.value = true; sourceReader.value = next
  try {
    await next.load()
    if (next.project?.manifest.category !== source.category) throw Error('来源项目类型与固定引用不一致。')
    if (!alive || token !== generation) return
    if (source.category === 'music') {
      song.value = scoreSongs(next.project, next.content).find(item => item.key === source.sourceItem)
      if (!song.value) throw Error('来源固定修订没有这首歌曲。')
    }
  } catch (cause) {
    next.dispose()
    if (alive && token === generation) { sourceReader.value = undefined; error.value = readerError(cause) }
  } finally { if (alive && token === generation) busy.value = false }
}
watch(() => [props.reader, props.source.key, props.source.sourceItem, props.source.project_id, props.source.revision_id], () => void load(), { immediate: true })
function denySource() {
  clear()
  error.value = '当前账号无法读取这版音频，请重新核对来源。'
}
const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden') { hidden = true; clear() }
  if (event === 'active') { hidden = false; void load() }
  if (event === 'dispose') { alive = false; clear() }
})
onBeforeUnmount(() => { alive = false; clear(); stop() })
</script>

<template>
  <section class="panel"><h2>{{ source.name }}</h2><dl v-if="!score"><dt>来源类型</dt><dd>{{ source.category === 'music' ? '音乐' : '角色' }}项目固定修订</dd><dt>用途</dt><dd>{{ source.purpose }}</dd><template v-if="!source.musicInput"><dt>来源项目</dt><dd>{{ source.project_id }}</dd><dt>固定修订</dt><dd>{{ source.revision_id }}</dd><template v-if="source.sourceItem"><dt>固定业务对象</dt><dd>{{ source.sourceItem }}</dd></template></template></dl>
    <ProjectMedia v-if="source.preview_file_id" :reader="reader" :file-id="source.preview_file_id" kind="image" :label="source.name" />
    <MusicFixedSource v-if="source.musicInput" :source="source.musicInput" />
    <p v-else-if="busy" class="muted" role="status">正在核对来源固定修订…</p>
    <div v-else-if="error" role="alert"><p>来源不可访问</p><p class="muted">{{ error }}</p><button class="btn" @click="load">重试来源读取</button></div>
    <template v-else-if="sourceReader?.project">
      <ProjectMedia v-if="!source.preview_file_id && source.sourceReferenceFileIds?.length" :reader="sourceReader" :file-id="source.sourceReferenceFileIds[0]" kind="image" :label="source.name" />
      <template v-if="song">
        <p class="muted">{{ sourceReader.project.manifest.name }} · 本剧使用的版本</p>
        <h3>{{ song.title }}</h3>
        <ProjectMedia v-if="song.file" :reader="sourceReader" :file-id="song.file" kind="audio" :label="song.title" @denied="denySource" />
        <details>
          <summary>版本信息</summary>
          <dl>
            <dt>来源项目</dt><dd>{{ source.project_id }}</dd>
            <dt>固定修订</dt><dd>{{ source.revision_id }}</dd>
            <dt>歌曲编号</dt><dd>{{ source.sourceItem }}</dd>
          </dl>
        </details>
      </template>
      <template v-else>
        <p>当前权限：已读取此固定修订。</p><p>{{ sourceReader.project.manifest.name }}</p><p class="muted">{{ sourceReader.content?.overview || '来源未填写概述。' }}</p>
      </template>
      <RouterLink class="btn" :to="target">{{ score ? '打开歌曲最新版' : '打开来源详情' }}</RouterLink>
    </template>
    <h3>许可与适配</h3><p class="muted">项目读取权限不代表素材已获使用许可。此关系未登记使用范围与期限，请核对来源说明。</p>
  </section>
  <section class="panel"><h2>本项目使用位置</h2><RouterLink class="btn" :to="usage">{{ source.purpose }} · {{ source.name }}</RouterLink></section>
</template>

<style scoped>
.panel { padding:20px; border:1px solid var(--line); border-radius:12px; background:var(--shell-panel); color:var(--ink); min-width:0; overflow-wrap:anywhere; }h2, h3 { color:var(--ink); }h2 { font-size:18px; margin-bottom:12px; }h3 { margin:16px 0 8px; }.muted,dt { color:var(--muted); }dl { display:grid; grid-template-columns:80px minmax(0,1fr); gap:12px; margin:16px 0; }[role=alert] { color:var(--danger); }
details { margin: 16px 0; color: var(--muted); } summary { cursor: pointer; }
.panel + .panel { margin-top: 12px; }
</style>
