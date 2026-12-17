<template>
  <AppLayout>
    <div v-if="auth.isAdmin" class="space-y-4">
      <header class="flex flex-wrap items-center gap-3"><h1 class="text-xl font-semibold">{{ t('imageWorkbench.admin.title') }}</h1><NewFeatureBadge :notice-id="NEW_FEATURE_NOTICES.canvasQuotas" :user-id="auth.user?.id" /></header>
      <p class="text-sm text-gray-500">{{ t('imageWorkbench.admin.hint') }}</p>
      <p v-if="error" role="alert" class="text-red-600">{{ error }}</p>
      <form class="flex gap-2" @submit.prevent="searchUsers"><input v-model="search" class="input" data-testid="quota-search" :aria-label="t('imageWorkbench.admin.search')" /><button class="btn btn-secondary" :disabled="loading">{{ t('imageWorkbench.admin.search') }}</button></form>
      <div class="overflow-x-auto"><table class="w-full text-left text-sm"><thead><tr><th>{{ t('imageWorkbench.admin.user') }}</th><th>{{ t('imageWorkbench.admin.usage') }}</th><th>{{ t('imageWorkbench.admin.limit') }}</th><th>{{ t('imageWorkbench.admin.actions') }}</th></tr></thead>
        <tbody><tr v-for="item in items" :key="item.user_id" class="border-t border-gray-200 dark:border-dark-700" :data-testid="`quota-row-${item.user_id}`">
          <td class="p-2">{{ item.email }}<span class="ml-2 text-gray-500">#{{ item.user_id }}</span></td><td class="p-2">{{ bytes(item.used_bytes) }} + {{ bytes(item.reserved_bytes) }}<p v-if="item.used_bytes + item.reserved_bytes > item.storage_bytes" class="text-amber-700">{{ t('imageWorkbench.canvas.overQuota') }}</p></td>
          <td class="p-2"><input v-model.number="edits[item.user_id]" type="number" min="0" max="1099511627776" step="1" class="input w-48" :aria-label="`${t('imageWorkbench.admin.limit')} ${item.email}`" :disabled="loading" /><p v-if="edits[item.user_id] < item.used_bytes + item.reserved_bytes" class="text-xs text-amber-700">{{ t('imageWorkbench.admin.lowerWarning') }}</p></td>
          <td class="p-2"><button class="btn btn-primary" :disabled="loading || !valid(edits[item.user_id])" @click="save(item)">{{ t('imageWorkbench.canvas.save') }}</button></td>
        </tr></tbody>
      </table></div>
      <p v-if="!loading && !items.length">{{ t('imageWorkbench.admin.empty') }}</p>
      <nav class="flex items-center gap-3" :aria-label="t('imageWorkbench.admin.pages')"><button class="btn btn-secondary" :disabled="loading || page === 1" @click="load(page - 1)">{{ t('imageWorkbench.admin.previous') }}</button><span>{{ page }} / {{ Math.max(1, Math.ceil(total / 20)) }}</span><button class="btn btn-secondary" :disabled="loading || page * 20 >= total" @click="load(page + 1)">{{ t('imageWorkbench.admin.next') }}</button></nav>
    </div>
    <p v-else role="alert">{{ t('imageWorkbench.admin.forbidden') }}</p>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import { useAuthStore } from '@/stores/auth'
import { canvasQuotasAPI as api, type CanvasQuota } from '@/api/imageWorkbench'
const auth = useAuthStore(), { t } = useI18n()
const items = ref<CanvasQuota[]>([]), edits = ref<Record<number, number>>({}), total = ref(0), page = ref(1), search = ref(''), loading = ref(false), error = ref('')
let appliedSearch = ''
function bytes(value: number) { return `${(value / 1048576).toFixed(2)} MiB` }
function valid(value: number) { return Number.isSafeInteger(value) && value >= 0 && value <= 1099511627776 }
function showError(err: unknown) { error.value = err instanceof Error ? err.message : t('imageWorkbench.networkError') }
async function load(next = 1) {
  if (!auth.isAdmin || loading.value) return
  loading.value = true; error.value = ''
  try { const result = await api.list(next, appliedSearch); items.value = result.items; total.value = result.total; page.value = next; edits.value = Object.fromEntries(result.items.map(item => [item.user_id, item.storage_bytes])) }
  catch (err) { showError(err) } finally { loading.value = false }
}
function searchUsers() { if (loading.value) return; appliedSearch = search.value.trim(); void load(1) }
async function save(item: CanvasQuota) {
  const value = edits.value[item.user_id]
  if (!auth.isAdmin || loading.value || !valid(value)) return
  if (value < item.used_bytes + item.reserved_bytes && !window.confirm(t('imageWorkbench.admin.lowerWarning'))) return
  loading.value = true; error.value = ''
  try { await api.update(item.user_id, value); item.storage_bytes = value }
  catch (err) { showError(err) } finally { loading.value = false }
}
onMounted(() => { void load() })
</script>
