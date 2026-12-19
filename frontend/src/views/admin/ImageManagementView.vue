<template>
  <AppLayout>
    <div class="space-y-5">
      <header>
        <div class="flex items-center gap-2">
          <h1 class="text-2xl font-semibold">{{ t('imageWorkbench.adminTitle') }}</h1>
          <NewFeatureBadge :notice-id="NEW_FEATURE_NOTICES.imageManagement" :user-id="auth.user?.id" />
        </div>
        <p class="mt-2 text-sm text-gray-500">{{ t('imageWorkbench.adminHint') }}</p>
      </header>
      <form class="flex flex-wrap items-center gap-3" @submit.prevent="search">
        <select v-model="kind" class="input w-auto" :aria-label="t('imageWorkbench.allImages')" :disabled="loading" @change="search">
          <option value="">{{ t('imageWorkbench.allImages') }}</option>
          <option value="generated">{{ t('imageWorkbench.generated') }}</option>
          <option value="reference">{{ t('imageWorkbench.reference') }}</option>
        </select>
        <input v-model.number="userID" type="number" min="1" step="1" class="input w-40" :placeholder="t('imageWorkbench.userID')" :aria-label="t('imageWorkbench.userID')" :disabled="loading" />
        <button class="btn btn-primary" :disabled="loading">{{ t('imageWorkbench.search') }}</button>
      </form>
      <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-300">{{ error }}</p>
      <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
        <article v-for="image in images" :key="image.id" class="min-w-0 overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-900">
          <WorkbenchImage :id="image.id" :alt="image.filename" class="aspect-[4/3]" />
          <div class="space-y-2 p-3 text-xs text-gray-500">
            <p class="truncate text-sm font-medium text-gray-900 dark:text-gray-100" :title="image.email">#{{ image.user_id }} · {{ image.email }}</p>
            <div class="flex flex-wrap items-center gap-2">
              <span v-if="image.generated" class="rounded bg-primary-50 px-2 py-1 text-primary-700 dark:bg-primary-900 dark:text-primary-200">{{ t('imageWorkbench.generated') }}</span>
              <span v-if="image.reference" class="rounded bg-gray-100 px-2 py-1 dark:bg-dark-800">{{ t('imageWorkbench.reference') }}</span>
              <span v-if="image.draft">{{ t('imageWorkbench.draft') }}</span>
              <span class="ml-auto">{{ image.width }} × {{ image.height }}</span>
            </div>
            <p>{{ new Date(image.created_at).toLocaleString() }} · {{ (image.size / 1e6).toFixed(2) }} MB</p>
          </div>
        </article>
      </div>
      <p v-if="loading" role="status" class="py-6 text-center text-sm text-gray-500">{{ t('imageWorkbench.loading') }}</p>
      <p v-else-if="!images.length && !error" class="py-6 text-center text-gray-500">{{ t('imageWorkbench.noImages') }}</p>
      <button v-if="cursor" class="btn btn-secondary w-full" :disabled="loading" @click="load">{{ t('imageWorkbench.more') }}</button>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { imageWorkbenchAPI as api, type AdminImage } from '@/api/imageWorkbench'
import AppLayout from '@/components/layout/AppLayout.vue'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import WorkbenchImage from '@/components/image-workbench/WorkbenchImage.vue'
import { provideImageCache } from '@/components/image-workbench/imageCache'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import { useAuthStore } from '@/stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
provideImageCache(api.adminDownload)
const images = ref<AdminImage[]>([]), kind = ref(''), userID = ref<number | ''>('')
const loading = ref(false), cursor = ref<string>(), error = ref('')
let owner: number | undefined
function search() {
  owner = userID.value || undefined
  images.value = []
  cursor.value = undefined
  void load()
}
async function load() {
  loading.value = true
  error.value = ''
  try {
    const items = await api.adminImages(cursor.value, kind.value, owner)
    images.value.push(...items)
    // 直接使用服务端时间字符串，避免 Date 截断微秒。
    const last = items[items.length - 1]
    cursor.value = items.length === 30 ? `${last.created_at},${last.id}` : undefined
  } catch {
    error.value = t('imageWorkbench.networkError')
  } finally {
    loading.value = false
  }
}
onMounted(search)
</script>
