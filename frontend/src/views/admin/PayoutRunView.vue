<script setup>
// Payout run of one period: preview first, then create the run from the current state.
import { computed, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage } from '../../api/errors.js'
import { useBusy } from '../../composables/useBusy.js'
import { useToastStore } from '../../stores/toast.js'
import { previousMonth } from '../../utils/date.js'
import { programs, selected, ensurePrograms } from '../../stores/programFilter.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'
import BaseSelect from '../../components/BaseSelect.vue'

const { t, te } = useI18n()
const toast = useToastStore()
const period = ref(previousMonth())
const validPeriod = computed(() => /^\d{4}-(0[1-9]|1[0-2])$/.test(period.value))
const result = ref(null) // { dryRun, program, data } of the latest run
const error = ref('')
const { busy, run: exclusive } = useBusy()

// A run is always for one program. Default to the switcher's program, else the first.
const program = ref('')
onMounted(async () => {
  await ensurePrograms().catch(() => {})
  program.value = selected.value || programs.value[0]?.slug || ''
})
const canRun = computed(() => validPeriod.value && !!program.value)

function submit(dryRun) {
  return exclusive(async () => {
    error.value = ''
    const prog = program.value
    const { data, error: problem } = await api.POST('/v1/admin/payout-runs', { body: { period: period.value, program: prog, dry_run: dryRun } })
    if (problem) {
      error.value = errorMessage(problem, t, te)
      return
    }
    result.value = { dryRun, program: prog, data }
    if (!dryRun) toast.add('success', t('admin.payoutRun.done'))
  })
}

// Only the result of the period and program in the form counts; changing either hides a stale one,
// so a run is never created for a program nobody previewed.
const shown = computed(() =>
  result.value?.data.period === period.value && result.value.program === program.value ? result.value : null,
)
const canCreate = computed(() => shown.value?.dryRun === true)

const createdColumns = [
  { label: t('admin.payoutRun.number'), skeleton: 'w-24' },
  { label: t('admin.payoutRun.partner'), skeleton: 'w-32' },
  { label: t('admin.payoutRun.gross'), skeleton: 'w-16' },
]
const skippedColumns = [
  { label: t('admin.payoutRun.partner'), skeleton: 'w-32' },
  { label: t('admin.payoutRun.amount'), skeleton: 'w-16' },
  { label: t('admin.payoutRun.reason'), skeleton: 'w-40' },
]
</script>

<template>
  <PageHeader :title="t('admin.payoutRun.title')" :context="t('admin.payoutRun.context')" />
  <form class="mb-10 flex flex-wrap items-end gap-3" novalidate @submit.prevent="canRun && submit(true)">
    <div v-if="programs.length > 1" class="w-56">
      <BaseSelect v-model="program" :label="t('admin.payoutRun.program')">
        <option v-for="p in programs" :key="p.id" :value="p.slug">{{ p.name }}</option>
      </BaseSelect>
    </div>
    <div class="w-48">
      <BaseInput v-model="period" type="month" :label="t('admin.payoutRun.period')" :error="validPeriod ? '' : t('admin.payoutRun.invalidPeriod')" mono />
    </div>
    <BaseButton variant="secondary" :loading="busy" :disabled="busy || !canRun" @click="submit(true)">{{ t('admin.payoutRun.preview') }}</BaseButton>
    <BaseButton v-if="canCreate" :loading="busy" :disabled="busy" @click="submit(false)">{{ t('admin.payoutRun.create') }}</BaseButton>
  </form>
  <p v-if="error" role="alert" class="mb-6 text-sm text-danger">{{ error }}</p>

  <template v-if="shown">
    <p v-if="shown.dryRun" class="mb-6 text-muted">{{ t('admin.payoutRun.previewNote') }}</p>
    <RouterLink v-else :to="`/admin/payouts?period=${shown.data.period}`" class="mb-6 inline-block underline underline-offset-2">
      {{ t('admin.payoutRun.toPayouts', { period: shown.data.period }) }}
    </RouterLink>

    <h2 class="mb-3 text-lg font-semibold tracking-tight">{{ t('admin.payoutRun.createdTitle') }}</h2>
    <AdminTable class="mb-10" :columns="createdColumns" :empty="shown.data.created.length === 0" :empty-text="t('admin.payoutRun.noCreated')">
      <tr v-for="p in shown.data.created" :key="`${p.partner_id}-${p.issuer_id}-${p.gross.currency}`" class="border-b border-border">
        <td class="px-4 py-3 font-mono">{{ p.credit_note_number }}</td>
        <td class="px-4 py-3">{{ p.partner_billing.legal_name }}</td>
        <td class="px-4 py-3 text-right"><MoneyCell :money="p.gross" /></td>
      </tr>
    </AdminTable>

    <h2 class="mb-3 text-lg font-semibold tracking-tight">{{ t('admin.payoutRun.skippedTitle') }}</h2>
    <AdminTable :columns="skippedColumns" :empty="shown.data.skipped.length === 0" :empty-text="t('admin.payoutRun.noSkipped')">
      <tr v-for="s in shown.data.skipped" :key="`${s.partner_id}-${s.issuer_id}-${s.currency}`" class="border-b border-border">
        <td class="px-4 py-3 font-mono">{{ s.partner_id }}</td>
        <td class="px-4 py-3 text-right"><MoneyCell :money="s.amount" /></td>
        <td class="px-4 py-3">{{ te(`skipReason.${s.reason}`) ? t(`skipReason.${s.reason}`) : s.reason }}</td>
      </tr>
    </AdminTable>
  </template>
</template>
