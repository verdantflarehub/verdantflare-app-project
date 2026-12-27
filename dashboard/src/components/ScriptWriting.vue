<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useHost } from '../platform/host'
import { rewriteAvailable } from '../platform/drama-rewrite'
import { batchDrafts, slot } from '../platform/script-batch'
import { commitID } from '../platform/asset-import'
import type { ProjectOpen } from '../platform/project-content'
import {
  replaceSelection,
  type TextSelection,
  type Workbench,
  type WorkbenchChange,
} from '../platform/workbench'

const props = defineProps<{
  selection?: TextSelection
  skill: string
  project: ProjectOpen
  object: string
  data: Workbench
  disabled: boolean
  save: (ops: WorkbenchChange[]) => Promise<boolean>
}>()
const emit = defineEmits<{ busy: [boolean]; denied: []; edit: [field: string, value: string] }>()
const { appSDK } = useHost()
const format = computed(() => props.project.manifest.extensions?.['studio.production_format'])
const row = computed(() => props.data[props.object])
const unit = ref('完整剧本')
const position = computed(() => format.value === 'batch' && slot(props.object))
const pendingStory = computed(
  () => position.value && position.value.story && !row.value?.scenes?.value.trim(),
)
const enabled = ref(false),
  working = ref(false),
  message = ref(''),
  count = ref(20)
const preview = ref<{ field: string; text: string; revision: string; range?: TextSelection }>()
const retries = new Map<string, string>()
const controller = new AbortController()
let stop: boolean = false
function stopWriting() {
  stop = true
}
onBeforeUnmount(() => {
  stop = true
  controller.abort()
})
watch([() => props.object, () => props.skill], () => {
  message.value = ''
  preview.value = undefined
})
watch(
  () => props.project.revision_id,
  async (revision) => {
    try {
      const available = await rewriteAvailable(appSDK, props.project.project_id, revision, controller.signal)
      if (revision === props.project.revision_id) enabled.value = available
    } catch (e) {
      if (e instanceof Error && e.name === 'ProjectAccessChanged') emit('denied')
      enabled.value = false
    }
  },
  { immediate: true },
)
async function propose(kind: string, object: string, instruction: string, excerpt?: string) {
  const p = props.project
  const name = JSON.stringify([p.project_id, p.revision_id, kind, object, instruction, excerpt])
  const operation = retries.get(name) || commitID()
  retries.set(name, operation)
  const result = await appSDK.app.request(
    {
      method: 'POST',
      path: '/api/v1/project/drama_rewrite',
      body: {
        project_id: p.project_id,
        expected_revision_id: p.revision_id,
        operation_id: operation,
        target: { kind, key: object, ...(excerpt ? { excerpt } : {}) },
        instruction,
      },
    },
    { signal: controller.signal },
  )
  if ([401, 403].includes(result.status)) {
    stop = true
    emit('denied')
    throw Error('项目权限已变更。')
  }
  if (result.status === 409) {
    stop = true
    throw Error('当前稿有更新，请重新读取。')
  }
  const r = result.data as {
    project_id: string
    revision_id: string
    operation_id: string
    target: { kind: string; key: string }
    text: string
  }
  if (
    result.status !== 200 ||
    !r ||
    r.project_id !== p.project_id ||
    r.revision_id !== p.revision_id ||
    r.operation_id !== operation ||
    r.target?.kind !== kind ||
    r.target?.key !== object ||
    typeof r.text !== 'string' ||
    !r.text.trim() ||
    props.project.revision_id !== p.revision_id
  )
    throw Error('本稿结果未确认，可单独重试。')
  retries.delete(name)
  return r.text
}
async function run(kind: string, batch = false) {
  if (props.disabled || working.value || !enabled.value) return
  const n = batch ? count.value : 1
  if (!Number.isInteger(n) || n < 1 || n > 20) return
  const story = batch ? unit.value === '故事方案' : kind === 'script_outline' && !!pendingStory.value
  if (batch && !row.value?.outline?.value.trim()) {
    message.value = '请先保存共用大纲。'
    return
  }
  const range = kind === 'script_polish' ? props.selection : undefined
  if (
    !window.confirm(
      '将向组织已配置的文字服务提交' +
        (range ? '选段及故事资料' : '当前稿的故事资料') +
        '，共 ' +
        n +
        ' 次。' +
        (batch ? unit.value + '，' : '') +
        '费用以组织服务为准。继续？',
    )
  )
    return
  working.value = true
  emit('busy', true)
  stop = false
  message.value = ''
  preview.value = undefined
  let done = 0
  try {
    let keys = [props.object]
    if (batch) {
      const drafts = batchDrafts(commitID(), n, story, row.value)
      keys = drafts.keys
      if (!(await props.save(drafts.ops))) return
    }
    for (const [i, object] of keys.entries()) {
      if (stop) break
      const item = props.data[object]
      if (!item) throw Error('无法读取当前稿，请重新打开项目。')
      const at = slot(object)
      message.value = '正在写第 ' + (i + 1) + ' 稿，共 ' + n + ' 稿'
      const instruction =
        kind === 'script_polish'
          ? (range ? '仅精修所选文字，返回替换选段。' : '按修改说明精修当前正文。') +
            (item.requirement?.value || '')
          : story || kind === 'script_draft'
            ? (story
                ? '按共用大纲写一份分场故事方案，写明冲突与结局。'
                : at?.story
                  ? '依照已选分场故事方案展开为完整剧本。'
                  : '按大纲写一份独立剧本。') +
              (at ? '第 ' + at.number + ' 稿。' + (item.direction?.value || '采用独立的视角和开场。') : '')
            : '按故事起点试写分场大纲。'
      let text: string
      try {
        text = await propose(kind, object, instruction, range?.text)
      } catch (e) {
        if (stop || !batch) throw e
        continue
      }
      if (stop) break
      const field = story ? 'scenes' : kind === 'script_outline' ? 'outline' : 'prompt'
      if (props.data[object]?.[field]) {
        preview.value = { field, text, range, revision: props.project.revision_id }
        message.value = '试写结果仅供比较，当前稿未变。'
        return
      }
      if (!(await props.save([{ action: 'draft', object, field, value: text }]))) break
      done++
    }
    const remaining = n - done
    message.value =
      (stop ? '已停止。' : '') +
      '已保存 ' +
      done +
      ' 稿' +
      (remaining ? '，' + remaining + ' 稿未完成。选中空稿可单独重试。' : '')
  } catch (e) {
    message.value = e instanceof Error ? e.message : '文字服务暂时不可用。'
  } finally {
    working.value = false
    emit('busy', false)
  }
}
function adopt() {
  const p = preview.value
  if (props.disabled || !p || p.revision !== props.project.revision_id) return
  try {
    const next = p.range ? replaceSelection(row.value.prompt.value, p.range, p.text) : p.text
    emit('edit', p.field, next)
    preview.value = undefined
    message.value = '已放入草稿，核对后保存。'
  } catch {
    message.value = '正文已更新，请重新选段。'
  }
}
</script>
<template>
  <div class="writing">
    <small v-if="!enabled">文字服务未连接，可直接写作。</small>
    <template v-else>
      <div class="actions">
        <button
          v-if="!working && !skill && !position"
          :disabled="disabled"
          class="btn"
          @click="run('script_outline')"
        >
          试写大纲
        </button>
        <button
          v-if="!working"
          data-testid="write-current"
          :disabled="disabled || (!!skill && !selection)"
          class="btn primary"
          @click="
            run(row?.prompt?.value ? 'script_polish' : pendingStory ? 'script_outline' : 'script_draft')
          "
        >
          {{
            row?.prompt?.value
              ? selection
                ? '精修选段'
                : '精修本稿'
              : pendingStory
                ? '重试此稿'
                : position && position.story
                  ? '展开成稿'
                  : position
                    ? '重试此稿'
                    : '开始写正文'
          }}
        </button>
        <template v-if="format === 'batch' && !position && !working && !skill">
          <select aria-label="生成内容" data-testid="batch-unit" v-model="unit">
            <option>完整剧本</option>
            <option>故事方案</option>
          </select>
          <label
            >数量 <input aria-label="试写稿数" v-model.number="count" type="number" min="1" max="20"
          /></label>
          <button
            class="btn"
            data-testid="write-batch"
            :disabled="disabled || !Number.isInteger(count) || count < 1 || count > 20"
            @click="run(unit === '故事方案' ? 'script_outline' : 'script_draft', true)"
          >
            按大纲批量试写
          </button>
        </template>
        <button v-if="working" class="btn" @click="stopWriting">停止后续试写</button>
      </div>
      <p role="status">{{ message }}</p>
      <article v-if="preview">
        <p>原文　{{ preview.range?.text || row?.[preview.field]?.value }}</p>
        <p>建议　{{ preview.text }}</p>
        <button class="btn" :disabled="disabled || preview.revision !== project.revision_id" @click="adopt">
          采用到草稿
        </button>
      </article>
    </template>
  </div>
</template>
<style scoped>
.actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
select {
  width: auto;
}
input {
  width: 65px;
}
p {
  white-space: pre-wrap;
  margin-top: 8px;
}
small {
  color: var(--muted);
}
</style>
