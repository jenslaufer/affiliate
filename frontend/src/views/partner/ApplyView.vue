<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage, problemCode } from '../../api/errors.js'
import { useMeStore } from '../../stores/me.js'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'

// Mirrors the backend (refRE in backend/internal/httpapi/me_profile.go);
// the OpenAPI schema states no pattern for `ref`.
const REF_PATTERN = /^[a-z0-9][a-z0-9-]{2,31}$/
const REF_CODES = ['ref_taken', 'invalid_ref']

const { t, te } = useI18n()
const route = useRoute()
const router = useRouter()
const meStore = useMeStore()

const ref_ = ref('')
const accepted = ref(false)
const refError = ref('')
const termsError = ref('')
const formError = ref('')
const busy = ref(false)

const termsVersion = computed(() => meStore.me?.current_terms_version ?? '')

// ?product=<slug> from a product partner page (/p/:slug) names the product as context.
// The application itself stays program-wide; an unknown or odd param is ignored.
const productName = ref('')
onMounted(async () => {
  const slug = route.query.product
  if (typeof slug !== 'string' || !slug) return
  const { data } = await api.GET('/v1/products/public/{slug}', { params: { path: { slug } } })
  productName.value = data?.name ?? ''
})

async function submit() {
  refError.value = REF_PATTERN.test(ref_.value) ? '' : t('errors.invalid_ref')
  termsError.value = accepted.value ? '' : t('apply.termsRequired')
  formError.value = ''
  if (refError.value || termsError.value) return

  busy.value = true
  try {
    const { error } = await api.POST('/v1/me/application', {
      body: { ref: ref_.value, terms_version: termsVersion.value },
    })
    if (error) {
      const message = errorMessage(error, t, te)
      if (REF_CODES.includes(problemCode(error))) refError.value = message
      else formError.value = message
      return
    }
    await meStore.load()
    await router.replace('/status')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <main class="mx-auto grid max-w-md gap-6 px-5 py-12 text-text">
    <header class="grid gap-2">
      <h1 class="text-2xl leading-tight font-semibold tracking-tight">{{ t('apply.title') }}</h1>
      <p v-if="productName" data-product-context class="text-muted">{{ t('apply.productContext', { name: productName }) }}</p>
    </header>
    <form class="grid gap-5" novalidate @submit.prevent="submit">
      <BaseInput
        v-model="ref_"
        :label="t('apply.ref')"
        :hint="t('apply.refHint')"
        :error="refError"
        mono
        required
      />
      <section class="grid gap-2" :aria-label="t('apply.terms')">
        <h2 class="text-sm font-medium">{{ t('apply.terms') }}</h2>
        <label class="flex min-h-10 items-center gap-3 text-sm">
          <input v-model="accepted" type="checkbox" :aria-invalid="termsError ? 'true' : 'false'" />
          <i18n-t keypath="apply.accept" tag="span" scope="global">
            <template #terms>
              <a href="/terms" target="_blank" rel="noopener" class="underline underline-offset-2">{{ t('apply.termsLink') }}</a>
            </template>
            <template #version>{{ termsVersion }}</template>
          </i18n-t>
        </label>
        <p v-if="termsError" class="text-sm text-danger">{{ termsError }}</p>
      </section>
      <p v-if="formError" role="alert" class="text-sm text-danger">{{ formError }}</p>
      <BaseButton type="submit" size="lg" :loading="busy">{{ t('apply.submit') }}</BaseButton>
    </form>
  </main>
</template>
