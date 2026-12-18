<script setup>
// One product (or a new one): its settings and, once it exists, its append-only commission rules.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { selected } from '../../stores/programFilter.js'
import { errorMessage, problemCode } from '../../api/errors.js'
import { useBusy } from '../../composables/useBusy.js'
import { useToastStore } from '../../stores/toast.js'
import { formatDate, isoDay } from '../../utils/date.js'
import { formatMoney, formatPercent, parseMajor } from '../../utils/money.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import DetailPageState from '../../components/DetailPageState.vue'
import TagInput from '../../components/TagInput.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'
import BaseTextarea from '../../components/BaseTextarea.vue'
import BaseSelect from '../../components/BaseSelect.vue'
import BaseToggle from '../../components/BaseToggle.vue'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const productId = computed(() => route.params.id) // absent on /admin/products/new; the instance is reused when it changes

const issuers = ref([])
const rules = ref([])
const state = ref('loading') // loading | ready | notFound | error

// ---- product
const form = reactive({
  slug: '', name: '', issuer_id: '', stripe_account: '', app_key: '', price_ids: [], stripe_coupon_id: '',
  cookie_days: '', hold_days: '', allowed_origins: [], landing_url: '', active: true,
  partner_headline: '', partner_pitch: '', logo_url: '', brand_color: '', // pitch: one point per line
})
const title = ref('')
const savedSlug = ref('') // the live partner page; the slug field may hold unsaved edits
const partnerPagePath = computed(() => `/p/${savedSlug.value}`)
const errors = ref({})
const product = useBusy()

function fill(p) {
  Object.assign(form, {
    ...p, stripe_coupon_id: p.stripe_coupon_id ?? '', cookie_days: p.cookie_days ?? '', hold_days: p.hold_days ?? '',
    partner_headline: p.partner_headline ?? '', partner_pitch: (p.partner_pitch ?? []).join('\n'),
    logo_url: p.logo_url ?? '', brand_color: p.brand_color ?? '',
  })
  title.value = p.name
  savedSlug.value = p.slug
}

async function loadRules() {
  const { data, error } = await api.GET('/v1/admin/products/{id}/rules', { params: { path: { id: productId.value } } })
  if (error) return false
  rules.value = data
  return true
}

async function load() {
  state.value = 'loading'
  const [all, who] = await Promise.all([api.GET('/v1/admin/products'), api.GET('/v1/admin/issuers')])
  if (all.error || who.error) {
    state.value = 'error'
    return
  }
  issuers.value = who.data
  if (productId.value) {
    const found = all.data.find((p) => p.id === productId.value)
    if (!found) {
      state.value = 'notFound'
      return
    }
    fill(found)
    if (!(await loadRules())) {
      state.value = 'error'
      return
    }
  }
  state.value = 'ready'
}
onMounted(load)
watch(productId, load)

// The API names the field a conflict belongs to; the rest shows under the form.
const FIELD_OF = { unknown_stripe_account: 'stripe_account', unknown_issuer: 'issuer_id', slug_taken: 'slug', app_key_taken: 'app_key' }

function productBody() {
  const found = {}
  const body = { price_ids: form.price_ids, allowed_origins: form.allowed_origins, active: form.active }
  for (const key of ['slug', 'name', 'issuer_id', 'stripe_account', 'app_key', 'landing_url']) {
    body[key] = form[key].trim()
    if (!body[key]) found[key] = t('admin.product.required')
  }
  if (form.stripe_coupon_id.trim()) body.stripe_coupon_id = form.stripe_coupon_id.trim()
  for (const key of ['cookie_days', 'hold_days']) {
    const text = String(form[key]).trim()
    if (!text) continue
    const n = Number(text)
    if (/^\d+$/.test(text) && (key === 'cookie_days' ? n >= 1 && n <= 365 : n >= 0)) body[key] = n
    else found[key] = t('admin.product.invalidDays')
  }
  brandingBody(body, found)
  return { body, found }
}

// Limits as in the API (ProductInput); counted in characters like the backend.
const chars = (text) => [...text].length
const isHttpsUrl = (text) => {
  try {
    const url = new URL(text)
    return url.protocol === 'https:' && !!url.hostname
  } catch {
    return false
  }
}

/** Adds the partner page fields to body. An empty field is left out: the PUT then removes it. */
function brandingBody(body, found) {
  const headline = form.partner_headline.trim()
  if (chars(headline) > 120) found.partner_headline = t('admin.product.headlineTooLong')
  else if (headline) body.partner_headline = headline
  const pitch = form.partner_pitch.split('\n').map((line) => line.trim()).filter(Boolean)
  if (pitch.length > 5 || pitch.some((point) => chars(point) > 160)) found.partner_pitch = t('admin.product.invalidPitch')
  else if (pitch.length) body.partner_pitch = pitch
  const logo = form.logo_url.trim()
  if (logo && !isHttpsUrl(logo)) found.logo_url = t('admin.product.invalidLogo')
  else if (logo) body.logo_url = logo
  const color = form.brand_color.trim()
  if (color && !/^#[0-9a-f]{6}$/i.test(color)) found.brand_color = t('admin.product.invalidColor')
  else if (color) body.brand_color = color
}

async function save() {
  const { body, found } = productBody()
  errors.value = found
  if (Object.keys(found).length) return
  await product.run(async () => {
    // A new product belongs to the switcher's program, else the request host's.
    const { data, error } = productId.value
      ? await api.PUT('/v1/admin/products/{id}', { params: { path: { id: productId.value } }, body })
      : await api.POST('/v1/admin/products', selected.value ? { params: { query: { program: selected.value } }, body } : { body })
    if (error) {
      errors.value = { [FIELD_OF[problemCode(error)] ?? 'form']: errorMessage(error, t, te) }
    } else if (productId.value) {
      fill(data)
      toast.add('success', t('admin.product.saved'))
    } else {
      router.replace(`/admin/products/${data.id}`)
    }
  })
}

// ---- rules
const rule = reactive({ kind: 'percent', value: '', currency: '', cap: '', recurring: true, valid_from: isoDay(new Date()) })
const ruleErrors = ref({})
const ruleSave = useBusy()
watch(() => rule.kind, () => {
  rule.value = ''
  ruleErrors.value = {}
})

function ruleBody() {
  const found = {}
  const body = { kind: rule.kind, recurring: rule.recurring }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(rule.valid_from)) found.valid_from = t('admin.rules.invalidDate')
  else body.valid_from = `${rule.valid_from}T00:00:00Z`
  if (rule.kind === 'percent') {
    const bp = /^\d+$/.test(rule.value.trim()) ? Number(rule.value) : NaN
    if (bp >= 0 && bp <= 10000) body.value_bp = bp
    else found.value = t('admin.rules.invalidBp')
  } else {
    const currency = rule.currency.trim().toLowerCase()
    if (!/^[a-z]{3}$/.test(currency)) found.currency = t('admin.rules.invalidCurrency')
    const amount = found.currency ? null : parseMajor(rule.value, currency)
    if (amount == null) found.value = t('admin.rules.invalidAmount')
    else if (!found.currency) body.value_amount = { amount, currency }
  }
  const cap = rule.cap.trim()
  if (cap) {
    if (/^\d+$/.test(cap) && Number(cap) >= 1) body.cap_months = Number(cap)
    else found.cap = t('admin.rules.invalidCap')
  }
  return { body, found }
}

async function addRule() {
  const { body, found } = ruleBody()
  ruleErrors.value = found
  if (Object.keys(found).length) return
  await ruleSave.run(async () => {
    const { error } = await api.POST('/v1/admin/products/{id}/rules', { params: { path: { id: productId.value } }, body })
    if (error) ruleErrors.value = { form: errorMessage(error, t, te) }
    else if (await loadRules()) toast.add('success', t('admin.product.saved'))
    else ruleErrors.value = { form: t('errors.unknown') }
  })
}

const rateText = (r) => (r.kind === 'percent' ? formatPercent(r.value_bp, locale.value) : formatMoney(r.value_amount, locale.value))

const ruleColumns = [
  { label: t('admin.rules.validFrom') },
  { label: t('admin.rules.rate') },
  { label: t('admin.rules.recurring') },
  { label: t('admin.rules.cap') },
]
const sectionTitle = 'text-lg font-semibold tracking-tight'
</script>

<template>
  <DetailPageState
    :state="state"
    :not-found-title="t('admin.product.notFound')"
    :not-found-text="t('admin.product.notFoundText')"
    back-to="/admin/products"
    :back-label="t('common.back')"
    :error-text="t('admin.product.loadFailed')"
    @retry="load"
  />
  <template v-if="state === 'ready'">
    <PageHeader :title="productId ? title : t('admin.product.newTitle')" :context="t('admin.product.context')">
      <template #actions>
        <RouterLink to="/admin/products" class="inline-flex min-h-10 items-center px-2 text-sm underline underline-offset-2">{{ t('common.back') }}</RouterLink>
      </template>
    </PageHeader>

    <form data-form="product" class="mb-12 grid max-w-xl gap-5" novalidate @submit.prevent="save">
      <BaseInput v-model="form.slug" :label="t('admin.product.slug')" :error="errors.slug" mono required />
      <BaseInput v-model="form.name" :label="t('admin.product.name')" :error="errors.name" required />
      <BaseSelect v-model="form.issuer_id" :label="t('admin.product.issuer')" :error="errors.issuer_id" required>
        <option value="" disabled>{{ t('admin.product.chooseIssuer') }}</option>
        <option v-for="i in issuers" :key="i.id" :value="i.id">{{ i.legal_name }}</option>
      </BaseSelect>
      <BaseInput v-model="form.stripe_account" :label="t('admin.product.stripeAccount')" :error="errors.stripe_account" mono required />
      <BaseInput v-model="form.app_key" :label="t('admin.product.appKey')" :error="errors.app_key" mono required />
      <TagInput v-model="form.price_ids" :label="t('admin.product.priceIds')" :hint="t('admin.product.priceIdsHint')" mono />
      <BaseInput v-model="form.stripe_coupon_id" :label="t('admin.product.coupon')" mono />
      <BaseInput v-model="form.cookie_days" :label="t('admin.product.cookieDays')" :hint="t('admin.product.cookieDaysHint')" :error="errors.cookie_days" mono />
      <BaseInput v-model="form.hold_days" :label="t('admin.product.holdDays')" :hint="t('admin.product.holdDaysHint')" :error="errors.hold_days" mono />
      <TagInput v-model="form.allowed_origins" :label="t('admin.product.origins')" :hint="t('admin.product.originsHint')" mono />
      <BaseInput v-model="form.landing_url" :label="t('admin.product.landingUrl')" :error="errors.landing_url" type="url" mono required />
      <BaseToggle v-model="form.active" :label="t('admin.product.active')" />
      <section data-section="partner-page" class="grid gap-5 border-t border-border pt-6">
        <div class="grid gap-1">
          <h2 :class="sectionTitle">{{ t('admin.product.partnerPage') }}</h2>
          <p class="text-sm text-muted">{{ t('admin.product.partnerPageHint') }}</p>
        </div>
        <a
          v-if="savedSlug"
          :href="partnerPagePath"
          target="_blank"
          rel="noopener"
          class="inline-flex items-center gap-1.5 justify-self-start text-sm underline underline-offset-2"
        >
          {{ t('admin.product.openPartnerPage') }}
          <span class="font-mono">{{ partnerPagePath }}</span>
        </a>
        <BaseInput v-model="form.partner_headline" :label="t('admin.product.headline')" :hint="t('admin.product.headlineHint')" :error="errors.partner_headline" />
        <BaseTextarea v-model="form.partner_pitch" :label="t('admin.product.pitch')" :error="errors.partner_pitch" rows="5" resize="y">
          <template #hint><p class="text-sm text-muted">{{ t('admin.product.pitchHint') }}</p></template>
        </BaseTextarea>
        <BaseInput v-model="form.logo_url" :label="t('admin.product.logoUrl')" :hint="t('admin.product.logoUrlHint')" :error="errors.logo_url" type="url" mono />
        <BaseInput v-model="form.brand_color" :label="t('admin.product.brandColor')" :hint="t('admin.product.brandColorHint')" :error="errors.brand_color" mono />
      </section>
      <p v-if="errors.form" role="alert" class="text-sm text-danger">{{ errors.form }}</p>
      <div><BaseButton type="submit" :loading="product.busy.value">{{ t('common.save') }}</BaseButton></div>
    </form>

    <section v-if="productId" data-section="rules" class="grid gap-5">
      <h2 :class="sectionTitle">{{ t('admin.rules.title') }}</h2>
      <p class="max-w-2xl text-sm text-muted">{{ t('admin.rules.hint') }}</p>
      <AdminTable :columns="ruleColumns" :empty="rules.length === 0" :empty-text="t('admin.rules.empty')">
        <tr v-for="r in rules" :key="r.id" class="border-b border-border">
          <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(r.valid_from, locale) }}</td>
          <td class="px-4 py-3 tabular-nums">{{ rateText(r) }}</td>
          <td class="px-4 py-3">{{ t(r.recurring ? 'common.yes' : 'common.no') }}</td>
          <td class="px-4 py-3 tabular-nums">{{ r.cap_months ?? '' }}</td>
        </tr>
      </AdminTable>
      <form data-form="rule" class="grid max-w-xl gap-5" novalidate @submit.prevent="addRule">
        <BaseInput v-model="rule.valid_from" :label="t('admin.rules.validFrom')" :error="ruleErrors.valid_from" type="date" required />
        <BaseSelect v-model="rule.kind" :label="t('admin.rules.kind')">
          <option value="percent">{{ t('admin.rules.percent') }}</option>
          <option value="fixed">{{ t('admin.rules.fixed') }}</option>
        </BaseSelect>
        <BaseInput
          v-if="rule.kind === 'percent'"
          v-model="rule.value"
          :label="t('admin.rules.bp')"
          :hint="t('admin.rules.bpHint')"
          :error="ruleErrors.value"
          mono
          required
        />
        <template v-else>
          <BaseInput v-model="rule.value" :label="t('admin.rules.amount')" :error="ruleErrors.value" mono required />
          <BaseInput v-model="rule.currency" :label="t('admin.rules.currency')" :error="ruleErrors.currency" mono required />
        </template>
        <BaseInput v-model="rule.cap" :label="t('admin.rules.cap')" :hint="t('admin.rules.capHint')" :error="ruleErrors.cap" mono />
        <BaseToggle v-model="rule.recurring" :label="t('admin.rules.recurring')" />
        <p v-if="ruleErrors.form" role="alert" class="text-sm text-danger">{{ ruleErrors.form }}</p>
        <div><BaseButton type="submit" :loading="ruleSave.busy.value">{{ t('admin.rules.add') }}</BaseButton></div>
      </form>
    </section>
  </template>
</template>
