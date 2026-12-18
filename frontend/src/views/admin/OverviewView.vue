<script setup>
// What needs the admin now (queues) and the commission totals per product.
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import LoadError from '../../components/LoadError.vue'

const STATUSES = ['pending', 'payable', 'in_payout', 'paid', 'blocked']
const { t } = useI18n()

const overview = ref(null)
const failed = ref(false)

const productColumns = [
  { label: t('admin.overview.product'), skeleton: 'w-24' },
  { label: t('dashboard.currency'), skeleton: 'w-12' },
  ...STATUSES.map((s) => ({ label: t(`entryStatus.${s}`), skeleton: 'w-20' })),
]
const balanceColumns = [
  { label: t('admin.overview.partner'), skeleton: 'w-24' },
  { label: t('admin.overview.balance'), skeleton: 'w-20' },
]

async function load() {
  failed.value = false
  const { data, error } = await api.GET('/v1/admin/overview')
  if (error) failed.value = true
  else overview.value = data
}
onMounted(load)

const queues = (o) => [
  { key: 'applications', to: '/admin/partners?status=applied', count: o.pending_applications },
  { key: 'misses', to: '/admin/misses', count: o.attribution_misses },
  { key: 'blocked', to: '/admin/referrals?blocked=true', count: o.blocked_referrals },
]
</script>

<template>
  <PageHeader :title="t('admin.overview.title')" :context="t('admin.overview.context')" />
  <LoadError v-if="failed" :text="t('admin.overview.loadFailed')" @retry="load" />
  <p v-else-if="!overview" role="status" class="border-t border-text py-6 text-muted">{{ t('common.loading') }}</p>
  <template v-else>
    <h2 class="mb-3 text-lg font-semibold tracking-tight">{{ t('admin.overview.queues') }}</h2>
    <ul class="mb-10 flex flex-wrap gap-4">
      <li v-for="queue in queues(overview)" :key="queue.key">
        <RouterLink
          :to="queue.to"
          class="flex min-h-11 items-baseline gap-3 rounded-(--radius) border border-border-strong bg-surface px-4 py-3 hover:bg-surface-subtle focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link"
        >
          <span class="text-2xl font-semibold tabular-nums">{{ queue.count }}</span>
          <span class="text-sm">{{ t(`admin.overview.queue.${queue.key}`) }}</span>
        </RouterLink>
      </li>
    </ul>

    <h2 class="mb-3 text-lg font-semibold tracking-tight">{{ t('admin.overview.products') }}</h2>
    <AdminTable class="mb-10" :columns="productColumns" :empty="overview.products.length === 0" :empty-text="t('admin.overview.noProducts')">
      <template v-for="entry in overview.products" :key="entry.product.id">
        <tr v-for="row in entry.totals" :key="row.currency" class="border-b border-border">
          <td class="px-4 py-3 font-medium">{{ entry.product.name }}</td>
          <td class="px-4 py-3">{{ row.currency.toUpperCase() }}</td>
          <td v-for="status in STATUSES" :key="status" class="px-4 py-3 text-right">
            <MoneyCell :money="{ amount: row[status], currency: row.currency }" />
          </td>
        </tr>
      </template>
    </AdminTable>

    <template v-if="overview.negative_balances.length">
      <h2 class="mb-3 text-lg font-semibold tracking-tight">{{ t('admin.overview.negative') }}</h2>
      <AdminTable :columns="balanceColumns">
        <tr v-for="row in overview.negative_balances" :key="row.partner_id" class="border-b border-border">
          <td class="px-4 py-3">
            <RouterLink :to="`/admin/partners/${row.partner_id}`" class="underline underline-offset-2">{{ row.ref }}</RouterLink>
          </td>
          <td class="px-4 py-3 text-right"><MoneyCell :money="row.balance" /></td>
        </tr>
      </AdminTable>
    </template>
  </template>
</template>
