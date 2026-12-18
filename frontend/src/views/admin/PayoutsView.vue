<script setup>
// Credit notes of one period (`?period=YYYY-MM`): bank-transfer CSV per issuer, mark paid per payout.
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { selected, programQuery } from '../../stores/programFilter.js'
import { errorMessage, problemCode } from '../../api/errors.js'
import { useBusy } from '../../composables/useBusy.js'
import { useConfirm } from '../../composables/useConfirm.js'
import { useCursorList } from '../../composables/useCursorList.js'
import { useToastStore } from '../../stores/toast.js'
import { previousMonth } from '../../utils/date.js'
import { downloadBlob } from '../../utils/download.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const { confirm } = useConfirm()
const { busy, run: exclusive } = useBusy()

const period = computed(() => route.query.period || previousMonth())
const validPeriod = computed(() => /^\d{4}-(0[1-9]|1[0-2])$/.test(period.value))
const list = useCursorList((cursor) =>
  api.GET('/v1/admin/payouts', { params: { query: { period: period.value, ...programQuery.value, ...(cursor && { cursor }) } } }),
)

const issuers = ref([])
const issuersFailed = ref(false)
async function loadIssuers() {
  const { data, error } = await api.GET('/v1/admin/issuers')
  issuersFailed.value = !!error
  if (!error) issuers.value = data
}

function reload() {
  list.reset()
  if (validPeriod.value) list.load()
}
onMounted(() => {
  loadIssuers()
  reload()
})
watch([period, selected], reload)

const setPeriod = (value) => router.replace({ query: value ? { period: value } : {} })

const slug = (text) => text.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')

function downloadCsv(issuer) {
  return exclusive(async () => {
    const { data, error } = await api.GET('/v1/admin/payouts.csv', {
      params: { query: { period: period.value, issuer: issuer.id, ...programQuery.value } },
      parseAs: 'blob',
    })
    if (error) toast.add('error', errorMessage(error, t, te))
    else downloadBlob(data, `gutschriften-${slug(issuer.legal_name) || issuer.id}-${period.value}.csv`)
  })
}

function markPaid(payout) {
  return exclusive(async () => {
    const ok = await confirm({
      title: t('admin.payouts.markTitle'),
      description: t('admin.payouts.markText'),
      confirmLabel: t('admin.payouts.markPaid'),
      variant: 'primary',
    })
    if (!ok) return
    const { data, error } = await api.POST('/v1/admin/payouts/{id}/paid', { params: { path: { id: payout.id } } })
    if (error) {
      toast.add('error', errorMessage(error, t, te))
      if (problemCode(error) === 'already_paid') reload() // someone else marked it; show the current state
      return
    }
    list.items.value = list.items.value.map((p) => (p.id === payout.id ? data : p))
    toast.add('success', t('admin.payouts.marked'))
  })
}

const columns = [
  { label: t('admin.payouts.number'), skeleton: 'w-24' },
  { label: t('admin.payouts.partner'), skeleton: 'w-32' },
  { label: t('admin.payouts.net'), skeleton: 'w-16' },
  { label: t('admin.payouts.gross'), skeleton: 'w-16' },
  { label: t('admin.payouts.status'), skeleton: 'w-16' },
  { label: '' },
]
const newLink =
  'inline-flex min-h-10 items-center justify-center rounded-(--radius) border border-transparent bg-primary px-4 text-sm font-semibold text-on-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link'
</script>

<template>
  <PageHeader :title="t('admin.payouts.title')" :context="t('admin.payouts.context')">
    <template #actions>
      <RouterLink to="/admin/payout-run" :class="newLink">{{ t('admin.payouts.newRun') }}</RouterLink>
    </template>
  </PageHeader>

  <div class="mb-8 max-w-xs">
    <BaseInput :model-value="period" type="month" :label="t('admin.payouts.period')" :error="validPeriod ? '' : t('admin.payoutRun.invalidPeriod')" mono @update:model-value="setPeriod" />
  </div>

  <section class="mb-10" :aria-label="t('admin.payouts.csvTitle')">
    <LoadError v-if="issuersFailed" :text="t('admin.payouts.issuersFailed')" @retry="loadIssuers" />
    <div class="flex flex-wrap gap-2">
      <BaseButton v-for="issuer in issuers" :key="issuer.id" variant="secondary" :disabled="busy || !validPeriod" @click="downloadCsv(issuer)">
        {{ t('admin.payouts.csv', { issuer: issuer.legal_name }) }}
      </BaseButton>
    </div>
  </section>

  <LoadError v-if="list.failed.value" class="mb-4" :text="t('admin.payouts.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('admin.payouts.empty')"
  >
    <tr v-for="payout in list.items.value" :key="payout.id" class="border-b border-border">
      <td class="px-4 py-3 font-mono">{{ payout.credit_note_number }}</td>
      <td class="px-4 py-3">{{ payout.partner_billing.legal_name }}</td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="payout.net" /></td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="payout.gross" /></td>
      <td class="px-4 py-3">
        <StatusBadge :tone="payout.paid_at ? 'success' : 'warning'">{{ t(payout.paid_at ? 'admin.payouts.paid' : 'admin.payouts.open') }}</StatusBadge>
      </td>
      <td class="px-4 py-3 text-right">
        <BaseButton v-if="!payout.paid_at" size="sm" variant="secondary" :disabled="busy" @click="markPaid(payout)">{{ t('admin.payouts.markPaid') }}</BaseButton>
      </td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>
</template>
