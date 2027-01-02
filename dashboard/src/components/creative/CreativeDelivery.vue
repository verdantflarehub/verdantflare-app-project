<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import ProjectMedia from '../ProjectMedia.vue'
import CreativeDeliveryEditor from './CreativeDeliveryEditor.vue'
import { useOriginalDownload } from '../../platform/original-download'
import {
  deliverySelection,
  deliveryState,
  editName,
  formatName,
  reviewLabel,
} from '../../platform/creative-delivery'
import type { ProjectReader } from '../../platform/project-reader'

const props = defineProps<{ reader: ProjectReader; writable: boolean }>()
const emit = defineEmits<{ saved: [revision: string] }>()
const route = useRoute()
const work = computed(() => props.reader.content!.creative_video!)
const selection = computed(() => {
  const { variant, package: pack } = route.query
  // An absent key requests the latest export. A malformed key never does.
  if ([variant, pack].some((v) => v !== undefined && (typeof v !== 'string' || !v))) {
    return { missing: true, variant: undefined, pack: undefined, packages: [] }
  }
  return deliverySelection(work.value, String(variant ?? ''), String(pack ?? ''))
})
const variant = computed(() => selection.value.variant)
const pack = computed(() => selection.value.pack)
const reviews = computed(() =>
  work.value.reviews.filter((r) =>
    r.target_kind === 'package'
      ? r.target_key === pack.value?.key
      : r.target_kind === 'edit' && r.target_key === variant.value?.edit_key,
  ),
)
const link = (v: string, p?: string) => ({
  path: route.path,
  query: { ...route.query, variant: v, package: p },
})
const source = computed(() => ({
  path: route.path,
  query: {
    ...route.query,
    tab: 'edit',
    edit: variant.value?.edit_key || undefined,
    variant: undefined,
    package: undefined,
  },
}))
const { downloading, downloadProblem, downloadOriginal, cancelDownload } = useOriginalDownload()
watch(() => [props.reader.project?.revision_id, pack.value?.key, pack.value?.media_file_id], cancelDownload, {
  flush: 'sync',
})
</script>
<template>
  <section class="delivery">
    <div v-if="!work.delivery_variants.length" class="empty">
      <p>尚无成片。</p>
      <RouterLink :to="source" aria-current-value="false">{{ work.edits.length ? '选择剪辑方案生成成片' : '前往剪辑' }}</RouterLink>
    </div>
    <div v-else class="layout">
      <nav aria-label="交付版">
        <h2>交付版</h2>
        <RouterLink
          v-for="(v, index) in work.delivery_variants"
          :key="v.key"
          :to="link(v.key)"
          :aria-current="!selection.missing && variant?.key === v.key ? 'page' : undefined"
        >
          <strong>第 {{ index + 1 }} 版 · {{ formatName(v) }}</strong>
          <span>{{ editName(work.edits, v.edit_key) }} · {{ v.target_frames }} 帧</span>
        </RouterLink>
      </nav>
      <p v-if="selection.missing" role="alert">此版本在当前修订中不可用，请重新选择交付版。</p>
      <div v-else-if="variant" class="current">
        <div class="bar">
          <h2>{{ formatName(variant) }} · {{ variant.target_frames }} 帧</h2>
          <button
            v-if="pack"
            class="btn primary"
            data-testid="delivery-download"
            :disabled="downloading"
            @click="downloadOriginal(reader, pack.media_file_id)"
          >
            {{ downloading ? '正在取回…' : '下载成片' }}
          </button>
        </div>
        <div v-if="selection.packages.length > 1" class="bar" aria-label="导出版本">
          <RouterLink
            v-for="(item, i) in selection.packages"
            :key="item.key"
            :to="link(variant.key, item.key)"
            :aria-current="pack?.key === item.key ? 'page' : undefined"
            >导出 {{ i + 1 }} · {{ deliveryState(item.state) }}</RouterLink
          >
        </div>
        <p v-if="downloadProblem" role="alert">{{ downloadProblem }}</p>
        <ProjectMedia
          v-if="pack"
          :key="pack.key"
          :reader="reader"
          :file-id="pack.media_file_id"
          kind="video"
          label="成片"
        />
        <p v-else>此交付版尚未登记成片。</p>
        <div class="bar">
          <RouterLink :to="source" aria-current-value="false">{{
            variant.edit_key ? '回到剪辑 · ' + editName(work.edits, variant.edit_key) : '选择剪辑方案'
          }}</RouterLink>
          <span v-if="pack">{{ deliveryState(pack.state) }}</span>
          <span
            >{{ variant.channel === 'studio' ? 'Studio 导出' : variant.channel }} ·
            {{ variant.territory === 'internal' ? '项目内' : variant.territory }} ·
            {{ variant.language === 'und' ? '未指定语言' : variant.language }}</span
          >
        </div>
        <div v-if="reviews.length">
          <h3>审核记录</h3>
          <p v-for="r in reviews" :key="r.key">
            {{ r.target_kind === 'package' ? '成片' : '剪辑' }} · {{ reviewLabel(r.kind) }} ·
            {{ deliveryState(r.state) }}
          </p>
        </div>
      </div>
    </div>
    <details v-if="writable && !selection.missing">
      <summary>编辑交付与审核</summary>
      <CreativeDeliveryEditor
        :key="JSON.stringify([reader.project?.revision_id, variant?.key, pack?.key])"
        :reader="reader"
        :package-key="pack?.key"
        :variant-key="variant?.key"
        @saved="emit('saved', $event)"
      />
    </details>
  </section>
</template>
<style scoped>
.delivery,
.current,
nav {
  min-width: 0;
  display: grid;
  gap: 16px;
  align-content: start;
}
.layout {
  display: grid;
  grid-template-columns: minmax(225px, 1fr) minmax(0, 2fr);
  gap: 24px;
}
.bar {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
}
h2,
h3,
p {
  margin: 0;
}
h2 {
  font-size: 18px;
}
h3 {
  font-size: 16px;
}
nav {
  gap: 6px;
}
nav a {
  display: grid;
  gap: 5px;
  border: 1px solid var(--line);
  padding: 14px;
  border-radius: 8px;
}
a {
  color: var(--accent);
}
a[aria-current="page"] {
  border-color: var(--accent);
  text-decoration: underline;
  text-underline-offset: 4px;
}
span {
  color: var(--muted);
}
details {
  border-top: 1px solid var(--line);
  padding-top: 16px;
}
summary {
  cursor: pointer;
}
@media (max-width: 800px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
  }
  nav {
    grid-template-columns: repeat(auto-fit, minmax(min(214px, 100%), 1fr));
  }
  nav h2 {
    grid-column: 1/-1;
  }
}
</style>
