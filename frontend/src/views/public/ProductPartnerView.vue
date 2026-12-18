<script setup>
// Partner page of one product (/p/:slug): the product's look and pitch, its current offer and
// the way into the one program-wide partner account. The only view that shows a brand colour
// (src/utils/brand.js); everything else stays on the role tokens.
import { computed, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { CheckIcon } from '@heroicons/vue/20/solid'
import { api } from '../../api/client.js'
import { useAuthStore } from '../../stores/auth.js'
import { useMeStore } from '../../stores/me.js'
import { brandStyle } from '../../utils/brand.js'
import { formatMoney, formatPercent } from '../../utils/money.js'
import LoadError from '../../components/LoadError.vue'
import NotFoundView from './NotFoundView.vue'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const me = useMeStore()

const product = ref(null)
const state = ref('loading') // loading | ready | notFound | error
const slug = computed(() => route.params.slug)

async function load() {
  state.value = 'loading'
  const { data, error, response } = await api.GET('/v1/products/public/{slug}', { params: { path: { slug: slug.value } } })
  if (error) {
    state.value = response?.status === 404 ? 'notFound' : 'error'
    return
  }
  product.value = data
  state.value = 'ready'
}
watch(slug, load, { immediate: true })

/** "30 % Provision auf jede Zahlung, 12 Monate lang", or null without a rule. */
const offer = computed(() => {
  const c = product.value?.commission
  if (!c) return null
  const rate = c.kind === 'percent' ? formatPercent(c.value_bp, locale.value) : formatMoney(c.value_amount, locale.value)
  if (!c.recurring) return t('productPage.offer.first', { rate })
  if (c.cap_months == null) return t('productPage.offer.every', { rate })
  return t('productPage.offer.everyCapped', { rate, months: c.cap_months }, c.cap_months)
})

// Same split as the route guard: active partners go to their links, the other statuses to /status.
function targetFor(status) {
  if (status === 'active') return `/links?product=${encodeURIComponent(slug.value)}`
  if (status === 'none') return `/apply?product=${encodeURIComponent(slug.value)}`
  return '/status'
}

async function becomePartner() {
  const apply = targetFor('none')
  if (!auth.isLoggedIn) return auth.login(apply)
  if (!me.me) {
    try {
      await me.load()
    } catch {
      return router.push(apply) // the route guard retries /v1/me and shows its error page
    }
  }
  return router.push(targetFor(me.partnerStatus))
}
</script>

<template>
  <NotFoundView v-if="state === 'notFound'" />
  <main v-else class="mx-auto grid max-w-2xl gap-8 px-5 py-12 text-text md:py-20">
    <LoadError v-if="state === 'error'" :text="t('productPage.loadFailed')" @retry="load" />
    <template v-else-if="state === 'ready'">
      <div data-brand :style="brandStyle(product.brand_color)" class="grid gap-8">
        <div class="h-1.5 w-16 rounded-full bg-(--brand)" aria-hidden="true"></div>
        <header class="grid gap-4">
          <div class="flex items-center gap-3">
            <img v-if="product.logo_url" :src="product.logo_url" :alt="product.name" referrerpolicy="no-referrer" class="h-10 w-auto max-w-40 object-contain" />
            <p class="text-sm font-medium text-muted">{{ t('productPage.eyebrow', { name: product.name }) }}</p>
          </div>
          <h1 class="text-3xl leading-tight font-semibold tracking-tight text-balance">{{ product.partner_headline || product.name }}</h1>
          <p v-if="offer" data-offer class="text-lg font-medium">{{ offer }}</p>
        </header>

        <ul v-if="product.partner_pitch?.length" data-pitch class="grid gap-3">
          <li v-for="point in product.partner_pitch" :key="point" class="flex items-start gap-3">
            <CheckIcon class="mt-0.5 size-5 shrink-0 text-muted" aria-hidden="true" />
            <span>{{ point }}</span>
          </li>
        </ul>

        <dl v-if="offer" class="grid gap-1 text-sm text-muted">
          <dt class="sr-only">{{ t('productPage.cookieLabel') }}</dt>
          <dd>{{ t('productPage.cookieDays', { days: product.cookie_days }, product.cookie_days) }}</dd>
          <dt class="sr-only">{{ t('productPage.holdLabel') }}</dt>
          <dd>{{ t('productPage.holdDays', { days: product.hold_days }, product.hold_days) }}</dd>
        </dl>

        <div class="grid justify-items-start gap-3">
          <button
            type="button"
            data-cta
            class="inline-flex min-h-12 items-center rounded-(--radius) bg-(--brand) px-5 py-2 text-base font-semibold text-(--on-brand) outline-offset-2 outline-link hover:opacity-90 focus-visible:outline-2"
            @click="becomePartner"
          >
            {{ t('productPage.cta') }}
          </button>
          <p class="text-sm text-muted">{{ t('productPage.program') }}</p>
        </div>
      </div>
    </template>
    <footer v-if="state !== 'loading'" class="text-sm text-muted">
      <RouterLink to="/terms" class="underline underline-offset-2">{{ t('productPage.terms') }}</RouterLink>
    </footer>
  </main>
</template>
