<script setup>
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { isoDay, shiftDay } from '../../utils/date.js'
import PageHeader from '../../components/PageHeader.vue'
import StatRow from '../../components/StatRow.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import LoadError from '../../components/LoadError.vue'
import BaseInput from '../../components/BaseInput.vue'

const STATUSES = ['pending', 'payable', 'in_payout', 'paid', 'blocked']
const { t } = useI18n()

// Last 30 days up to and including today.
const today = isoDay(new Date())
const from = ref(shiftDay(today, -30))
const to = ref(today)

const stats = ref(null)
const loading = ref(true)
const failed = ref(false)

const columns = [
  { label: t('dashboard.currency'), skeleton: 'w-12' },
  ...STATUSES.map((s) => ({ label: t(`entryStatus.${s}`), skeleton: 'w-20' })),
]

// Only the latest request may write: an older one can resolve last.
let latest = 0

async function load() {
  const request = ++latest
  loading.value = true
  failed.value = false
  // The API's `to` is exclusive; the chosen last day counts.
  const { data, error } = await api.GET('/v1/me/stats', {
    params: { query: { from: `${from.value}T00:00:00Z`, to: `${shiftDay(to.value, 1)}T00:00:00Z` } },
  })
  if (request !== latest) return
  loading.value = false
  if (error) failed.value = true
  else stats.value = data
}

onMounted(load)
watch([from, to], () => from.value && to.value && load())
</script>

<template>
  <PageHeader :title="t('dashboard.title')" :context="t('dashboard.context')" />

  <div class="mb-8 flex flex-wrap gap-4">
    <BaseInput v-model="from" type="date" :label="t('dashboard.from')" />
    <BaseInput v-model="to" type="date" :label="t('dashboard.to')" />
  </div>

  <LoadError v-if="failed" :text="t('dashboard.loadFailed')" @retry="load" />
  <template v-else>
    <StatRow
      class="mb-10"
      :items="[
        { label: t('dashboard.clicks'), value: stats?.clicks ?? 0 },
        { label: t('dashboard.customers'), value: stats?.customers ?? 0 },
      ]"
    />
    <h2 class="mb-3 text-lg font-semibold tracking-tight">{{ t('dashboard.commission') }}</h2>
    <AdminTable
      :columns="columns"
      :loading="loading && !stats"
      :empty="!!stats && stats.commission.length === 0"
      :empty-text="t('dashboard.empty')"
    >
      <tr v-for="row in stats?.commission" :key="row.currency" class="border-b border-border">
        <td class="px-4 py-3 font-medium">{{ row.currency.toUpperCase() }}</td>
        <td v-for="status in STATUSES" :key="status" class="px-4 py-3 text-right">
          <MoneyCell :money="{ amount: row[status], currency: row.currency }" />
        </td>
      </tr>
    </AdminTable>
  </template>
</template>
