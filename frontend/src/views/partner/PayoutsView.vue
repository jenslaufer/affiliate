<script setup>
import { onMounted } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { useCursorList } from '../../composables/useCursorList.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'

const { t } = useI18n()
const list = useCursorList((cursor) =>
  api.GET('/v1/me/payouts', { params: { query: cursor ? { cursor } : {} } }),
)

const columns = [
  { label: t('payouts.period'), skeleton: 'w-16' },
  { label: t('payouts.number'), skeleton: 'w-24' },
  { label: t('payouts.net'), skeleton: 'w-16' },
  { label: t('payouts.gross'), skeleton: 'w-16' },
  { label: t('payouts.status'), skeleton: 'w-16' },
]

onMounted(list.load)
</script>

<template>
  <PageHeader :title="t('payouts.title')" :context="t('payouts.context')" />
  <LoadError v-if="list.failed.value" class="mb-4" :text="t('payouts.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('payouts.empty')"
  >
    <tr v-for="payout in list.items.value" :key="payout.id" class="border-b border-border">
      <td class="px-4 py-3 whitespace-nowrap">{{ payout.period }}</td>
      <td class="px-4 py-3">
        <RouterLink :to="`/payouts/${payout.id}`" class="underline underline-offset-2 hover:text-muted">
          {{ payout.credit_note_number }}
        </RouterLink>
      </td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="payout.net" /></td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="payout.gross" /></td>
      <td class="px-4 py-3">
        <StatusBadge :tone="payout.paid_at ? 'success' : 'warning'">
          {{ t(payout.paid_at ? 'payouts.paid' : 'payouts.open') }}
        </StatusBadge>
      </td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>
</template>
