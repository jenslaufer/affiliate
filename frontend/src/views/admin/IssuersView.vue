<script setup>
// Issuers of credit notes: a list, and one form that creates or edits.
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage } from '../../api/errors.js'
import { useBusy } from '../../composables/useBusy.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'

const { t, te } = useI18n()
const issuers = ref([])
const state = ref('loading') // loading | ready | error

async function load() {
  state.value = 'loading'
  const { data, error } = await api.GET('/v1/admin/issuers')
  if (error) state.value = 'error'
  else {
    issuers.value = data
    state.value = 'ready'
  }
}
onMounted(load)

const FIELDS = ['legal_name', 'address_line1', 'address_line2', 'postal_code', 'city', 'country', 'vat_id', 'tax_number', 'credit_note_prefix']
const REQUIRED = ['legal_name', 'address_line1', 'postal_code', 'city', 'country', 'credit_note_prefix']
const blank = () => Object.fromEntries(FIELDS.map((k) => [k, '']))
const form = reactive(blank())
const editing = ref('') // id of the issuer in the form, empty for a new one
const errors = ref({})
const { busy, run } = useBusy()

function fill(issuer) {
  Object.assign(form, blank(), issuer)
  editing.value = issuer?.id ?? ''
  errors.value = {}
}

function bodyOrErrors() {
  const body = {}
  const found = {}
  for (const key of FIELDS) {
    const value = String(form[key] ?? '').trim()
    if (value) body[key] = key === 'country' ? value.toUpperCase() : value
    else if (REQUIRED.includes(key)) found[key] = t('admin.issuers.required')
  }
  if (body.country && !/^[A-Z]{2}$/.test(body.country)) found.country = t('admin.issuers.invalidCountry')
  return { body, found }
}

async function save() {
  const { body, found } = bodyOrErrors()
  errors.value = found
  if (Object.keys(found).length) return
  await run(async () => {
    const id = editing.value
    const { data, error } = id
      ? await api.PUT('/v1/admin/issuers/{id}', { params: { path: { id } }, body })
      : await api.POST('/v1/admin/issuers', { body })
    if (error) {
      errors.value = { form: errorMessage(error, t, te) }
      return
    }
    issuers.value = id ? issuers.value.map((i) => (i.id === id ? data : i)) : [...issuers.value, data]
    fill(null)
  })
}

const columns = [
  { label: t('admin.issuers.legalName'), skeleton: 'w-32' },
  { label: t('admin.issuers.country'), skeleton: 'w-10' },
  { label: t('admin.issuers.prefix'), skeleton: 'w-16' },
  { label: '' },
]
</script>

<template>
  <PageHeader :title="t('admin.issuers.title')" :context="t('admin.issuers.context')" />
  <LoadError v-if="state === 'error'" class="mb-8" :text="t('admin.issuers.loadFailed')" @retry="load" />
  <AdminTable
    v-else
    class="mb-12"
    :columns="columns"
    :loading="state === 'loading'"
    :empty="issuers.length === 0"
    :empty-text="t('admin.issuers.empty')"
  >
    <tr v-for="i in issuers" :key="i.id" class="border-b border-border">
      <td class="px-4 py-3">{{ i.legal_name }}</td>
      <td class="px-4 py-3 font-mono">{{ i.country }}</td>
      <td class="px-4 py-3 font-mono">{{ i.credit_note_prefix }}</td>
      <td class="px-4 py-3 text-right">
        <BaseButton size="sm" variant="secondary" :disabled="busy" @click="fill(i)">{{ t('common.edit') }}</BaseButton>
      </td>
    </tr>
  </AdminTable>

  <form data-form="issuer" class="grid max-w-xl gap-5" novalidate @submit.prevent="save">
    <h2 class="text-lg font-semibold tracking-tight">{{ t(editing ? 'admin.issuers.editTitle' : 'admin.issuers.newTitle') }}</h2>
    <BaseInput v-model="form.legal_name" :label="t('admin.issuers.legalName')" :error="errors.legal_name" required />
    <BaseInput v-model="form.address_line1" :label="t('admin.issuers.address1')" :error="errors.address_line1" required />
    <BaseInput v-model="form.address_line2" :label="t('admin.issuers.address2')" />
    <BaseInput v-model="form.postal_code" :label="t('admin.issuers.postalCode')" :error="errors.postal_code" required />
    <BaseInput v-model="form.city" :label="t('admin.issuers.city')" :error="errors.city" required />
    <BaseInput v-model="form.country" :label="t('admin.issuers.country')" :hint="t('admin.issuers.countryHint')" :error="errors.country" mono required />
    <BaseInput v-model="form.vat_id" :label="t('admin.issuers.vatId')" mono />
    <BaseInput v-model="form.tax_number" :label="t('admin.issuers.taxNumber')" mono />
    <BaseInput v-model="form.credit_note_prefix" :label="t('admin.issuers.prefix')" :error="errors.credit_note_prefix" mono required />
    <p v-if="errors.form" role="alert" class="text-sm text-danger">{{ errors.form }}</p>
    <div class="flex flex-wrap gap-2">
      <BaseButton type="submit" :loading="busy">{{ t(editing ? 'common.save' : 'admin.issuers.create') }}</BaseButton>
      <BaseButton v-if="editing" variant="secondary" :disabled="busy" @click="fill(null)">{{ t('common.cancel') }}</BaseButton>
    </div>
  </form>
</template>
