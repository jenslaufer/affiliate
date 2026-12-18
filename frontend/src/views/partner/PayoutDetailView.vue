<script setup>
// One credit note. The browser prints it or saves it as PDF; the app makes no PDF.
import { computed, onMounted, ref } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage } from '../../api/errors.js'
import { formatDate } from '../../utils/date.js'
import PageHeader from '../../components/PageHeader.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'

const { t, te, locale } = useI18n()
const route = useRoute()

const payout = ref(null)
const failure = ref('')

async function load() {
  failure.value = ''
  const { data, error } = await api.GET('/v1/me/payouts/{id}', { params: { path: { id: route.params.id } } })
  if (error) failure.value = errorMessage(error, t, te)
  else payout.value = data
}
onMounted(load)
const print = () => window.print()

const rate = computed(() =>
  new Intl.NumberFormat(locale.value, { style: 'percent', maximumFractionDigits: 2 }).format(payout.value.vat_rate_bp / 10000),
)
const parties = computed(() => [
  { key: 'issuer', party: payout.value.issuer },
  { key: 'partner', party: payout.value.partner_billing },
])
const taxIds = (party) => [party.vat_id && `${t('payout.vatId')} ${party.vat_id}`, party.tax_number && `${t('payout.taxNumber')} ${party.tax_number}`].filter(Boolean)
</script>

<template>
  <LoadError v-if="failure" :text="failure" @retry="load" />
  <article v-else-if="payout" class="credit-note grid max-w-3xl gap-8">
    <PageHeader :title="`${t('payout.creditNote')} ${payout.credit_note_number}`" :context="`${t('payout.period')} ${payout.period} · ${formatDate(payout.created_at, locale)}`">
      <template #actions>
        <RouterLink data-print-hide to="/payouts" class="inline-flex min-h-10 items-center px-2 text-sm underline underline-offset-2">
          {{ t('common.back') }}
        </RouterLink>
        <BaseButton data-print-hide variant="secondary" @click="print">{{ t('payout.print') }}</BaseButton>
      </template>
    </PageHeader>

    <div class="grid gap-6 sm:grid-cols-2">
      <section v-for="{ key, party } in parties" :key="key" :data-party="key">
        <h2 class="mb-2 text-xs font-semibold tracking-widest text-muted uppercase">{{ t(`payout.${key}`) }}</h2>
        <address class="grid text-sm not-italic">
          <span class="font-medium">{{ party.legal_name }}</span>
          <span>{{ party.address_line1 }}</span>
          <span v-if="party.address_line2">{{ party.address_line2 }}</span>
          <span>{{ party.postal_code }} {{ party.city }}</span>
          <span>{{ party.country }}</span>
          <span v-for="id in taxIds(party)" :key="id">{{ id }}</span>
        </address>
      </section>
    </div>

    <dl class="grid grid-cols-[1fr_auto] gap-x-8 gap-y-2 border-t border-text pt-4 text-sm">
      <dt>{{ t('payout.net') }}</dt>
      <dd class="text-right"><MoneyCell :money="payout.net" /></dd>
      <dt>{{ t('payout.vatRate') }}</dt>
      <dd class="text-right tabular-nums">{{ rate }}</dd>
      <dt>{{ t('payout.vat') }}</dt>
      <dd class="text-right"><MoneyCell :money="payout.vat_amount" /></dd>
      <dt class="border-t border-border pt-2 font-semibold">{{ t('payout.gross') }}</dt>
      <dd class="border-t border-border pt-2 text-right font-semibold"><MoneyCell :money="payout.gross" /></dd>
    </dl>

    <p v-if="payout.tax_note" class="text-sm">{{ payout.tax_note }}</p>

    <section>
      <h2 class="mb-2 text-xs font-semibold tracking-widest text-muted uppercase">{{ t('payout.bank') }}</h2>
      <p class="text-sm">{{ payout.partner_payout.account_holder }}</p>
      <p class="font-mono text-sm">{{ payout.partner_payout.iban }}</p>
    </section>
  </article>
</template>

<style>
/* Print: the credit note alone, on the paper's full width. */
@media print {
  #app-sidebar,
  [data-print-hide] {
    display: none !important;
  }
  div:has(> #app-sidebar),
  div:has(> #app-sidebar) main {
    display: block !important;
    height: auto !important;
    overflow: visible !important;
  }
  .credit-note {
    max-width: none;
  }
}
</style>
