<script setup>
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { useCursorList } from '../../composables/useCursorList.js'
import { formatDate } from '../../utils/date.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import StatusChip from '../../components/StatusChip.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'

const { t, locale } = useI18n()
const list = useCursorList((cursor) =>
  api.GET('/v1/me/ledger', { params: { query: cursor ? { cursor } : {} } }),
)

const columns = [
  { label: t('ledger.earned'), skeleton: 'w-20' },
  { label: t('ledger.kind'), skeleton: 'w-20' },
  { label: t('ledger.amount'), skeleton: 'w-16' },
  { label: t('ledger.status'), skeleton: 'w-16' },
  { label: t('ledger.holdUntil'), skeleton: 'w-20' },
  { label: t('ledger.note'), skeleton: 'w-24' },
]

onMounted(list.load)
</script>

<template>
  <PageHeader :title="t('ledger.title')" :context="t('ledger.context')" />
  <LoadError v-if="list.failed.value" class="mb-4" :text="t('ledger.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('ledger.empty')"
  >
    <tr v-for="entry in list.items.value" :key="entry.id" class="border-b border-border">
      <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(entry.earned_at, locale) }}</td>
      <td class="px-4 py-3">{{ t(`ledgerKind.${entry.kind}`) }}</td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="entry.amount" /></td>
      <td class="px-4 py-3"><StatusChip :status="entry.status" /></td>
      <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(entry.hold_until, locale) }}</td>
      <td class="px-4 py-3 text-muted">{{ entry.note }}</td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>
</template>
