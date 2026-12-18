<script setup>
// Bank and billing details. The API only accepts them (PUT) and reports whether they
// are stored (`has_*_details`), so the forms start empty and a save replaces what is stored.
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage, problemCode } from '../../api/errors.js'
import { useToastStore } from '../../stores/toast.js'
import { useMeStore } from '../../stores/me.js'
import PageHeader from '../../components/PageHeader.vue'
import BaseInput from '../../components/BaseInput.vue'
import BaseToggle from '../../components/BaseToggle.vue'
import BaseButton from '../../components/BaseButton.vue'

const PAYOUT_FIELD_OF_CODE = { invalid_account_holder: 'account_holder', invalid_iban: 'iban', invalid_bic: 'bic' }

const { t, te } = useI18n()
const toast = useToastStore()
const meStore = useMeStore()

// Both are needed for a payout; the API reports whether they are stored.
const detailsMissing = computed(
  () => !meStore.me?.partner?.has_payout_details || !meStore.me?.partner?.has_billing_details,
)

const payout = reactive({ account_holder: '', iban: '', bic: '' })
const payoutErrors = reactive({ account_holder: '', iban: '', bic: '' })
const payoutFormError = ref('')
const payoutBusy = ref(false)

const billing = reactive({
  legal_name: '', address_line1: '', address_line2: '', postal_code: '', city: '',
  country: '', vat_id: '', tax_number: '', small_business: false,
})
const billingError = ref('')
const billingBusy = ref(false)

/** Optional fields the user left empty are not sent. */
const withoutEmpty = (values) => Object.fromEntries(Object.entries(values).filter(([, v]) => v !== ''))

async function savePayout() {
  Object.assign(payoutErrors, { account_holder: '', iban: '', bic: '' })
  payoutFormError.value = ''
  payoutBusy.value = true
  try {
    const { error } = await api.PUT('/v1/me/payout-details', { body: withoutEmpty(payout) })
    if (error) {
      const field = PAYOUT_FIELD_OF_CODE[problemCode(error)]
      if (field) payoutErrors[field] = errorMessage(error, t, te)
      else payoutFormError.value = errorMessage(error, t, te)
      return
    }
    toast.add('success', t('settings.saved'))
    await meStore.load().catch(() => {}) // the save worked; a stale banner is the worst case
  } finally {
    payoutBusy.value = false
  }
}

async function saveBilling() {
  billingError.value = ''
  billingBusy.value = true
  try {
    const body = withoutEmpty({ ...billing, country: billing.country.trim().toUpperCase() })
    const { error } = await api.PUT('/v1/me/billing-details', { body })
    if (error) billingError.value = errorMessage(error, t, te)
    else {
      toast.add('success', t('settings.saved'))
      await meStore.load().catch(() => {}) // the save worked; a stale banner is the worst case
    }
  } finally {
    billingBusy.value = false
  }
}
</script>

<template>
  <PageHeader :title="t('settings.title')" :context="t('settings.context')" />

  <p
    v-if="detailsMissing"
    data-testid="payout-warning"
    role="status"
    class="mb-8 max-w-2xl rounded-(--radius) border border-warning/40 bg-warning/8 px-4 py-3 text-sm text-warning"
  >
    {{ t('settings.payoutWarning') }}
  </p>

  <div class="grid max-w-xl gap-12">
    <form data-form="payout" class="grid gap-5" novalidate @submit.prevent="savePayout">
      <h2 class="text-lg font-semibold tracking-tight">{{ t('settings.payout.title') }}</h2>
      <BaseInput v-model="payout.account_holder" :label="t('settings.payout.accountHolder')" :error="payoutErrors.account_holder" required />
      <BaseInput v-model="payout.iban" :label="t('settings.payout.iban')" :error="payoutErrors.iban" mono required />
      <BaseInput v-model="payout.bic" :label="t('settings.payout.bic')" :hint="t('settings.payout.bicHint')" :error="payoutErrors.bic" mono />
      <p class="text-sm text-muted">{{ t('settings.hiddenHint') }}</p>
      <p v-if="payoutFormError" role="alert" class="text-sm text-danger">{{ payoutFormError }}</p>
      <div><BaseButton type="submit" :loading="payoutBusy">{{ t('common.save') }}</BaseButton></div>
    </form>

    <form data-form="billing" class="grid gap-5" novalidate @submit.prevent="saveBilling">
      <h2 class="text-lg font-semibold tracking-tight">{{ t('settings.billing.title') }}</h2>
      <BaseInput v-model="billing.legal_name" :label="t('settings.billing.legalName')" required />
      <BaseInput v-model="billing.address_line1" :label="t('settings.billing.addressLine1')" required />
      <BaseInput v-model="billing.address_line2" :label="t('settings.billing.addressLine2')" />
      <BaseInput v-model="billing.postal_code" :label="t('settings.billing.postalCode')" required />
      <BaseInput v-model="billing.city" :label="t('settings.billing.city')" required />
      <BaseInput v-model="billing.country" :label="t('settings.billing.country')" :hint="t('settings.billing.countryHint')" mono required />
      <BaseInput v-model="billing.vat_id" :label="t('settings.billing.vatId')" mono />
      <BaseInput v-model="billing.tax_number" :label="t('settings.billing.taxNumber')" mono />
      <BaseToggle v-model="billing.small_business" :label="t('settings.billing.smallBusiness')" />
      <p class="text-sm text-muted">{{ t('settings.hiddenHint') }}</p>
      <p v-if="billingError" role="alert" class="text-sm text-danger">{{ billingError }}</p>
      <div><BaseButton type="submit" :loading="billingBusy">{{ t('common.save') }}</BaseButton></div>
    </form>
  </div>
</template>
