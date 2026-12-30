<script setup lang="ts">
import type { ShotNavigation } from '../../platform/shot-navigation'
import type { WorkObject } from '../../platform/workbench'

const props = defineProps<{
  nav: ShotNavigation
  current: string
  drafts: WorkObject[]
  disabled: boolean
  canAdd: boolean
  panorama: boolean
}>()
const emit = defineEmits<{ choose: [key: string]; add: [] }>()
function change(event: Event, enter?: (key: string) => string | undefined) {
  const select = event.target as HTMLSelectElement
  const key = enter ? enter(select.value) : select.value
  if (key === '+') {
    select.value = props.current
    emit('add')
  } else if (key) emit('choose', key)
}
function label(title: string, index: number, unit: string) {
  return new RegExp('^第\\s*[^ ]+?\\s*' + unit).test(title) ? title : '第 ' + (index + 1) + ' ' + unit + ' · ' + title
}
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
      <select class="shot" aria-label="本场镜头" data-testid="shot-current"
        :disabled="disabled" :value="current" @change="change($event)">
        <option v-for="(item, i) in nav.shots" :key="item.key" :value="item.key">
          {{ label(item.shot.title, i, '镜') }}{{ item.first ? ' · 首拍' : '' }}
        </option>
        <optgroup v-if="drafts.length || canAdd" label="未编入分镜">
          <option v-for="item in drafts" :key="item.key" :value="item.key">{{ item.name }}</option>
          <option v-if="canAdd" value="+">＋ 新建草稿</option>
        </optgroup>
      </select>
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
.shot { flex: 0 1 320px; }
.shot-nav select { text-overflow: ellipsis; }
.previous, .panorama { margin-inline-start: auto; }
.panorama { width: 100%; justify-content: space-between; }
.count, .btn { flex: none; white-space: nowrap; }
.count { color: var(--muted); font-variant-numeric: tabular-nums; }
@container project-workbench (max-width: 740px) {
  .shot-nav { flex-wrap: wrap; gap: 8px; }
  .location { flex-basis: 100%; }
  .previous { order: 1; }
  .shot { order: 2; flex: 1 1 0; }
  .next { order: 3; }
  .count { display: none; }
}
</style>
