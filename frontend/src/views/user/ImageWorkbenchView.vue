<template>
  <AppLayout>
    <div ref="workspace" class="flex min-w-0 scroll-mt-20 flex-col gap-4" :class="{ 'fixed inset-0 z-[70] overflow-auto bg-gray-50 p-4 dark:bg-dark-900': fullscreen }">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <h1 class="text-xl font-semibold">{{ t('imageWorkbench.title') }}</h1>
        <div v-if="limits" class="text-xs text-gray-500 sm:ml-auto" data-testid="workspace-capacity">
          {{ t('imageWorkbench.storage', { used: (limits.used_bytes / 1e6).toFixed(1), reserved: (limits.reserved_bytes / 1e6).toFixed(1), limit: (limits.storage_bytes / 1e6).toFixed(1) }) }}
          <p v-if="overQuota" role="status" class="text-amber-700 dark:text-amber-300">{{ t('imageWorkbench.overQuota') }}</p>
        </div>
        <button type="button" class="btn btn-secondary text-sm" :aria-pressed="fullscreen" @click="fullscreen = !fullscreen">{{ t(fullscreen ? 'imageWorkbench.exitFullscreen' : 'imageWorkbench.fullscreen') }}</button>
      </header>
      <div v-if="failedSections.size" class="flex flex-wrap gap-2" role="alert">
        <button v-for="section in failedSections" :key="section" type="button" class="btn btn-secondary text-sm" :disabled="working || loadingSections.has(section)" :data-testid="`retry-${section}`" @click="loadSection(section)">{{ t(`imageWorkbench.retrySection.${section}`) }}</button>
      </div>
      <form class="space-y-4 rounded-2xl border border-gray-200 bg-white p-4 shadow-sm dark:border-dark-700 dark:bg-dark-900 sm:p-5" @submit.prevent="generate">
        <div class="grid grid-cols-2 items-end gap-3 md:grid-cols-[1fr_0.65fr_1fr_auto]" data-testid="workbench-topbar">
          <label class="min-w-0 text-sm font-medium">{{ t('imageWorkbench.key') }}
            <select v-model="keyID" class="input mt-1 w-full" :disabled="working || loading"><option :value="null">{{ t('imageWorkbench.selectKey') }}</option><option v-for="key in keys" :key="key.id" :value="key.id">{{ key.name }}</option></select>
          </label>
          <label class="min-w-0 text-sm font-medium">{{ t('imageWorkbench.protocol') }}
            <select :value="protocol" class="input mt-1 w-full" :disabled="!keyID || modelsLoading || working" @change="changeProtocol"><option value="images">Images</option><option v-if="nativeGemini" value="gemini">Gemini</option></select>
          </label>
          <label class="min-w-0 text-sm font-medium">{{ t('imageWorkbench.model') }}
            <select v-model="model" class="input mt-1 w-full" :disabled="modelsLoading || working"><option value="">{{ modelsLoading ? t('imageWorkbench.loading') : t('imageWorkbench.selectModel') }}</option><option v-for="id in models" :key="id" :value="id">{{ id }}</option></select>
          </label>
          <button type="button" class="btn btn-secondary min-h-11 text-xs" :disabled="!keyID || modelsLoading || working" @click="loadModels(protocol)">{{ t('imageWorkbench.refreshModels') }}</button>
        </div>
        <div class="grid gap-5 border-t border-gray-100 pt-4 dark:border-dark-700 lg:grid-cols-[minmax(0,1.3fr)_minmax(340px,1fr)]">
          <div class="min-w-0 space-y-3">
            <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-800">
              <button v-for="option in modes" :key="option" type="button" class="rounded-lg px-5 py-2 text-sm font-medium" :class="mode === option ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500'" :aria-pressed="mode === option" :disabled="working" :data-testid="option" @click="mode = option">{{ t(`imageWorkbench.${option}`) }}</button>
            </div>
            <textarea v-model="prompt" data-testid="image-prompt" class="input block w-full resize-y lg:min-h-48" rows="4" maxlength="8000" :aria-label="t('imageWorkbench.prompt')" :placeholder="t(mode === 'img2img' ? 'imageWorkbench.editPrompt' : 'imageWorkbench.promptPlaceholder')" :disabled="working" />
            <section v-show="mode === 'img2img'" tabindex="0" class="rounded-xl border border-dashed border-gray-300 p-3 dark:border-dark-600" @dragover.prevent @drop.prevent="dropFiles" @paste="pasteFiles">
              <div class="flex items-center justify-between gap-2"><span class="text-sm font-medium">{{ t('imageWorkbench.references') }} · {{ references.length }}/5</span><label class="btn btn-ghost cursor-pointer px-2 text-sm" :class="{ 'pointer-events-none opacity-50': working || references.length >= 5 || !canAdd }">{{ t('imageWorkbench.upload') }}<input ref="fileInput" class="sr-only" type="file" accept="image/png,image/jpeg,image/webp" multiple :disabled="mode !== 'img2img' || working || references.length >= 5 || !canAdd" @change="selectFiles" /></label></div>
              <p class="mt-1 text-xs text-gray-500">{{ t('imageWorkbench.referenceHint') }}</p>
              <div v-if="references.length" class="mt-2 grid grid-cols-5 gap-2">
                <div v-for="a in references" :key="a.id" class="relative min-w-0">
                  <WorkbenchImage :id="a.id" :alt="a.filename" compact class="aspect-square rounded-lg" />
                  <button type="button" class="absolute right-0 top-0 rounded bg-black/60 px-1.5 text-white" :aria-label="t('imageWorkbench.removeReference')" :disabled="working" @click="references = references.filter(x => x.id !== a.id)">×</button>
                </div>
              </div>
            </section>
            <section v-if="unusedDrafts.length" class="space-y-2 text-xs">
              <p class="font-medium">{{ t('imageWorkbench.unusedDrafts') }}</p>
              <div v-for="a in unusedDrafts" :key="a.id" class="flex min-w-0 items-center gap-2">
                <span class="min-w-0 flex-1 truncate">{{ a.filename }} · {{ (a.size / 1e6).toFixed(1) }} MB</span>
                <button type="button" class="text-primary-600" :disabled="working || a.deleting || references.length >= 5" @click="addReference(a)">{{ t('imageWorkbench.add') }}</button>
                <button type="button" class="text-red-600" :disabled="working" @click="deleteDraft(a)">{{ t('imageWorkbench.deleteDraft') }}</button>
              </div>
            </section>
          </div>
          <fieldset :disabled="working" class="grid min-w-0 grid-cols-2 content-start gap-3 text-sm">
            <label v-if="protocol === 'images'">{{ t('imageWorkbench.quality') }}
              <select v-model="quality" data-testid="quality" class="input mt-1 w-full"><option v-for="q in ['auto', 'low', 'medium', 'high', 'xhigh', 'max']" :key="q" :value="q">{{ t(`imageWorkbench.${q}`) }}</option></select>
            </label>
            <label :class="{ 'col-span-2': protocol === 'gemini' }">{{ t('imageWorkbench.count') }}<select v-model.number="count" class="input mt-1 w-full"><option v-for="n in 4" :key="n" :value="n">{{ n }}</option></select></label>
            <label>{{ t('imageWorkbench.resolution') }}
              <select v-model="resolution" data-testid="resolution" class="input mt-1 w-full" @change="applyPreset('resolution')"><option v-for="r in resolutions" :key="r" :value="r">{{ r }}</option><option value="auto">{{ t(isCustom ? 'imageWorkbench.custom' : 'imageWorkbench.auto') }}</option></select>
            </label>
            <label>{{ t('imageWorkbench.ratio') }}
              <select v-model="ratio" data-testid="ratio" class="input mt-1 w-full" @change="applyPreset('ratio')"><option v-for="r in availableRatios" :key="r" :value="r">{{ r }}</option><option value="auto">{{ t(isCustom ? 'imageWorkbench.custom' : 'imageWorkbench.auto') }}</option></select>
            </label>
            <template v-if="protocol === 'images'">
              <div class="col-span-2 flex items-center justify-between gap-2">
                <button type="button" class="text-xs text-primary-600" @click="dimensions.restore('auto')">{{ t('imageWorkbench.resetSize') }}</button>
                <label class="flex items-center gap-2 text-xs"><input v-model="align" type="checkbox" data-testid="align" @change="dimensions.snap" />{{ t('imageWorkbench.align') }}</label>
              </div>
              <label>{{ t('imageWorkbench.width') }}<input v-model.number="width" type="number" min="1" max="4096" data-testid="width" :placeholder="t('imageWorkbench.auto')" class="input mt-1 w-full" @input="dimensions.edit" @blur="dimensions.snap" /></label>
              <label>{{ t('imageWorkbench.height') }}<input v-model.number="height" type="number" min="1" max="4096" data-testid="height" :placeholder="t('imageWorkbench.auto')" class="input mt-1 w-full" @input="dimensions.edit" @blur="dimensions.snap" /></label>
              <p v-if="!dimensions.valid.value" class="col-span-2 text-xs text-amber-600">{{ t('imageWorkbench.sizeError') }}</p>
              <p v-else-if="dimensions.billingTier.value" data-testid="billing-tier" class="col-span-2 text-xs leading-relaxed" :class="resolution !== 'auto' && resolution !== dimensions.billingTier.value ? 'font-medium text-amber-700 dark:text-amber-300' : 'text-gray-500'">{{ t('imageWorkbench.estimatedTier', { tier: dimensions.billingTier.value }) }}</p>
            </template>
            <p class="col-span-2 text-xs leading-relaxed text-gray-500">{{ t('imageWorkbench.modelHint') }}</p>
          </fieldset>
        </div>
        <div class="flex flex-col gap-3 border-t border-gray-100 pt-4 dark:border-dark-700 sm:flex-row sm:items-center sm:justify-between">
          <div class="flex-1 text-xs leading-relaxed text-gray-500"><p>{{ t('imageWorkbench.reserveHint', { size: (count * fileLimit / 1e6).toFixed(1) }) }}</p><p>{{ t('imageWorkbench.billingNotice') }}</p></div>
          <button v-if="confirmedID" type="button" class="btn btn-secondary" :disabled="working" @click="loadConfirmedTask">{{ t('imageWorkbench.reloadDetail') }}</button>
          <button v-else-if="uncertainInput" type="button" class="btn btn-secondary" :disabled="working" @click="submit(uncertainInput)">{{ t('imageWorkbench.checkSubmission') }}</button>
          <button type="submit" data-testid="image-generate" class="btn btn-primary w-full px-8 sm:w-auto" :disabled="!canGenerate">{{ working ? t('imageWorkbench.processing') : running ? t('imageWorkbench.running') : t('imageWorkbench.generate') }}</button>
        </div>
      </form>
      <div v-if="error || notice" class="sticky top-2 z-10 rounded-xl bg-white shadow-sm dark:bg-dark-800">
        <p v-if="error" role="alert" class="rounded-lg bg-red-50 px-4 py-3 text-sm text-red-700 dark:bg-red-950/30 dark:text-red-300">{{ error }}</p>
        <p v-if="notice" role="status" class="px-4 py-3 text-sm text-gray-500">{{ notice }}</p>
      </div>
      <section class="min-w-0 space-y-4">
        <h2 class="font-semibold">{{ t('imageWorkbench.results') }}</h2>
        <p v-if="!failedSections.has('jobs') && !jobs.some(j => j.items.length)" class="rounded-xl border border-dashed border-gray-300 py-12 text-center text-sm text-gray-500 dark:border-dark-700">{{ t(loadingSections.has('jobs') ? 'imageWorkbench.loading' : 'imageWorkbench.empty') }}</p>
        <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
          <template v-for="job in jobs" :key="job.id">
            <article v-for="item in job.items" :key="item.position" class="min-w-0 overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-900">
              <div v-if="item.asset_id && deletingAssets.has(item.asset_id)" class="flex aspect-[4/3] items-center justify-center bg-amber-50 p-4 text-center text-sm text-amber-800 dark:bg-amber-950/30 dark:text-amber-200">{{ t('imageWorkbench.deletionPending') }}</div>
              <WorkbenchImage v-else-if="item.asset_id" :id="item.asset_id" class="aspect-[4/3]" :alt="t('imageWorkbench.resultAlt', { n: item.position + 1 })" />
              <div v-else class="flex aspect-[4/3] flex-col items-center justify-center gap-2 bg-gray-50 p-4 text-center text-sm dark:bg-dark-800">
                <template v-if="item.status === 'pending'"><span class="h-6 w-6 animate-spin rounded-full border-2 border-gray-300 border-t-primary-600" />{{ t('imageWorkbench.status.running') }}</template>
                <template v-else><span class="text-red-600 dark:text-red-300">{{ t(`imageWorkbench.status.${item.status}`) }}</span><span class="break-all text-xs">{{ item.error }}</span></template>
              </div>
              <div class="space-y-2 p-3">
                <p class="line-clamp-2 break-words text-sm" :title="job.input.prompt">{{ job.input.prompt }}</p>
                <p class="truncate text-xs text-gray-500">{{ job.input.model }} · {{ new Date(job.created_at).toLocaleString() }} · {{ (item.duration_ms / 1000).toFixed(1) }}s</p>
                <div class="flex flex-wrap gap-x-4 gap-y-2 text-xs font-medium text-primary-600 dark:text-primary-300">
                  <template v-if="item.asset_id && !deletingAssets.has(item.asset_id)">
                    <button type="button" @click="download(job, item.asset_id)">{{ t('imageWorkbench.download') }}</button>
                    <button type="button" :disabled="working || references.length >= 5 || job.deleting" @click="useResult(job, item.asset_id)">{{ t('imageWorkbench.useReference') }}</button>
                  </template>
                  <button type="button" :disabled="working || !!uncertainInput || job.deleting" @click="reuseJob(job)">{{ t('imageWorkbench.reuse') }}</button>
                  <button v-if="item.asset_id && job.status !== 'running' && !job.deleting" type="button" class="text-red-600 dark:text-red-400" :disabled="working || !!uncertainInput" @click="deleteResult(job, item.asset_id)">{{ t(deletingAssets.has(item.asset_id) ? 'imageWorkbench.retryDelete' : 'imageWorkbench.deleteImage') }}</button>
                  <button v-if="job.status === 'running'" type="button" :disabled="working" @click="cancelJob(job)">{{ t('imageWorkbench.cancel') }}</button>
                </div>
              </div>
            </article>
          </template>
        </div>
        <details v-if="finished.length" class="rounded-xl border border-gray-200 p-3 text-sm dark:border-dark-700" :open="finished.some(j => j.deleting)">
          <summary class="cursor-pointer">{{ t('imageWorkbench.cleanup') }}</summary>
          <div v-for="j in finished" :key="j.id" class="mt-3 flex flex-wrap items-center gap-3 text-xs">
            <span class="min-w-0 flex-1 truncate">{{ new Date(j.created_at).toLocaleString() }} · {{ j.input.prompt }}</span>
            <button v-if="!j.items.length" type="button" :disabled="working || !!uncertainInput || j.deleting" @click="reuseJob(j)">{{ t('imageWorkbench.reuse') }}</button>
            <button type="button" class="text-red-600 dark:text-red-400" :disabled="working || loadingMore || !!uncertainInput" @click="deleteJob(j)">{{ t(j.deleting ? 'imageWorkbench.retryDelete' : 'imageWorkbench.delete') }}</button>
          </div>
        </details>
        <button v-if="hasMore" type="button" class="btn btn-secondary w-full" :disabled="loadingMore || working" @click="moreResults">{{ t(loadingMore ? 'imageWorkbench.loading' : 'imageWorkbench.more') }}</button>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import WorkbenchImage from '@/components/image-workbench/WorkbenchImage.vue'
import { provideImageCache } from '@/components/image-workbench/imageCache'
import { ratios, resolutions, useImageSize } from '@/components/image-workbench/useImageSize'
import { useModelSelectionPreference } from '@/composables/useModelSelectionPreference'
import { imageWorkbenchAPI as api, type WorkbenchAsset, type WorkbenchInput, type WorkbenchJob, type WorkbenchLimits, type WorkbenchProtocol } from '@/api/imageWorkbench'

const { t } = useI18n()
const imageCache = provideImageCache(api.download)
const workspace = ref<HTMLElement>()
const fullscreen = ref(false)
const keys = ref<{ id: number; name: string }[]>([]), keyID = ref<number | null>(null)
const protocol = ref<WorkbenchProtocol>('images'), nativeGemini = ref(false), models = ref<string[]>([]), model = ref(''), modelsLoading = ref(false)
const modes = ['txt2img', 'img2img'] as const
const mode = ref<typeof modes[number]>('txt2img')
const prompt = ref(''), count = ref(1), quality = ref('auto')
const dimensions = useImageSize()
const { width, height, align } = dimensions
const geminiRatio = ref('auto'), geminiResolution = ref('auto')
const ratio = computed({ get: () => protocol.value === 'images' ? dimensions.ratio.value : geminiRatio.value, set: value => { (protocol.value === 'images' ? dimensions.ratio : geminiRatio).value = value } })
const resolution = computed({ get: () => protocol.value === 'images' ? dimensions.resolution.value : geminiResolution.value, set: value => { (protocol.value === 'images' ? dimensions.resolution : geminiResolution).value = value } })
const availableRatios = computed(() => protocol.value === 'images' ? ratios : [...ratios, '4:5', '5:4'])
const isCustom = computed(() => protocol.value === 'images' && dimensions.custom.value)
function applyPreset(field: 'ratio' | 'resolution') {
  if (protocol.value === 'images') dimensions.selectPreset(field)
}
const references = ref<WorkbenchAsset[]>([]), drafts = ref<WorkbenchAsset[]>([])
const selected = computed(() => mode.value === 'img2img' ? references.value : [])
const jobs = ref<WorkbenchJob[]>([]), hasMore = ref(false), loadingMore = ref(false)
const deletingAssets = computed(() => new Set(jobs.value.flatMap(j => j.assets.filter(a => a.deleting).map(a => a.id))))
const sections = ['keys', 'limits', 'drafts', 'jobs'] as const
type Section = typeof sections[number]
const failedSections = ref(new Set<Section>()), loadingSections = ref(new Set<Section>())
const loading = computed(() => loadingSections.value.has('keys'))
const limits = ref<WorkbenchLimits | null>(null), error = ref(''), notice = ref(''), working = ref(false)
const uncertainInput = ref<WorkbenchInput | null>(null), confirmedID = ref('')
const fileInput = ref<HTMLInputElement | null>(null)
const fileLimit = 20 * 1024 * 1024
const overQuota = computed(() => !!limits.value && limits.value.used_bytes + limits.value.reserved_bytes > limits.value.storage_bytes)
const canAdd = computed(() => !loadingSections.value.has('drafts') && !!limits.value && limits.value.used_bytes + limits.value.reserved_bytes < limits.value.storage_bytes)
const running = computed(() => jobs.value.find(j => j.status === 'running'))
const finished = computed(() => jobs.value.filter(j => j.status !== 'running'))
const unusedDrafts = computed(() => drafts.value.filter(a => !selected.value.some(r => r.id === a.id)))
const estimatedReservation = computed(() => {
  if (!limits.value || !keyID.value) return Number.MAX_SAFE_INTEGER
  const raw = JSON.stringify(input('00000000-0000-4000-8000-000000000000')).replace(/[<>&\u2028\u2029]/g, char => `\\u${char.charCodeAt(0).toString(16).padStart(4, '0')}`)
  const bytes = new TextEncoder().encode(raw).length
  return bytes > limits.value.request_bytes ? Number.MAX_SAFE_INTEGER : count.value * limits.value.item_reservation_bytes + bytes + selected.value.filter(a => a.draft).length
})
const canGenerate = computed(() => !working.value && !loading.value && !modelsLoading.value && !running.value && !uncertainInput.value && !confirmedID.value && !!keyID.value && models.value.includes(model.value) && !!prompt.value.trim() && (mode.value === 'txt2img' || selected.value.length > 0) && (protocol.value !== 'images' || dimensions.valid.value) && !!limits.value && limits.value.used_bytes + limits.value.reserved_bytes + estimatedReservation.value <= limits.value.storage_bytes)
let disposed = false, page = 1, modelVersion = 0, polling = false, restoring = false
let poll: ReturnType<typeof setInterval> | undefined, modelController: AbortController | undefined

function showError(err: unknown) {
  error.value = err instanceof Error ? err.message : err && typeof err === 'object' && 'message' in err && typeof err.message === 'string' ? err.message : t('imageWorkbench.networkError')
}
const selectionPreference = useModelSelectionPreference('image-workbench', showError)
watch([keyID, model, protocol, modelsLoading], () => {
  if (!loading.value && !modelsLoading.value && !disposed && (!keyID.value || models.value.length)) selectionPreference.save(keyID.value, model.value, protocol.value)
})
async function loadModels(preferred?: WorkbenchProtocol) {
  const version = ++modelVersion
  modelController?.abort(); modelController = new AbortController()
  models.value = []; nativeGemini.value = false
  if (!keyID.value) { model.value = ''; modelsLoading.value = false; return }
  modelsLoading.value = true
  try {
    const data = await api.models(keyID.value, preferred, modelController.signal)
    if (disposed || version !== modelVersion) return
    protocol.value = data.protocol; nativeGemini.value = data.native_gemini_available
    models.value = [...new Set(data.ids)].sort()
    if (!models.value.includes(model.value)) model.value = ''
  } catch (err) { if (!disposed && version === modelVersion && !modelController.signal.aborted) showError(err) }
  finally { if (version === modelVersion) modelsLoading.value = false }
}
watch(keyID, () => { if (!loading.value && !restoring) void loadModels() })
function changeProtocol(event: Event) {
  const value = (event.target as HTMLSelectElement).value
  if (value === 'images' || value === 'gemini') void loadModels(value)
}
async function moreResults() {
  if (loadingMore.value) return
  loadingMore.value = true
  try {
    const items = await api.list(page + 1)
    jobs.value.push(...items.filter(j => !jobs.value.some(old => old.id === j.id)))
    page++
    hasMore.value = items.length === 30
  } catch (err) { showError(err) } finally { loadingMore.value = false }
}
async function uploadFiles(files: File[]) {
  if (working.value || files.length === 0 || !canAdd.value || mode.value !== 'img2img') return
  if (references.value.length + files.length > 5) { error.value = t('imageWorkbench.referenceCount'); return }
  working.value = true; error.value = ''
  try {
    for (const f of files) {
      if (!['image/png', 'image/jpeg', 'image/webp'].includes(f.type) || !f.size || f.size > fileLimit) throw new Error(t('imageWorkbench.fileError'))
      const a = await api.upload(f)
      imageCache.put(a.id, f.slice(0, f.size, a.mime_type))
      drafts.value.push(a); references.value.push(a)
      await refreshLimits()
      if (!limits.value) break
    }
  } catch (err) { showError(err) } finally { working.value = false; if (fileInput.value) fileInput.value.value = '' }
}
function selectFiles(event: Event) { void uploadFiles(Array.from((event.target as HTMLInputElement).files ?? [])) }
function dropFiles(event: DragEvent) { void uploadFiles(Array.from(event.dataTransfer?.files ?? [])) }
function pasteFiles(event: ClipboardEvent) { const files = Array.from(event.clipboardData?.files ?? []); if (files.length) { event.preventDefault(); void uploadFiles(files) } }
async function deleteDraft(a: WorkbenchAsset) {
  if (working.value) return
  working.value = true
  try {
    await api.removeAsset(a.id)
    imageCache.remove(a.id)
    drafts.value = drafts.value.filter(x => x.id !== a.id)
    references.value = references.value.filter(x => x.id !== a.id)
    await refreshLimits()
  } catch (err) { showError(err) } finally { working.value = false }
}
function focusForm() {
  workspace.value?.scrollIntoView?.({ block: 'start' })
  if (fullscreen.value && workspace.value) workspace.value.scrollTop = 0
}
function addReference(a: WorkbenchAsset) {
  mode.value = 'img2img'
  if (!references.value.some(r => r.id === a.id) && references.value.length < 5) references.value.push(a)
  focusForm()
}
function useResult(j: WorkbenchJob, id: string) {
  const asset = j.assets.find(a => a.id === id)
  if (asset) addReference(asset)
}
function input(requestID: string): WorkbenchInput {
  if (!keyID.value) throw new Error(t('imageWorkbench.selectKey'))
  const images = protocol.value === 'images'
  return { request_id: requestID, api_key_id: keyID.value, protocol: protocol.value, model: model.value, prompt: prompt.value.trim(), count: count.value, size: images ? dimensions.size.value : '', quality: images ? quality.value : '', aspect_ratio: images ? '' : ratio.value, image_size: images ? '' : resolution.value, reference_ids: selected.value.map(a => a.id) }
}
function displayTask(task: WorkbenchJob) {
  jobs.value = [task, ...jobs.value.filter(j => j.id !== task.id)]
}
async function loadConfirmedTask() {
  if (!confirmedID.value) return
  working.value = true; error.value = ''
  try {
    const task = await api.get(confirmedID.value)
    if (disposed) return
    displayTask(task)
    confirmedID.value = ''
    await refreshLimits()
  } catch (err) { if (!disposed) showError(err) } finally { working.value = false }
}
async function submit(incoming: WorkbenchInput) {
  if (working.value || confirmedID.value) return
  const checking = !!uncertainInput.value
  working.value = true; error.value = ''; notice.value = ''; uncertainInput.value = incoming
  try {
    const result = await api.submit(incoming)
    if (disposed) return
    uncertainInput.value = null
    for (const a of references.value) if (incoming.reference_ids.includes(a.id)) a.draft = false
    drafts.value = drafts.value.filter(a => !incoming.reference_ids.includes(a.id))
    if (result.existing) {
      // 幂等命中已确认任务存在，后续只允许重读详情。
      confirmedID.value = result.job.id
      return await loadConfirmedTask()
    }
    displayTask(result.job)
    await refreshLimits()
  } catch (err) {
    const status = err && typeof err === 'object' && 'status' in err ? err.status : undefined
    if (typeof status === 'number' && status >= 400 && status < 500 && !(checking && [408, 429].includes(status))) uncertainInput.value = null
    if (!disposed) showError(err)
  } finally { working.value = false }
}
function generate() {
  if (canGenerate.value) void submit(input(crypto.randomUUID()))
}
async function cancelJob(job: WorkbenchJob) {
  working.value = true
  try { await api.cancel(job.id); notice.value = t('imageWorkbench.cancelling') }
  catch (err) { showError(err) } finally { working.value = false }
}
// 删除响应丢失或旧版本没有回收清单时，任务列表可能尚未加载到共享素材的另一页。
async function checkRemovedImage(id: string) {
  if (jobs.value.some(job => job.input.reference_ids.includes(id) || job.items.some(item => item.asset_id === id))) return
  try {
    const asset = await api.assetInfo(id)
    if (asset.deleting) forgetImages([id])
  } catch (err) {
    if (err && typeof err === 'object' && 'status' in err && err.status === 404) forgetImages([id])
    else showError(err)
  }
}
function forgetImages(ids: string[]) {
  for (const id of ids) imageCache.remove(id)
  references.value = references.value.filter(a => !ids.includes(a.id))
}
async function deleteResult(j: WorkbenchJob, id: string) {
  if (!window.confirm(t('imageWorkbench.deleteImageConfirm'))) return
  working.value = true; notice.value = ''; error.value = ''
  try {
    try {
      const { retained } = await api.removeResult(j.id, id)
      j.items = j.items.filter(item => item.asset_id !== id)
      j.assets = j.assets.filter(a => a.id !== id)
      if (retained) notice.value = t('imageWorkbench.retained')
      else forgetImages([id])
    } catch (err) {
      showError(err)
      // 删除意图可能已经落库，即使响应丢失也先核对结果。
      const latest = await api.get(j.id)
      jobs.value = jobs.value.map(old => old.id === j.id ? latest : old)
      const asset = latest.assets.find(a => a.id === id)
      if (asset && !asset.deleting) return
      if (!asset) error.value = ''
      if (asset?.deleting) forgetImages([id])
      else await checkRemovedImage(id)
    }
    await refreshLimits()
  } catch (readError) { showError(readError) } finally { working.value = false }
}
async function deleteJob(j: WorkbenchJob) {
  if (!window.confirm(t('imageWorkbench.deleteConfirm'))) return
  working.value = true; error.value = ''
  try {
    const removed = await api.remove(j.id)
    jobs.value = jobs.value.filter(old => old.id !== j.id)
    if (hasMore.value) page = Math.floor(jobs.value.length / 30)
    if (removed) forgetImages(removed)
    else {
      const ids = new Set([...j.input.reference_ids, ...j.assets.map(a => a.id)])
      for (const id of ids) await checkRemovedImage(id)
    }
    await refreshLimits()
  } catch (err) { showError(err) } finally { working.value = false }
}
async function reuseJob(j: WorkbenchJob) {
  working.value = true; restoring = true; error.value = ''
  try {
    const detail = await api.get(j.id)
    const previous = detail.input
    prompt.value = previous.prompt; count.value = previous.count
    dimensions.restore(previous.size); quality.value = previous.quality || 'auto'
    geminiRatio.value = previous.aspect_ratio || 'auto'; geminiResolution.value = previous.image_size || 'auto'
    mode.value = previous.reference_ids.length ? 'img2img' : 'txt2img'
    references.value = previous.reference_ids.map(id => detail.assets.find(a => a.id === id)).filter((a): a is WorkbenchAsset => !!a)
    keyID.value = j.api_key_id && keys.value.some(k => k.id === j.api_key_id) ? j.api_key_id : null
    await nextTick()
    model.value = previous.model
    await loadModels(previous.protocol)
    focusForm()
  } catch (err) { showError(err) } finally { working.value = false; restoring = false }
}
async function download(job: WorkbenchJob, id: string) {
  try {
    const asset = job.assets.find(a => a.id === id), blob = await imageCache.get(id)
    if (imageCache.closed.value) return
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a'); link.href = url; link.download = asset?.filename ?? 'image.png'; link.click(); setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (err) { showError(err) }
}
async function pollJobs() {
  const current = running.value
  if (polling || disposed || working.value || !current) return
  polling = true
  try {
    const latest = await api.get(current.id)
    if (!disposed && running.value === current) {
      jobs.value = jobs.value.map(j => j.id === latest.id ? latest : j)
      if (latest.status !== 'running') notice.value = ''
      await refreshLimits()
    }
  } catch (err) { if (!disposed) showError(err) } finally { polling = false }
}
// 初始化、轮询和用户操作可能同时刷新配额，只接受最新请求的结果。
let limitsVersion = 0
async function refreshLimits() {
  const version = ++limitsVersion
  loadingSections.value.add('limits')
  try {
    const usage = await api.limits()
    if (disposed || version !== limitsVersion) return
    limits.value = usage
    failedSections.value.delete('limits')
  } catch {
    if (disposed || version !== limitsVersion) return
    limits.value = null
    failedSections.value.add('limits')
  } finally {
    if (version === limitsVersion) loadingSections.value.delete('limits')
  }
}
async function loadSection(section: Section) {
  if (loadingSections.value.has(section)) return
  if (section === 'limits') return refreshLimits()
  loadingSections.value.add(section)
  try {
    if (section === 'keys') {
      keys.value = await api.keys()
      if (disposed) return
      const saved = selectionPreference.load()
      if (saved && keys.value.some(k => k.id === saved.keyID)) {
        keyID.value = saved.keyID; model.value = saved.model
        await nextTick()
        await loadModels(saved.protocol)
      }
    } else if (section === 'drafts') {
      drafts.value = await api.drafts()
    } else {
      const history = await api.list()
      if (disposed) return
      jobs.value.push(...history.filter(j => !jobs.value.some(old => old.id === j.id)))
      hasMore.value = history.length === 30
      await pollJobs()
    }
    failedSections.value.delete(section)
  } catch {
    failedSections.value.add(section)
  } finally { loadingSections.value.delete(section) }
}
onMounted(() => {
  poll = setInterval(() => { void pollJobs() }, 3000)
  for (const section of sections) void loadSection(section)
})
onBeforeUnmount(() => { disposed = true; modelController?.abort(); if (poll) clearInterval(poll) })
</script>
