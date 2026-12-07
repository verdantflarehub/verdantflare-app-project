<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ProjectReader, readerError, type CastMember, type Detail } from '../platform/project-reader'
import { projectSourceRoute, projectSources } from '../platform/project-source'
import { useHost } from '../platform/host'

/** MV 单元内的演员来源：绑定的角色项目与引用修订；来源不可读时显示「来源不可访问」，不阻断 MV 其余内容。 */
const props = defineProps<{ reader: ProjectReader; detail: Detail }>()
const route = useRoute(), { appSDK } = useHost()
const roleLabel = { lead: '主演', support: '配角', cameo: '客串' } as const
const cast = computed<CastMember[]>(() => props.detail.cast || [])
type SourceState = { busy: boolean; name: string; error: string }
const states = ref<Record<string, SourceState>>({})
let generation = 0, alive = true, hidden = false
const sourceKey = (member: CastMember) => `project:mvcast:${props.detail.key}:${member.key}`
const source = (member: CastMember) => projectSources(props.reader.content).find(s => s.key === sourceKey(member))
function sourceLink(member: CastMember) { const s = source(member); return s && props.reader.project ? projectSourceRoute(props.reader.project, s, route.query) : undefined }
function referenceLink(member: CastMember) { return { path: route.path, query: { ...route.query, tab: 'references', item: undefined, version: undefined, reference: sourceKey(member) } } }
async function check(member: CastMember, token: number) {
  const bound = member.character_source
  if (!bound) return
  states.value = { ...states.value, [member.key]: { busy: true, name: '', error: '' } }
  const next = new ProjectReader(bound.project_id, bound.revision_id)
  let result: SourceState
  try {
    await next.load()
    if (next.project?.manifest.category !== 'character') throw new Error('来源项目类型与固定引用不一致。')
    result = { busy: false, name: next.project.manifest.name, error: '' }
  } catch (cause) { result = { busy: false, name: '', error: readerError(cause) } }
  finally { next.dispose() }
  if (alive && token === generation) states.value = { ...states.value, [member.key]: result }
}
function load() {
  const token = ++generation
  states.value = {}
  if (hidden || !alive) return
  for (const member of cast.value) void check(member, token)
}
function retry(member: CastMember) { if (!hidden && alive) void check(member, generation) }
watch(() => [props.reader, props.detail.key, JSON.stringify(cast.value)], load, { immediate: true })
const stop = appSDK.lifecycle.subscribe(event => {
  if (event === 'hidden') { hidden = true; generation++ }
  if (event === 'active') { hidden = false; load() }
  if (event === 'dispose') { alive = false; generation++ }
})
onBeforeUnmount(() => { alive = false; generation++; stop() })
</script>

<template>
  <section v-if="cast.length" class="panel" data-testid="mv-cast">
    <h2>演员</h2>
    <article v-for="member in cast" :key="member.key" class="cast-row" :data-testid="'mv-cast-' + member.key">
      <div class="cast-head"><strong>{{ member.name }}</strong><span class="role">{{ roleLabel[member.role] }}</span></div>
      <p v-if="!member.character_source" class="muted">未绑定角色项目</p>
      <dl v-else>
        <dt>角色项目</dt>
        <dd>
          <span v-if="states[member.key]?.busy" class="muted" role="status">正在核对来源固定修订…</span>
          <span v-else-if="states[member.key]?.error" class="unavailable" role="alert" data-testid="mv-cast-unavailable">来源不可访问<small class="muted"> · {{ states[member.key].error }}</small> <button type="button" class="btn" @click="retry(member)">重试</button></span>
          <RouterLink v-else-if="states[member.key]?.name && sourceLink(member)" :to="sourceLink(member)!">{{ states[member.key].name }}</RouterLink>
          <span v-else class="muted tabular-nums">{{ member.character_source.project_id }}</span>
        </dd>
        <dt>引用修订</dt><dd class="tabular-nums">{{ member.character_source.revision_id }}</dd>
        <dt>参考图</dt><dd class="tabular-nums">{{ member.character_source.reference_file_ids.length }} 张</dd>
      </dl>
      <RouterLink v-if="member.character_source" class="btn" :to="referenceLink(member)">查看引用详情</RouterLink>
    </article>
  </section>
</template>

<style scoped>
.panel { padding:20px; border:1px solid var(--line); border-radius:12px; background:var(--shell-panel); overflow-wrap:anywhere; }
h2 { font-size:18px; margin:0 0 12px; }
.cast-row + .cast-row { border-top:1px solid var(--line); margin-top:16px; padding-top:16px; }
.cast-head { display:flex; align-items:center; gap:8px; margin-bottom:8px; }
.role { padding:2px 7px; border-radius:5px; font-size:11px; color:var(--accent); border:1px solid var(--accent); }
dl { display:grid; grid-template-columns:100px minmax(0,1fr); gap:8px 12px; margin-bottom:10px; }
dt, .muted { color:var(--muted); }
.unavailable { color:var(--danger); }
.tabular-nums { font-variant-numeric:tabular-nums; }
</style>
