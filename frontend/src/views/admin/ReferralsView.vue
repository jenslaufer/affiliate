<script setup>
// Customer bindings. `?blocked=true` lists the blocked ones; an admin can unblock a wrongly detected self-referral.
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage } from '../../api/errors.js'
import { useConfirm } from '../../composables/useConfirm.js'
import { useCursorList } from '../../composables/useCursorList.js'
import { useToastStore } from '../../stores/toast.js'
import { formatDate } from '../../utils/date.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseSelect from '../../components/BaseSelect.vue'

const { t, te, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const { confirm } = useConfirm()

// '' (all), 'true' or 'false'; anything else counts as all.
const blocked = computed(() => (['true', 'false'].includes(route.query.blocked) ? route.query.blocked : ''))
const list = useCursorList((cursor) =>
  api.GET('/v1/admin/referrals', {
    params: { query: { ...(blocked.value && { blocked: blocked.value === 'true' }), ...(cursor && { cursor }) } },
  }),
)

const columns = [
  { label: t('admin.referrals.bound'), skeleton: 'w-20' },
  { label: t('admin.referrals.partner'), skeleton: 'w-24' },
  { label: t('admin.referrals.customer'), skeleton: 'w-24' },
  { label: t('admin.referrals.source'), skeleton: 'w-12' },
  { label: t('admin.referrals.blockedReason'), skeleton: 'w-24' },
  { label: '' },
]

const filter = (value) => router.replace({ query: value ? { blocked: value } : {} })

// A reason without a message of its own is shown as the code.
const reasonText = (reason) => (te(`errors.${reason}`) ? t(`errors.${reason}`) : reason)

const busyId = ref('')
async function unblock(referral) {
  if (busyId.value || !(await confirm({ title: t('admin.referrals.unblockTitle'), description: t('admin.referrals.unblockText'), confirmLabel: t('admin.referrals.unblock'), variant: 'primary' }))) return
  busyId.value = referral.id
  try {
    const { error } = await api.POST('/v1/admin/referrals/{id}/unblock', { params: { path: { id: referral.id } } })
    if (error) return toast.add('error', errorMessage(error, t, te))
    list.reset()
    await list.load()
  } finally {
    busyId.value = ''
  }
}

onMounted(list.load)
watch(blocked, () => {
  list.reset()
  list.load()
})
</script>

<template>
  <PageHeader :title="t('admin.referrals.title')" :context="t('admin.referrals.context')" />
  <div class="mb-8 max-w-xs">
    <BaseSelect :model-value="blocked" :label="t('admin.referrals.filter')" @update:model-value="filter">
      <option value="">{{ t('admin.referrals.all') }}</option>
      <option value="true">{{ t('admin.referrals.onlyBlocked') }}</option>
      <option value="false">{{ t('admin.referrals.onlyUnblocked') }}</option>
    </BaseSelect>
  </div>

  <LoadError v-if="list.failed.value" class="mb-4" :text="t('admin.referrals.loadFailed')" @retry="list.load" />
  <AdminTable
    v-if="!list.failed.value || list.items.value.length"
    :columns="columns"
    :loading="list.loading.value && !list.items.value.length"
    :empty="list.loaded.value && !list.items.value.length"
    :empty-text="t('admin.referrals.empty')"
  >
    <tr v-for="referral in list.items.value" :key="referral.id" class="border-b border-border">
      <td class="px-4 py-3 whitespace-nowrap">{{ formatDate(referral.bound_at, locale) }}</td>
      <td class="px-4 py-3">
        <RouterLink :to="`/admin/partners/${referral.partner_id}`" class="font-mono underline underline-offset-2">{{ referral.partner_id }}</RouterLink>
      </td>
      <td class="px-4 py-3 font-mono">{{ referral.stripe_customer }}</td>
      <td class="px-4 py-3">{{ t(`referralSource.${referral.source}`) }}</td>
      <td class="px-4 py-3">{{ referral.blocked_reason ? reasonText(referral.blocked_reason) : '' }}</td>
      <td class="px-4 py-3 text-right">
        <BaseButton v-if="referral.blocked_reason" size="sm" variant="secondary" :disabled="!!busyId" :loading="busyId === referral.id" @click="unblock(referral)">
          {{ t('admin.referrals.unblock') }}
        </BaseButton>
      </td>
    </tr>
  </AdminTable>
  <div v-if="list.hasMore() && !list.failed.value" class="mt-6">
    <BaseButton variant="secondary" :loading="list.loading.value" @click="list.load">{{ t('common.loadMore') }}</BaseButton>
  </div>
</template>
