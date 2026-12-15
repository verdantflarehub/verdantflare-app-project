<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import type { ProjectReader } from '../../platform/project-reader'
import { accessStatus } from '../../platform/client'
import ProjectMedia from '../ProjectMedia.vue'

const props = defineProps<{reader:ProjectReader; candidate:string; originals:string[]}>()
const emit = defineEmits<{denied:[]}>()
const comparing = ref(false)
const index = ref(0)
const divider = ref(50)
const pair = ref<{original:string; candidate:string}>()
const failed = ref(false)
const source = computed(() => props.originals[index.value])
let sequence = 0
function close() {
  ++sequence
  pair.value = undefined
  comparing.value = false
  failed.value = false
  index.value = 0
}
async function compare(i:number) {
  if (!props.originals[i]) return
  const current = ++sequence
  comparing.value = true
  index.value = i
  pair.value = undefined
  divider.value = 50
  failed.value = false
  // Either image can report revocation after the other has already failed.
  async function read(file:string) {
    try { return await props.reader.media(file,'image') }
    catch (error) {
      if (current === sequence && accessStatus(error)) {
        close()
        emit('denied')
      }
      throw error
    }
  }
  try {
    const [original,candidate] = await Promise.all([read(source.value),read(props.candidate)])
    if (current !== sequence) return
    if (!original.startsWith('blob:') || !candidate.startsWith('blob:')) throw Error()
    pair.value = { original,candidate }
  } catch {
    if (current === sequence) failed.value = true
  }
}
watch(() => JSON.stringify([props.candidate,props.originals]), close)
onBeforeUnmount(close)
</script>

<template>
  <div class="compare-tools">
    <button v-if="!comparing" class="btn" type="button" data-testid="compare-original" @click="compare(0)">对照原图</button>
    <template v-else>
      <label v-if="originals.length > 1">原图
        <select data-testid="compare-source" :value="index" @change="compare(Number(($event.target as HTMLSelectElement).value))">
          <option v-for="(file,i) in originals" :key="file" :value="i">输入图 {{i+1}}</option>
        </select>
      </label>
      <button class="btn" type="button" data-testid="exit-compare" @click="close">退出对照</button>
    </template>
  </div>
  <ProjectMedia v-if="!comparing" :reader="reader" :file-id="candidate" kind="image" label="当前镜头待审作品" contain @denied="emit('denied')"/>
  <div v-else-if="failed" role="alert" class="compare-tools">
    暂时无法对照，请重试或退出查看待审作品。
    <button class="btn" type="button" data-testid="retry-compare" @click="compare(index)">重试</button>
  </div>
  <div v-else-if="pair" :key="source" class="comparison" :style="{'--divider':divider+'%'}">
    <img :src="pair.original" :alt="'输入图 '+(index+1)" @error="failed=true" draggable="false">
    <img class="candidate" :src="pair.candidate" alt="待审作品" @error="failed=true" draggable="false">
    <span class="before">输入图 {{index+1}}</span><span class="after">待审作品</span>
    <div class="split" aria-hidden="true"></div>
    <input v-model.number="divider" type="range" min="0" max="100" step="1"
      aria-label="原图与待审作品分界" :aria-valuetext="'左侧原图 '+divider+'%，右侧待审作品 '+(100-divider)+'%'">
  </div>
  <p v-else role="status">正在读取本次制作的原图和待审作品…</p>
</template>

<style scoped>
.compare-tools{display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;margin-block:10px}
select{margin-left:8px;padding:6px 10px;border-radius:8px;color:var(--ink);background:var(--panel);border:1px solid var(--line)}
.comparison{position:relative;isolation:isolate;overflow:hidden;border-radius:12px;background:#121416;min-height:180px}
img{display:block;object-fit:contain;width:100%;height:clamp(240px,50vh,620px);background:#121416}
.candidate,.comparison input{position:absolute;inset:0}
.candidate{clip-path:inset(0 0 0 var(--divider))}
.comparison input{width:100%;height:100%;margin:0;opacity:0;cursor:ew-resize;direction:ltr}
.comparison:focus-within{outline:2px solid var(--accent);outline-offset:3px}
.before,.after{position:absolute;top:12px;padding:5px 10px;background:#101114cc;color:white;border-radius:7px;font-size:12px}
.before{left:12px}.after{right:12px}
.split{position:absolute;inset:0 auto 0 var(--divider);width:2px;background:#fff;box-shadow:0 0 4px #0006}
.split::after{content:"↔";position:absolute;top:50%;transform:translate(-50%,-50%);display:grid;place-items:center;width:32px;height:32px;background:#fff;color:#141719;border-radius:50%}
</style>
