<script setup>
// All products; each links to its page, where settings and commission rules are edited.
import { onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { selected, programQuery } from '../../stores/programFilter.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import LoadError from '../../components/LoadError.vue'

const { t } = useI18n()
const products = ref([])
const state = ref('loading') // loading | ready | error

async function load() {
  state.value = 'loading'
  const { data, error } = selected.value
    ? await api.GET('/v1/admin/products', { params: { query: programQuery.value } })
    : await api.GET('/v1/admin/products')
  if (error) state.value = 'error'
  else {
    products.value = data
    state.value = 'ready'
  }
}
onMounted(load)
watch(selected, load)

const columns = [
  { label: t('admin.products.name'), skeleton: 'w-32' },
  { label: t('admin.products.slug'), skeleton: 'w-20' },
  { label: t('admin.products.stripeAccount'), skeleton: 'w-20' },
  { label: t('admin.products.appKey'), skeleton: 'w-20' },
  { label: t('admin.products.status'), skeleton: 'w-16' },
]
const newLink =
  'inline-flex min-h-10 items-center justify-center rounded-(--radius) border border-transparent bg-primary px-4 text-sm font-semibold text-on-primary hover:bg-primary-hover focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-link'
</script>

<template>
  <PageHeader :title="t('admin.products.title')" :context="t('admin.products.context')">
    <template #actions>
      <RouterLink to="/admin/products/new" :class="newLink">{{ t('admin.products.new') }}</RouterLink>
    </template>
  </PageHeader>
  <LoadError v-if="state === 'error'" :text="t('admin.products.loadFailed')" @retry="load" />
  <AdminTable
    v-else
    :columns="columns"
    :loading="state === 'loading'"
    :empty="products.length === 0"
    :empty-text="t('admin.products.empty')"
  >
    <tr v-for="p in products" :key="p.id" class="border-b border-border">
      <td class="px-4 py-3"><RouterLink :to="`/admin/products/${p.id}`" class="underline underline-offset-2">{{ p.name }}</RouterLink></td>
      <td class="px-4 py-3 font-mono">{{ p.slug }}</td>
      <td class="px-4 py-3 font-mono">{{ p.stripe_account }}</td>
      <td class="px-4 py-3 font-mono">{{ p.app_key }}</td>
      <td class="px-4 py-3">
        <StatusBadge :tone="p.active ? 'success' : 'neutral'">{{ t(p.active ? 'admin.products.on' : 'admin.products.off') }}</StatusBadge>
      </td>
    </tr>
  </AdminTable>
</template>
