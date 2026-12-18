<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import PageHeader from '../../components/PageHeader.vue'
import EmptyState from '../../components/EmptyState.vue'
import LoadError from '../../components/LoadError.vue'
import CopyField from '../../components/CopyField.vue'

const { t } = useI18n()
// ?product=<slug> comes from a product partner page (/p/:slug): highlight that product.
const route = useRoute()
const highlighted = computed(() => route.query.product)
const links = ref(null)
const failed = ref(false)

async function load() {
  failed.value = false
  const { data, error } = await api.GET('/v1/me/links')
  if (error) failed.value = true
  else links.value = data
}

onMounted(load)
</script>

<template>
  <PageHeader :title="t('links.title')" :context="t('links.context')" />
  <LoadError v-if="failed" :text="t('links.loadFailed')" @retry="load" />
  <EmptyState v-else-if="links && links.length === 0" :title="t('links.empty.title')" :text="t('links.empty.text')" />
  <div v-else class="grid max-w-2xl gap-10">
    <section
      v-for="link in links"
      :key="link.product.slug"
      :aria-current="link.product.slug === highlighted ? 'true' : undefined"
      :class="['grid gap-4', link.product.slug === highlighted && '-mx-4 rounded-(--radius) border border-border-strong bg-surface-subtle p-4']"
    >
      <h2 class="text-lg font-semibold tracking-tight">{{ link.product.name }}</h2>
      <CopyField :label="t('links.link')" :value="link.url" />
      <CopyField v-for="code in link.codes" :key="code" :label="t('links.code')" :value="code" />
    </section>
  </div>
</template>
