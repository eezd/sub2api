<template>
  <section class="min-w-0 space-y-3 rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-900" :aria-label="t('imageWorkbench.canvas.title')">
    <header class="flex flex-wrap items-center gap-2">
      <h2 class="font-semibold">{{ t('imageWorkbench.canvas.title') }}</h2>
      <select :value="activeID" class="input max-w-48" data-testid="canvas-select" :aria-label="t('imageWorkbench.canvas.projects')" :disabled="busy" @change="selectCanvas">
        <option value="">{{ t('imageWorkbench.canvas.unsaved') }}</option><option v-for="item in canvases" :key="item.id" :value="item.id">{{ item.name }}</option>
      </select>
      <input v-model="name" class="input max-w-48" maxlength="100" :aria-label="t('imageWorkbench.canvas.name')" :disabled="busy" @input="dirty = true" />
      <button type="button" class="btn btn-secondary" data-testid="canvas-new" :disabled="busy || !canAdd" @click="newCanvas">{{ t('imageWorkbench.canvas.new') }}</button>
      <button type="button" class="btn btn-secondary" data-testid="canvas-more" :disabled="busy || loadingCanvases || !hasMore" @click="loadCanvases(true)">{{ t('imageWorkbench.more') }}</button>
      <button type="button" class="btn btn-primary" data-testid="canvas-save" :disabled="busy || !dirty || !name.trim() || (!activeID && !canAdd)" @click="save">{{ t('imageWorkbench.canvas.save') }}</button>
      <button type="button" class="btn btn-secondary" data-testid="canvas-delete" :disabled="busy || !activeID" @click="remove">{{ t('imageWorkbench.canvas.delete') }}</button>
      <label class="btn btn-secondary cursor-pointer">{{ t('imageWorkbench.canvas.import') }}<input type="file" class="sr-only" data-testid="canvas-import" accept="application/zip,.zip" :disabled="busy || !canAdd" @change="importProject" /></label>
      <span v-if="dirty" class="text-xs text-amber-600">{{ t('imageWorkbench.canvas.dirty') }}</span>
    </header>
    <p class="text-xs text-gray-500">{{ t('imageWorkbench.canvas.importHint') }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
    <div ref="host" :inert="busy" class="h-[65dvh] min-h-96 w-full overflow-hidden rounded-lg" data-testid="canvas-host" />
    <button v-if="!bridge" type="button" class="btn btn-secondary" :disabled="busy" @click="connect">{{ t('imageWorkbench.canvas.reload') }}</button>
  </section>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { onBeforeRouteLeave } from 'vue-router'
import { imageWorkbenchAPI as api, type CanvasNode, type WorkbenchCanvas } from '@/api/imageWorkbench'

const props = defineProps<{ canAdd: boolean }>()
const emit = defineEmits<{ reference: [id: string]; changed: [] }>()
const { t, locale } = useI18n()
const host = ref<HTMLElement | null>(null)
const bridge = shallowRef<ReturnType<typeof import('@canvas')['mount']> | null>(null)
const canvases = ref<WorkbenchCanvas[]>([]), activeID = ref(''), name = ref(''), nodes = ref<CanvasNode[]>([])
const dirty = ref(false), busy = ref(false), error = ref(''), loadingCanvases = ref(false), hasMore = ref(false)
let canvasPage=1, loadSequence=0
function cloneNodes(value: CanvasNode[]): CanvasNode[] { return JSON.parse(JSON.stringify(value)) }
let revision = 0, disposed = false, connecting = false
function showError(err: unknown) {
  error.value = err && typeof err === 'object' && 'message' in err && typeof err.message === 'string' ? err.message : t('imageWorkbench.networkError')
}
function canDiscard() { return !dirty.value || window.confirm(t('imageWorkbench.canvas.discard')) }
function apply(canvas?: WorkbenchCanvas) {
 activeID.value = canvas?.id ?? ''; revision = canvas?.revision ?? 0
 name.value = canvas?.name ?? t('imageWorkbench.canvas.untitled')
 nodes.value = cloneNodes(canvas?.nodes ?? []); dirty.value = false
  bridge.value?.setNodes(cloneNodes(nodes.value))
}
async function selectCanvas(event: Event) {
 const select=event.target as HTMLSelectElement,id=select.value
 if(busy.value||!canDiscard()){select.value=activeID.value;return}
 if(!id){apply();return}
 busy.value=true
 try {const canvas=await api.canvas(id);apply(canvas)} catch(err){showError(err);select.value=activeID.value} finally{busy.value=false}
}
function newCanvas() { if (props.canAdd && canDiscard()) { apply(); dirty.value = true } }
async function connect() {
  if (connecting || disposed || !host.value) return
  connecting = true
  try {
    const module = await import('@canvas')
    if (disposed || !host.value) return
    bridge.value?.destroy()
    bridge.value = module.mount(host.value, {
      nodes: cloneNodes(nodes.value), locale: locale.value, load: api.download,
      onChange: incoming => { nodes.value = cloneNodes(incoming); dirty.value = true },
      onReference: id => emit('reference', id)
    })
  } catch (err) { if (!disposed) showError(err) } finally { connecting = false }
}
async function save() {
  if (busy.value || !name.value.trim() || (!activeID.value && !props.canAdd)) return
  if (name.value.trim().length > 100 || nodes.value.length > 500) { error.value = t('imageWorkbench.canvas.invalid'); return }
  busy.value = true; error.value = ''
  const snapshot = { id: activeID.value, revision, name: name.value.trim(), nodes: cloneNodes(nodes.value) }
  try {
    const saved = snapshot.id ? await api.saveCanvas(snapshot) : await api.createCanvas({ name: snapshot.name, nodes: snapshot.nodes })
    if (disposed) return
    canvases.value = [...canvases.value.filter(c => c.id !== saved.id), saved]
    // Keep edits made in React while the save request was in flight.
    activeID.value = saved.id; revision = saved.revision
    dirty.value = name.value.trim() !== snapshot.name || JSON.stringify(nodes.value) !== JSON.stringify(snapshot.nodes)
    emit('changed')
  } catch (err) { if (!disposed) showError(err) } finally { busy.value = false }
}
async function remove() {
  if (!activeID.value || busy.value || !window.confirm(t('imageWorkbench.canvas.deleteConfirm'))) return
  busy.value = true; error.value = ''
  try { await api.deleteCanvas(activeID.value, revision); canvases.value = canvases.value.filter(c => c.id !== activeID.value); apply(); emit('changed') }
  catch (err) { showError(err) } finally { busy.value = false }
}
async function importProject(event: Event) {
  const input = event.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file || busy.value || !props.canAdd || !canDiscard()) return
  busy.value = true; error.value = ''
  try {
    const { parseProject } = await import('@canvas')
    const project = await parseProject(file)
    if (!project.name.trim() || project.name.length > 100 || project.nodes.length > 500 || project.nodes.some(n => n.asset_id !== undefined)) throw new Error(t('imageWorkbench.canvas.invalid'))
    const saved = await api.createCanvas(project)
    if (disposed) return
    canvases.value.push(saved); apply(saved); emit('changed')
  } catch (err) { if (!disposed) showError(err) } finally { busy.value = false }
}
function addAsset(id: string) {
  if (busy.value || !props.canAdd) return
  if (nodes.value.length >= 500) { error.value = t('imageWorkbench.canvas.invalid'); return }
  const offset = nodes.value.length * 24
  nodes.value.push({ x: offset, y: offset, width: 320, height: 320, asset_id: id })
  bridge.value?.setNodes(cloneNodes(nodes.value)); dirty.value = true
}
async function loadCanvases(more=false) {
 if(loadingCanvases.value)return
 loadingCanvases.value=true; const seq=++loadSequence
 if(!more)busy.value=true
 try {const items=await api.canvases(more?canvasPage+1:1);if(disposed||seq!==loadSequence)return
 if(more){canvases.value=[...canvases.value,...items];canvasPage++}else{canvases.value=items;canvasPage=1}
 hasMore.value=items.length===30
 if(!more&&!activeID.value&&!dirty.value&&items.length){busy.value=true;try{apply(await api.canvas(items[0].id))}finally{busy.value=false}}
 }catch(err){if(!disposed)showError(err)}finally{loadingCanvases.value=false;if(!more)busy.value=false}
}
function beforeUnload(event: BeforeUnloadEvent) { if (dirty.value) { event.preventDefault(); event.returnValue = '' } }
onBeforeRouteLeave(() => !busy.value && canDiscard())
watch(locale, () => { void connect() })
onMounted(async () => { window.addEventListener('beforeunload', beforeUnload); apply(); await loadCanvases(); await connect() })
onBeforeUnmount(() => { disposed = true; bridge.value?.destroy(); window.removeEventListener('beforeunload', beforeUnload) })
defineExpose({ addAsset })
</script>
