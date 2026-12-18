<script setup>
// One partner: status actions, tax, rate overrides and promotion codes.
import { computed, onMounted, reactive, ref } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage, problemCode } from '../../api/errors.js'
import { useConfirm } from '../../composables/useConfirm.js'
import { useToastStore } from '../../stores/toast.js'
import { formatDate } from '../../utils/date.js'
import { formatMoney, parseMajor } from '../../utils/money.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import PartnerStatusBadge from '../../components/PartnerStatusBadge.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import DetailPageState from '../../components/DetailPageState.vue'
import BaseModal from '../../components/BaseModal.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'
import BaseSelect from '../../components/BaseSelect.vue'
import BaseToggle from '../../components/BaseToggle.vue'

const SUSPEND_MODES = ['new_only', 'all']
const { t, te, locale } = useI18n()
const route = useRoute()
const toast = useToastStore()
const { confirm } = useConfirm()
const pathId = { params: { path: { id: route.params.id } } }

const partner = ref(null)
const products = ref([])
const state = ref('loading') // loading | ready | notFound | error

async function load() {
  state.value = 'loading'
  const [found, all] = await Promise.all([api.GET('/v1/admin/partners/{id}', pathId), api.GET('/v1/admin/products')])
  if (found.error) state.value = problemCode(found.error) === 'not_found' ? 'notFound' : 'error'
  else if (all.error) state.value = 'error'
  else {
    partner.value = found.data
    products.value = all.data
    fillTax()
    state.value = 'ready'
  }
}
onMounted(load)

const productName = (id) => products.value.find((p) => p.id === id)?.name ?? id
const saved = () => toast.add('success', t('admin.partner.saved'))

// ---- status actions
const busy = ref(false)
const actionError = ref('')
const suspendOpen = ref(false)
const suspendMode = ref('')

/** POSTs a status change; true when it worked. */
async function transition(path, body) {
  busy.value = true
  actionError.value = ''
  try {
    const { data, error } = await api.POST(path, { ...pathId, ...(body && { body }) })
    if (error) {
      actionError.value = errorMessage(error, t, te)
      return false
    }
    partner.value = data
    return true
  } finally {
    busy.value = false
  }
}

const approve = () => transition('/v1/admin/partners/{id}/approve')
const reactivate = () => transition('/v1/admin/partners/{id}/reactivate')

async function reject() {
  const ok = await confirm({
    title: t('admin.partner.rejectTitle'),
    description: t('admin.partner.rejectText'),
    confirmLabel: t('admin.partner.reject'),
  })
  if (ok) await transition('/v1/admin/partners/{id}/reject')
}

function openSuspend() {
  suspendMode.value = '' // the mode is chosen anew every time
  actionError.value = ''
  suspendOpen.value = true
}

async function suspend() {
  if (await transition('/v1/admin/partners/{id}/suspend', { mode: suspendMode.value })) suspendOpen.value = false
}

// ---- tax
const tax = reactive({ percent: '', note: '', error: '', busy: false })

function fillTax() {
  const bp = partner.value.vat_rate_bp
  tax.percent = bp == null ? '' : String(bp / 100)
  tax.note = partner.value.tax_note ?? ''
}

async function saveTax() {
  const text = tax.percent.trim().replace(',', '.')
  const percent = text === '' ? NaN : Number(text)
  if (!(percent >= 0 && percent <= 100)) {
    tax.error = t('admin.partner.tax.invalid')
    return
  }
  tax.error = ''
  tax.busy = true
  try {
    const body = { vat_rate_bp: Math.round(percent * 100), ...(tax.note.trim() && { tax_note: tax.note.trim() }) }
    const { data, error } = await api.PUT('/v1/admin/partners/{id}/tax', { ...pathId, body })
    if (error) tax.error = errorMessage(error, t, te)
    else {
      partner.value = data
      saved()
    }
  } finally {
    tax.busy = false
  }
}

// ---- rate overrides
const rate = reactive({ product: '', kind: 'percent', value: '', currency: '', cap: '', recurring: true, errors: {}, form: '', busy: false })
const removing = ref('')
const rateValueLabel = computed(() => t(rate.kind === 'percent' ? 'admin.partner.rates.bp' : 'admin.partner.rates.amount'))

function rateBody() {
  const errors = {}
  const body = { kind: rate.kind, recurring: rate.recurring }
  if (!rate.product) errors.product = t('admin.partner.rates.productRequired')
  if (rate.kind === 'percent') {
    const bp = /^\d+$/.test(rate.value.trim()) ? Number(rate.value) : NaN
    if (bp >= 0 && bp <= 10000) body.value_bp = bp
    else errors.value = t('admin.partner.rates.invalidBp')
  } else {
    const currency = rate.currency.trim().toLowerCase()
    if (!/^[a-z]{3}$/.test(currency)) errors.currency = t('admin.partner.rates.invalidCurrency')
    const amount = errors.currency ? null : parseMajor(rate.value, currency)
    if (amount == null) errors.value = t('admin.partner.rates.invalidAmount')
    else if (!errors.currency) body.value_amount = { amount, currency }
  }
  const cap = rate.cap.trim()
  if (cap) {
    if (/^\d+$/.test(cap) && Number(cap) >= 1) body.cap_months = Number(cap)
    else errors.cap = t('admin.partner.rates.invalidCap')
  }
  return { errors, body }
}

async function saveRate() {
  const { errors, body } = rateBody()
  rate.errors = errors
  rate.form = ''
  if (Object.keys(errors).length) return
  rate.busy = true
  try {
    const { data, error } = await api.PUT('/v1/admin/partners/{id}/rates/{productId}', {
      params: { path: { id: route.params.id, productId: rate.product } },
      body,
    })
    if (error) rate.form = errorMessage(error, t, te)
    else {
      partner.value = data
      saved()
    }
  } finally {
    rate.busy = false
  }
}

async function removeRate(override) {
  if (removing.value || !(await confirm({ title: t('admin.partner.rates.removeTitle'), description: t('admin.partner.rates.removeText'), confirmLabel: t('admin.partner.rates.remove') }))) return
  removing.value = override.product_id
  try {
    const { data, error } = await api.DELETE('/v1/admin/partners/{id}/rates/{productId}', {
      params: { path: { id: route.params.id, productId: override.product_id } },
    })
    if (error) toast.add('error', errorMessage(error, t, te))
    else partner.value = data
  } finally {
    removing.value = ''
  }
}

const percent = computed(() => new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 2 }))
const rateText = (r) => (r.kind === 'percent' ? percent.value.format(r.value_bp / 10000) : formatMoney(r.value_amount, locale.value))

// ---- promotion codes
const code = reactive({ product: '', text: '', errors: {}, form: '', busy: false })

async function createCode() {
  code.errors = {}
  code.form = ''
  if (!code.product) code.errors.product = t('admin.partner.rates.productRequired')
  if (!code.text.trim()) code.errors.text = t('admin.partner.codes.codeRequired')
  if (Object.keys(code.errors).length) return
  code.busy = true
  try {
    const { data, error } = await api.POST('/v1/admin/partners/{id}/codes', {
      ...pathId,
      body: { product_id: code.product, code: code.text.trim() },
    })
    if (error) code.form = errorMessage(error, t, te)
    else {
      partner.value = { ...partner.value, codes: [...partner.value.codes, data] }
      code.text = ''
      saved()
    }
  } finally {
    code.busy = false
  }
}

const rateColumns = [
  { label: t('admin.partner.rates.product') },
  { label: t('admin.partner.rates.rate') },
  { label: t('admin.partner.rates.recurring') },
  { label: t('admin.partner.rates.cap') },
  { label: '' },
]
const codeColumns = [
  { label: t('admin.partner.codes.code') },
  { label: t('admin.partner.rates.product') },
  { label: t('admin.partner.codes.active') },
]
const sectionTitle = 'text-lg font-semibold tracking-tight'
</script>

<template>
  <DetailPageState
    :state="state"
    :not-found-title="t('admin.partner.notFound')"
    :not-found-text="t('admin.partner.notFoundText')"
    back-to="/admin/partners"
    :back-label="t('common.back')"
    :error-text="t('admin.partner.loadFailed')"
    @retry="load"
  />
  <template v-if="state === 'ready'">
    <PageHeader :title="partner.email" :context="t('admin.partner.context')">
      <template #actions>
        <RouterLink to="/admin/partners" class="inline-flex min-h-10 items-center px-2 text-sm underline underline-offset-2">{{ t('common.back') }}</RouterLink>
        <template v-if="partner.status === 'applied'">
          <BaseButton :disabled="busy" @click="approve">{{ t('admin.partner.approve') }}</BaseButton>
          <BaseButton variant="secondary" :disabled="busy" @click="reject">{{ t('admin.partner.reject') }}</BaseButton>
        </template>
        <BaseButton v-else-if="partner.status === 'active'" variant="secondary" :disabled="busy" @click="openSuspend">{{ t('admin.partner.suspend') }}</BaseButton>
        <BaseButton v-else-if="partner.status === 'suspended'" :disabled="busy" @click="reactivate">{{ t('admin.partner.reactivate') }}</BaseButton>
      </template>
    </PageHeader>

    <p v-if="actionError && !suspendOpen" role="alert" class="mb-6 text-sm text-danger">{{ actionError }}</p>

    <dl class="mb-12 grid max-w-2xl grid-cols-[auto_1fr] gap-x-8 gap-y-2 border-t border-text pt-4 text-sm">
      <dt class="text-muted">{{ t('admin.partners.status') }}</dt>
      <dd><PartnerStatusBadge :status="partner.status" /></dd>
      <template v-if="partner.suspend_mode">
        <dt class="text-muted">{{ t('admin.partner.suspendMode') }}</dt>
        <dd>{{ t(`suspendMode.${partner.suspend_mode}`) }}</dd>
      </template>
      <dt class="text-muted">{{ t('admin.partners.ref') }}</dt>
      <dd class="font-mono">{{ partner.ref }}</dd>
      <dt class="text-muted">{{ t('admin.partner.terms') }}</dt>
      <dd>{{ partner.terms_version }}</dd>
      <dt class="text-muted">{{ t('admin.partners.created') }}</dt>
      <dd>{{ formatDate(partner.created_at, locale) }}</dd>
      <dt class="text-muted">{{ t('admin.partner.payoutDetails') }}</dt>
      <dd data-testid="payout-details">
        <template v-if="partner.payout_details">
          {{ partner.payout_details.account_holder }}<br />
          <span class="font-mono">{{ partner.payout_details.iban }}</span>
          <span v-if="partner.payout_details.bic" class="font-mono"> {{ partner.payout_details.bic }}</span>
        </template>
        <template v-else>{{ t(partner.has_payout_details ? 'admin.partner.stored' : 'admin.partner.missing') }}</template>
      </dd>
      <dt class="text-muted">{{ t('admin.partner.billingDetails') }}</dt>
      <dd data-testid="billing-details">
        <template v-if="partner.billing_details">
          {{ partner.billing_details.legal_name }}<br />
          {{ partner.billing_details.address_line1 }}<template v-if="partner.billing_details.address_line2">, {{ partner.billing_details.address_line2 }}</template><br />
          {{ partner.billing_details.postal_code }} {{ partner.billing_details.city }}, {{ partner.billing_details.country }}
          <template v-if="partner.billing_details.vat_id"><br />{{ t('payout.vatId') }} {{ partner.billing_details.vat_id }}</template>
          <template v-if="partner.billing_details.tax_number"><br />{{ t('payout.taxNumber') }} {{ partner.billing_details.tax_number }}</template>
          <template v-if="partner.billing_details.small_business"><br />{{ t('settings.billing.smallBusiness') }}</template>
        </template>
        <template v-else>{{ t(partner.has_billing_details ? 'admin.partner.stored' : 'admin.partner.missing') }}</template>
      </dd>
    </dl>

    <section class="mb-12 max-w-xl">
      <form data-form="tax" class="grid gap-5" novalidate @submit.prevent="saveTax">
        <h2 :class="sectionTitle">{{ t('admin.partner.tax.title') }}</h2>
        <BaseInput v-model="tax.percent" :label="t('admin.partner.tax.rate')" :error="tax.error" required />
        <BaseInput v-model="tax.note" :label="t('admin.partner.tax.note')" :hint="t('admin.partner.tax.noteHint')" />
        <div><BaseButton type="submit" :loading="tax.busy">{{ t('common.save') }}</BaseButton></div>
      </form>
    </section>

    <section class="mb-12 grid gap-5">
      <h2 :class="sectionTitle">{{ t('admin.partner.rates.title') }}</h2>
      <p class="max-w-2xl text-sm text-muted">{{ t('admin.partner.rates.hint') }}</p>
      <AdminTable :columns="rateColumns" :empty="partner.rates.length === 0" :empty-text="t('admin.partner.rates.empty')">
        <tr v-for="r in partner.rates" :key="r.product_id" class="border-b border-border">
          <td class="px-4 py-3">{{ productName(r.product_id) }}</td>
          <td class="px-4 py-3 tabular-nums">{{ rateText(r) }}</td>
          <td class="px-4 py-3">{{ t(r.recurring ? 'common.yes' : 'common.no') }}</td>
          <td class="px-4 py-3 tabular-nums">{{ r.cap_months ?? '' }}</td>
          <td class="px-4 py-3 text-right">
            <BaseButton size="sm" variant="secondary" :disabled="!!removing" :loading="removing === r.product_id" @click="removeRate(r)">
              {{ t('admin.partner.rates.remove') }}
            </BaseButton>
          </td>
        </tr>
      </AdminTable>
      <form data-form="rate" class="grid max-w-xl gap-5" novalidate @submit.prevent="saveRate">
        <BaseSelect v-model="rate.product" :label="t('admin.partner.rates.product')" :error="rate.errors.product" required>
          <option value="" disabled>{{ t('admin.partner.rates.chooseProduct') }}</option>
          <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
        </BaseSelect>
        <BaseSelect v-model="rate.kind" :label="t('admin.partner.rates.kind')">
          <option value="percent">{{ t('admin.partner.rates.percent') }}</option>
          <option value="fixed">{{ t('admin.partner.rates.fixed') }}</option>
        </BaseSelect>
        <BaseInput
          v-model="rate.value"
          :label="rateValueLabel"
          :hint="rate.kind === 'percent' ? t('admin.partner.rates.bpHint') : undefined"
          :error="rate.errors.value"
          mono
          required
        />
        <BaseInput v-if="rate.kind === 'fixed'" v-model="rate.currency" :label="t('admin.partner.rates.currency')" :error="rate.errors.currency" mono required />
        <BaseInput v-model="rate.cap" :label="t('admin.partner.rates.cap')" :hint="t('admin.partner.rates.capHint')" :error="rate.errors.cap" mono />
        <BaseToggle v-model="rate.recurring" :label="t('admin.partner.rates.recurring')" />
        <p v-if="rate.form" role="alert" class="text-sm text-danger">{{ rate.form }}</p>
        <div><BaseButton type="submit" :loading="rate.busy">{{ t('admin.partner.rates.set') }}</BaseButton></div>
      </form>
    </section>

    <section class="grid gap-5">
      <h2 :class="sectionTitle">{{ t('admin.partner.codes.title') }}</h2>
      <AdminTable :columns="codeColumns" :empty="partner.codes.length === 0" :empty-text="t('admin.partner.codes.empty')">
        <tr v-for="c in partner.codes" :key="c.id" class="border-b border-border">
          <td class="px-4 py-3 font-mono">{{ c.code }}</td>
          <td class="px-4 py-3">{{ productName(c.product_id) }}</td>
          <td class="px-4 py-3">
            <StatusBadge :tone="c.active ? 'success' : 'neutral'">{{ t(c.active ? 'admin.partner.codes.on' : 'admin.partner.codes.off') }}</StatusBadge>
          </td>
        </tr>
      </AdminTable>
      <form data-form="code" class="grid max-w-xl gap-5" novalidate @submit.prevent="createCode">
        <BaseSelect v-model="code.product" :label="t('admin.partner.rates.product')" :error="code.errors.product" required>
          <option value="" disabled>{{ t('admin.partner.rates.chooseProduct') }}</option>
          <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
        </BaseSelect>
        <BaseInput v-model="code.text" :label="t('admin.partner.codes.code')" :hint="t('admin.partner.codes.hint')" :error="code.errors.text" mono required />
        <p v-if="code.form" role="alert" class="text-sm text-danger">{{ code.form }}</p>
        <div><BaseButton type="submit" :loading="code.busy">{{ t('admin.partner.codes.create') }}</BaseButton></div>
      </form>
    </section>

    <BaseModal v-model:show="suspendOpen" :title="t('admin.partner.suspendTitle')">
      <form class="grid gap-5" @submit.prevent="suspend">
        <fieldset class="grid gap-3">
          <legend class="mb-2 text-sm font-medium">{{ t('admin.partner.suspendChoose') }}</legend>
          <label v-for="mode in SUSPEND_MODES" :key="mode" class="flex cursor-pointer items-start gap-3 text-sm">
            <input v-model="suspendMode" type="radio" name="suspend-mode" :value="mode" class="mt-1" />
            <span class="grid gap-0.5">
              <span class="font-medium">{{ t(`suspendMode.${mode}`) }}</span>
              <span class="text-muted">{{ t(`suspendModeHint.${mode}`) }}</span>
            </span>
          </label>
        </fieldset>
        <p v-if="actionError" role="alert" class="text-sm text-danger">{{ actionError }}</p>
        <div class="flex flex-wrap justify-end gap-2">
          <BaseButton variant="secondary" :disabled="busy" @click="suspendOpen = false">{{ t('common.cancel') }}</BaseButton>
          <BaseButton type="submit" variant="danger" :disabled="!suspendMode" :loading="busy">{{ t('admin.partner.suspend') }}</BaseButton>
        </div>
      </form>
    </BaseModal>
  </template>
</template>
