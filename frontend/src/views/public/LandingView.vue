<script setup>
import { onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import LoadError from '../../components/LoadError.vue'

const { t } = useI18n()
const products = ref([])
const failed = ref(false)

async function load() {
  failed.value = false
  const { data, error } = await api.GET('/v1/products/public')
  if (error) failed.value = true
  else products.value = data
}

onMounted(load)
</script>

<template>
  <main class="mx-auto grid max-w-2xl gap-8 px-5 py-12 text-text md:py-20">
    <header class="grid gap-4">
      <h1 class="text-3xl leading-tight font-semibold tracking-tight text-balance">{{ t('landing.title') }}</h1>
      <p class="text-muted">{{ t('landing.intro') }}</p>
      <div>
        <RouterLink
          to="/apply"
          class="inline-flex min-h-12 items-center rounded-(--radius) bg-primary px-5 py-2 text-base font-semibold text-on-primary outline-offset-2 outline-link hover:bg-primary-hover focus-visible:outline-2"
        >
          {{ t('landing.cta') }}
        </RouterLink>
      </div>
    </header>

    <LoadError v-if="failed" :text="t('landing.loadFailed')" @retry="load" />
    <section v-else-if="products.length" class="grid gap-3">
      <h2 class="text-xl font-semibold tracking-tight">{{ t('landing.products') }}</h2>
      <ul class="grid gap-2">
        <li v-for="product in products" :key="product.slug">
          <RouterLink :to="`/p/${product.slug}`" class="underline underline-offset-2">{{ product.name }}</RouterLink>
        </li>
      </ul>
    </section>
    <footer class="text-sm text-muted">
      <RouterLink to="/terms" class="underline underline-offset-2">{{ t('landing.terms') }}</RouterLink>
    </footer>
  </main>
</template>
