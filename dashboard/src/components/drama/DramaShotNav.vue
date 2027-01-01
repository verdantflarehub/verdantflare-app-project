<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import type { ShotNavigation } from '../../platform/shot-navigation'
import type { WorkObject } from '../../platform/workbench'

const props = defineProps<{
  nav: ShotNavigation
  current: string
  drafts: WorkObject[]
  disabled: boolean
  canAdd: boolean
  panorama: boolean
  marked?: Set<string>
}>()
const emit = defineEmits<{ choose: [key: string]; add: [] }>()
const listID = useId()
const trigger = ref<HTMLButtonElement>()
const search = ref<HTMLInputElement>()
const list = ref<HTMLElement>()
const open = ref(false)
const query = ref('')
const cursor = ref(0)
function change(event: Event, enter: (key: string) => string | undefined) {
  const key = enter((event.target as HTMLSelectElement).value)
  if (key) emit('choose', key)
}
function label(title: string, index: number, unit: string) {
  return new RegExp('^第\\s*[^ ]+?\\s*' + unit).test(title) ? title : '第 ' + (index + 1) + ' ' + unit + ' · ' + title
}
function caption({ shot, first }: ShotNavigation['active']) {
  const name = shot.title.startsWith(shot.key) ? shot.title : shot.key + ' · ' + shot.title
  return first ? name + ' · 首拍' : name
}
const title = computed(() => props.drafts.find(d => d.key === props.current)?.name ?? caption(props.nav.active))
const choices = computed(() => {
  if (!open.value) return []
  const items = props.nav.findShots(query.value).map(item => ({
    key: item.key, text: caption(item),
    place: query.value.trim() ? label(item.episode.title,item.ei,'集') + ' · ' + label(item.scene.title,item.si,'场') : '',
  }))
  if (!query.value.trim()) {
    for (const d of props.drafts) items.push({key:d.key, text:d.name, place:'未编入分镜'})
    if (props.canAdd) items.push({key:'+', text:'＋ 新建草稿', place:''})
  }
  return items
})
function move(index: number) {
  cursor.value = Math.max(0,Math.min(index,choices.value.length - 1))
  nextTick(() => list.value?.children?.[cursor.value]?.scrollIntoView?.({block:'nearest'}))
}
function close(restore = false) {
  open.value = false
  query.value = ''
  if (restore) trigger.value?.focus?.({preventScroll:true})
}
function toggle() {
  if (open.value || props.disabled) return close()
  open.value = true
  move(choices.value.findIndex(c => c.key === props.current))
  nextTick(() => search.value?.focus?.({preventScroll:true}))
}
function pick(key?: string) {
  if (!key || props.disabled || !choices.value.some(c => c.key === key)) return
  close(true)
  if (key === '+') emit('add')
  else emit('choose',key)
}
function navigate(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229) return
  if (event.key === 'Escape') close(true)
  else if (event.key === 'Enter') pick(choices.value[cursor.value]?.key)
  else if (event.key === 'ArrowDown') move(cursor.value+1)
  else if (event.key === 'ArrowUp') move(cursor.value-1)
  else return
  event.preventDefault()
  event.stopPropagation()
}
function leave(event: FocusEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null)) close()
}
watch(() => [props.current,props.disabled], () => close())
</script>

<template>
  <div class="shot-nav" :class="{ panorama }">
    <div class="location">
      <select v-if="nav.episodes.length > 1" aria-label="选择集" data-testid="shot-episode"
        :disabled="disabled" :value="nav.episode.key" @change="change($event, nav.enterEpisode)">
        <option v-for="(ep, i) in nav.episodes" :key="ep.key" :value="ep.key" :disabled="!ep.scenes.some(s => s.shots.length)">
          {{ label(ep.title, i, '集') }}
        </option>
      </select>
      <select aria-label="选择场次" data-testid="shot-scene"
        :disabled="disabled" :value="nav.scene.key" @change="change($event, nav.enterScene)">
        <option v-for="(scene, i) in nav.episode.scenes" :key="scene.key" :value="scene.key" :disabled="!scene.shots.length">
          {{ label(scene.title, i, '场') }}
        </option>
      </select>
    </div>
    <slot v-if="panorama" />
    <template v-else>
      <div class="shot" @focusout="leave">
        <button type="button" class="current" ref="trigger" data-testid="shot-current" :value="current"
          :disabled="disabled" :aria-expanded="open" aria-haspopup="listbox" :aria-controls="open ? listID : undefined"
          :aria-label="'本场镜头 · ' + title + (marked?.has(current) ? ' · 有视频' : '')" :title="title" @click="toggle" @keydown.down.prevent="toggle">
          <span v-if="marked?.has(current)" aria-label="有视频" class="film">▶</span>
          <span class="caption">{{ title }}</span>
        </button>
        <div class="picker" v-if="open">
          <input ref="search" role="combobox" aria-label="查找全剧镜头" data-testid="shot-query"
            placeholder="输入镜号或镜名，查找全剧" autocomplete="off" maxlength="128"
            aria-expanded="true" :aria-controls="listID" aria-autocomplete="list"
            :aria-activedescendant="choices[cursor] ? listID + '-' + cursor : undefined"
            :value="query" @input="query = ($event.target as HTMLInputElement).value; move(0)" @keydown="navigate" />
          <div ref="list" :id="listID" role="listbox" aria-label="镜头">
            <button v-for="(item,i) in choices" :key="item.key" type="button" tabindex="-1" role="option"
              :id="listID+'-'+i" :aria-selected="current === item.key" :class="{active:cursor === i}"
              :data-testid="'pick-'+item.key" @mousedown.prevent @click="pick(item.key)">
              <span v-if="marked?.has(item.key)" aria-label="有视频" class="film">▶</span>
              {{ item.text }}<small v-if="item.place">{{ item.place }}</small>
            </button>
          </div>
          <p role="status" v-if="!choices.length">没有找到镜头</p>
        </div>
      </div>
      <button class="btn previous" data-testid="shot-previous"
        :disabled="disabled || current !== nav.active.key || !nav.index"
        @click="emit('choose', nav.shots[nav.index - 1].key)">上一镜</button>
      <span v-if="current === nav.active.key" class="count">{{ nav.index + 1 }} / {{ nav.shots.length }}</span>
      <button class="btn next" data-testid="shot-next"
        :disabled="disabled || current !== nav.active.key || nav.index === nav.shots.length - 1"
        @click="emit('choose', nav.shots[nav.index + 1].key)">下一镜</button>
    </template>
  </div>
</template>

<style scoped>
.shot-nav, .location { display: flex; align-items: center; gap: 10px; min-width: 0; }
.location { flex: 0 1 44%; }
.location select { flex: 1 1 0; }
.shot { flex: 0 1 320px; position: relative; min-width: 0; }
.current { display: flex; align-items: center; gap: 6px; width: 100%; padding: 9px; border-radius: 8px; border: 1px solid var(--line); background: var(--shell-panel); }
.current::after { content: ''; margin: 0 4px 3px auto; width: 6px; height: 6px; flex: none; transform: rotate(45deg); border: solid currentColor; border-width: 0 1px 1px 0; }
.caption { overflow:hidden; white-space:nowrap; text-overflow:ellipsis; }
.film { color:var(--accent); font-size:11px; }
.picker { position:absolute; z-index:6; top:calc(100% + 5px); inset-inline-start:0; width:100%; min-width:280px; background:var(--shell-panel); padding:8px; border:1px solid var(--line); border-radius:10px; box-shadow:var(--shadow); }
.picker input { width:100%; }
.picker [role=listbox] { margin-top:6px; max-height:min(300px,35vh); overflow:auto; overscroll-behavior:contain; }
.picker button { display:block; width:100%; padding:9px; border-radius:6px; text-align:left; overflow-wrap:anywhere; }
.picker button.active, .picker button:hover { background:var(--selected); }
.picker button[aria-selected=true] { color:var(--accent); font-weight:600; }
.picker small { display:block; color:var(--muted); font-weight:400; }
.picker p { color:var(--muted); padding:10px; }
.shot-nav select { text-overflow: ellipsis; }
.previous, .panorama { margin-inline-start: auto; }
.panorama { width: 100%; justify-content: space-between; }
.count, .btn { flex: none; white-space: nowrap; }
.count { color: var(--muted); font-variant-numeric: tabular-nums; }
@container project-workbench (max-width: 740px) {
  .shot-nav { position:relative; flex-wrap: wrap; gap: 8px; }
  .location { flex-basis: 100%; }
  .previous { order: 1; }
  .shot { position:static; order: 2; flex: 1 1 0; }
  .picker { min-width:0; }
  .next { order: 3; }
  .count { display: none; }
}
</style>
