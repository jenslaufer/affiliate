<script setup>
// Partners, filtered by status through the query (`?status=applied`), so a queue badge can link here.
import { computed, onMounted, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { selected, programQuery } from '../../stores/programFilter.js'
import { useCursorList } from '../../composables/useCursorList.js'
import { formatDate } from '../../utils/date.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import PartnerStatusBadge from '../../components/PartnerStatusBadge.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseSelect from '../../components/BaseSelect.vue'

const STATUSES = ['applied', 'active', 'suspended', 'rejected']
const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()

const status = computed(() => route.query.status ?? '')
const list = useCursorList((cursor) =>
  api.GET('/v1/admin/partners', {
    params: { query: { ...(status.value && { status: status.value }), ...programQuery.value, ...(cursor && { cursor }) } },
  }),
)

const columns = [
  { label: t('admin.partners.email'), skeleton: 'w-32' },
  { label: t('admin.partners.ref'), skeleton: 'w-20' },
  { label: t('admin.partners.status'), skeleton: 'w-16' },
  { label: t('admin.partners.created'), skeleton: 'w-20' },
]

function filter(value) {
  router.replace({ query: value ? { status: value } : {} })
}

onMounted(list.load)
watch([status, selected], () => {
  list.reset()
  list.load()
})
</script>

<template>
  <PageHeader :title="t('admin.partners.title')" :context="t('admin.partners.context')" />
  <div class="mb-8 max-w-xs">
    <BaseSelect :model-value="status" :label="t('admin.partners.filter')" @update:model-value="filter">
      <option value="">{{ t('admin.partners.allStatuses') }}</option>
      <option v-for="s in STATUSES" :key="s" :value="s">{{ t(`partnerStatus.${s}`) }}</option>
    </BaseSelect>
  </div>

  <LoadError v-if="list.failed.value" class="mb-4" :text="t('admin.partners.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('admin.partners.empty')"
  >
    <tr v-for="partner in list.items.value" :key="partner.id" class="border-b border-border">
      <td class="px-4 py-3">
        <RouterLink :to="`/admin/partners/${partner.id}`" class="underline underline-offset-2">{{ partner.email }}</RouterLink>
      </td>
      <td class="px-4 py-3 font-mono">{{ partner.ref }}</td>
      <td class="px-4 py-3"><PartnerStatusBadge :status="partner.status" /></td>
      <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(partner.created_at, locale) }}</td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>
</template>
