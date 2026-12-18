<script setup>
// All ledger entries, filtered by partner and product through the query; admins book adjustments here.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage } from '../../api/errors.js'
import { useBusy } from '../../composables/useBusy.js'
import { useCursorList } from '../../composables/useCursorList.js'
import { useToastStore } from '../../stores/toast.js'
import { formatDate } from '../../utils/date.js'
import { parseMajor } from '../../utils/money.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import MoneyCell from '../../components/MoneyCell.vue'
import StatusChip from '../../components/StatusChip.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'
import BaseSelect from '../../components/BaseSelect.vue'
import BaseTextarea from '../../components/BaseTextarea.vue'
import BaseModal from '../../components/BaseModal.vue'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const toast = useToastStore()

const partner = computed(() => route.query.partner ?? '')
const product = computed(() => route.query.product ?? '')
const list = useCursorList((cursor) =>
  api.GET('/v1/admin/ledger', {
    params: { query: { ...(partner.value && { partner: partner.value }), ...(product.value && { product: product.value }), ...(cursor && { cursor }) } },
  }),
)

const products = ref([])
const productName = (id) => products.value.find((p) => p.id === id)?.name ?? id
onMounted(async () => {
  list.load()
  const { data } = await api.GET('/v1/admin/products')
  if (data) products.value = data
})

const partnerInput = ref(partner.value)
const setQuery = (next) => router.replace({ query: Object.fromEntries(Object.entries(next).filter(([, v]) => v)) })
const filterPartner = () => setQuery({ partner: partnerInput.value.trim(), product: product.value })
const filterProduct = (value) => setQuery({ partner: partner.value, product: value })
watch([partner, product], () => {
  partnerInput.value = partner.value
  list.reset()
  list.load()
})

// ---- adjustment
const open = ref(false)
const blank = () => ({ partner_id: '', product_id: '', currency: 'eur', amount: '', note: '' })
const form = reactive(blank())
const errors = ref({})
const { busy, run } = useBusy()

function openForm() {
  Object.assign(form, blank(), { partner_id: partner.value, product_id: product.value })
  errors.value = {}
  open.value = true
}

function validate() {
  const found = {}
  const currency = form.currency.trim().toLowerCase()
  if (!form.partner_id.trim()) found.partner_id = t('admin.ledger.adjustment.partnerRequired')
  if (!form.product_id) found.product_id = t('admin.ledger.adjustment.productRequired')
  if (!/^[a-z]{3}$/.test(currency)) found.currency = t('admin.ledger.adjustment.invalidCurrency')
  const amount = found.currency ? null : parseMajor(form.amount, currency, { signed: true })
  if (!amount) found.amount = t('admin.ledger.adjustment.invalidAmount') // null or zero
  if (!form.note.trim()) found.note = t('admin.ledger.adjustment.noteRequired')
  return { found, body: { partner_id: form.partner_id.trim(), product_id: form.product_id, amount: { amount, currency }, note: form.note.trim() } }
}

function book() {
  const { found, body } = validate()
  errors.value = found
  if (Object.keys(found).length) return
  return run(async () => {
    const { error } = await api.POST('/v1/admin/adjustments', { body })
    if (error) {
      errors.value = { form: errorMessage(error, t, te) }
      return
    }
    open.value = false
    toast.add('success', t('admin.ledger.adjustment.done'))
    list.reset()
    list.load()
  })
}

const columns = [
  { label: t('admin.ledger.earned'), skeleton: 'w-20' },
  { label: t('admin.ledger.partner'), skeleton: 'w-20' },
  { label: t('admin.ledger.product'), skeleton: 'w-20' },
  { label: t('admin.ledger.kind'), skeleton: 'w-20' },
  { label: t('admin.ledger.amount'), skeleton: 'w-16' },
  { label: t('admin.ledger.status'), skeleton: 'w-16' },
  { label: t('admin.ledger.note'), skeleton: 'w-24' },
]
</script>

<template>
  <PageHeader :title="t('admin.ledger.title')" :context="t('admin.ledger.context')">
    <template #actions>
      <BaseButton @click="openForm">{{ t('admin.ledger.book') }}</BaseButton>
    </template>
  </PageHeader>

  <div class="mb-8 flex flex-wrap items-end gap-3">
    <form data-form="filter" class="flex items-end gap-2" @submit.prevent="filterPartner">
      <BaseInput v-model="partnerInput" :label="t('admin.ledger.partner')" mono />
      <BaseButton type="submit" variant="secondary">{{ t('admin.ledger.filter') }}</BaseButton>
    </form>
    <div class="w-56">
      <BaseSelect :model-value="product" :label="t('admin.ledger.product')" @update:model-value="filterProduct">
        <option value="">{{ t('admin.ledger.allProducts') }}</option>
        <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
      </BaseSelect>
    </div>
  </div>

  <LoadError v-if="list.failed.value" class="mb-4" :text="t('admin.ledger.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('admin.ledger.empty')"
  >
    <tr v-for="entry in list.items.value" :key="entry.id" class="border-b border-border">
      <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(entry.earned_at, locale) }}</td>
      <td class="px-4 py-3 font-mono"><RouterLink :to="`/admin/partners/${entry.partner_id}`" class="underline underline-offset-2">{{ entry.partner_id }}</RouterLink></td>
      <td class="px-4 py-3">{{ productName(entry.product_id) }}</td>
      <td class="px-4 py-3">{{ t(`ledgerKind.${entry.kind}`) }}</td>
      <td class="px-4 py-3 text-right"><MoneyCell :money="entry.amount" /></td>
      <td class="px-4 py-3"><StatusChip :status="entry.status" /></td>
      <td class="px-4 py-3 text-muted">{{ entry.note }}</td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>

  <BaseModal v-model:show="open" :title="t('admin.ledger.adjustment.title')">
    <form data-form="adjustment" class="grid gap-5" novalidate @submit.prevent="book">
      <BaseInput v-model="form.partner_id" :label="t('admin.ledger.adjustment.partnerId')" :error="errors.partner_id" mono required />
      <BaseSelect v-model="form.product_id" :label="t('admin.ledger.adjustment.product')" :error="errors.product_id" required>
        <option value="">{{ t('admin.ledger.adjustment.chooseProduct') }}</option>
        <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option>
      </BaseSelect>
      <BaseInput v-model="form.currency" :label="t('admin.ledger.adjustment.currency')" :error="errors.currency" mono required />
      <BaseInput v-model="form.amount" :label="t('admin.ledger.adjustment.amount')" :hint="t('admin.ledger.adjustment.amountHint')" :error="errors.amount" required />
      <BaseTextarea v-model="form.note" :label="t('admin.ledger.adjustment.note')" :error="errors.note" required />
      <p v-if="errors.form" role="alert" class="text-sm text-danger">{{ errors.form }}</p>
      <div class="flex justify-end gap-2">
        <BaseButton variant="secondary" :disabled="busy" @click="open = false">{{ t('common.cancel') }}</BaseButton>
        <BaseButton type="submit" :loading="busy">{{ t('admin.ledger.adjustment.submit') }}</BaseButton>
      </div>
    </form>
  </BaseModal>
</template>
