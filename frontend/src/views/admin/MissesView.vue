<script setup>
// Payments with an attribution signal that no partner could be bound to.
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { useCursorList } from '../../composables/useCursorList.js'
import { formatDate } from '../../utils/date.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'

const { t, locale } = useI18n()
const list = useCursorList((cursor) =>
  api.GET('/v1/admin/attribution-misses', { params: { query: cursor ? { cursor } : {} } }),
)

const columns = [
  { label: t('admin.misses.date'), skeleton: 'w-20' },
  { label: t('admin.misses.invoice'), skeleton: 'w-24' },
  { label: t('admin.misses.reason'), skeleton: 'w-32' },
  { label: t('admin.misses.amount'), skeleton: 'w-16' },
]

onMounted(list.load)
</script>

<template>
  <PageHeader :title="t('admin.misses.title')" :context="t('admin.misses.context')" />
  <LoadError v-if="list.failed.value" class="mb-4" :text="t('admin.misses.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('admin.misses.empty')"
  >
    <tr v-for="miss in list.items.value" :key="miss.id" class="border-b border-border">
      <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(miss.created_at, locale) }}</td>
      <td class="px-4 py-3 font-mono">{{ miss.invoice_id }}</td>
      <td class="px-4 py-3">{{ t(`missReason.${miss.reason}`) }}</td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="miss.amount" /></td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>
</template>
