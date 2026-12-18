<script setup>
// Programs (tenants): a list, and one form that creates or edits. A program
// carries its own hosts, Launch Kit OIDC client, terms and branding. Saving
// refreshes the switcher list so a new program appears there at once.
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../../api/client.js'
import { errorMessage } from '../../api/errors.js'
import { useBusy } from '../../composables/useBusy.js'
import { programs as switcherPrograms, loadPrograms } from '../../stores/programFilter.js'
import PageHeader from '../../components/PageHeader.vue'
import AdminTable from '../../components/AdminTable.vue'
import LoadError from '../../components/LoadError.vue'
import BaseButton from '../../components/BaseButton.vue'
import BaseInput from '../../components/BaseInput.vue'
import BaseTextarea from '../../components/BaseTextarea.vue'
import BaseSelect from '../../components/BaseSelect.vue'
import TagInput from '../../components/TagInput.vue'

const { t, te } = useI18n()
const FONTS = ['system', 'fredoka']
const SLUG = /^[a-z0-9][a-z0-9-]{0,63}$/
const HEX = /^#[0-9a-f]{6}$/i
const HTTPS = /^https:\/\/.+/
const programs = ref([])
const state = ref('loading') // loading | ready | error

async function load() {
  state.value = 'loading'
  const { data, error } = await api.GET('/v1/admin/programs')
  if (error) state.value = 'error'
  else {
    programs.value = data
    switcherPrograms.value = data
    state.value = 'ready'
  }
}
onMounted(load)

const blank = () => ({
  slug: '', name: '', hosts: [], oidc_issuer: '', oidc_jwks_uri: '', oidc_client_id: '', oidc_audience: '',
  terms_version: '', terms_text: '', primary_color: '', background_color: '', text_color: '', logo_url: '', font: 'system',
})
const form = reactive(blank())
const editing = ref('') // id of the program in the form, empty for a new one
const errors = ref({})
const { busy, run } = useBusy()

function fill(program) {
  Object.assign(form, blank())
  if (program) {
    Object.assign(form, {
      slug: program.slug, name: program.name, hosts: [...program.hosts], oidc_issuer: program.oidc.issuer,
      oidc_jwks_uri: program.oidc_jwks_uri ?? '', oidc_client_id: program.oidc.client_id, oidc_audience: program.oidc.audience,
      terms_version: program.terms_version, terms_text: program.terms_text ?? '', font: program.branding.font,
      primary_color: program.branding.primary_color ?? '', background_color: program.branding.background_color ?? '',
      text_color: program.branding.text_color ?? '', logo_url: program.branding.logo_url ?? '',
    })
  }
  editing.value = program?.id ?? ''
  errors.value = {}
}

function bodyOrErrors() {
  const found = {}
  const s = (k) => String(form[k] ?? '').trim()
  if (!SLUG.test(s('slug'))) found.slug = t('admin.programs.invalidSlug')
  for (const k of ['name', 'oidc_client_id', 'oidc_audience', 'terms_version']) if (!s(k)) found[k] = t('admin.programs.required')
  for (const k of ['oidc_issuer', 'oidc_jwks_uri']) if (!HTTPS.test(s(k))) found[k] = t('admin.programs.invalidUrl')
  if (!form.hosts.length) found.hosts = t('admin.programs.required')
  if (s('logo_url') && !HTTPS.test(s('logo_url'))) found.logo_url = t('admin.programs.invalidUrl')
  for (const k of ['primary_color', 'background_color', 'text_color']) if (s(k) && !HEX.test(s(k))) found[k] = t('admin.programs.invalidColor')
  const branding = { font: form.font }
  for (const k of ['logo_url', 'primary_color', 'background_color', 'text_color']) if (s(k)) branding[k] = s(k)
  const body = {
    slug: s('slug'), name: s('name'), hosts: form.hosts, oidc_issuer: s('oidc_issuer'), oidc_jwks_uri: s('oidc_jwks_uri'),
    oidc_client_id: s('oidc_client_id'), oidc_audience: s('oidc_audience'), terms_version: s('terms_version'), branding,
  }
  if (s('terms_text')) body.terms_text = s('terms_text')
  return { body, found }
}

async function save() {
  const { body, found } = bodyOrErrors()
  errors.value = found
  if (Object.keys(found).length) return
  await run(async () => {
    const id = editing.value
    const { data, error } = id
      ? await api.PUT('/v1/admin/programs/{id}', { params: { path: { id } }, body })
      : await api.POST('/v1/admin/programs', { body })
    if (error) {
      errors.value = { form: errorMessage(error, t, te) }
      return
    }
    programs.value = id ? programs.value.map((p) => (p.id === id ? data : p)) : [...programs.value, data]
    await loadPrograms().catch(() => {}) // refresh the switcher list
    fill(null)
  })
}

const columns = [
  { label: t('admin.programs.name'), skeleton: 'w-32' },
  { label: t('admin.programs.slug'), skeleton: 'w-20' },
  { label: t('admin.programs.hosts'), skeleton: 'w-40' },
  { label: '' },
]
</script>

<template>
  <PageHeader :title="t('admin.programs.title')" :context="t('admin.programs.context')" />
  <LoadError v-if="state === 'error'" class="mb-8" :text="t('admin.programs.loadFailed')" @retry="load" />
  <AdminTable
    v-else
    class="mb-12"
    :columns="columns"
    :loading="state === 'loading'"
    :empty="programs.length === 0"
    :empty-text="t('admin.programs.empty')"
  >
    <tr v-for="p in programs" :key="p.id" class="border-b border-border">
      <td class="px-4 py-3">{{ p.name }}</td>
      <td class="px-4 py-3 font-mono">{{ p.slug }}</td>
      <td class="px-4 py-3 font-mono">{{ p.hosts.join(', ') }}</td>
      <td class="px-4 py-3 text-right">
        <BaseButton size="sm" variant="secondary" :disabled="busy" @click="fill(p)">{{ t('common.edit') }}</BaseButton>
      </td>
    </tr>
  </AdminTable>

  <form data-form="program" class="grid max-w-xl gap-5" novalidate @submit.prevent="save">
    <h2 class="text-lg font-semibold tracking-tight">{{ t(editing ? 'admin.programs.editTitle' : 'admin.programs.newTitle') }}</h2>
    <BaseInput v-model="form.slug" :label="t('admin.programs.slug')" :hint="t('admin.programs.slugHint')" :error="errors.slug" :disabled="!!editing" mono required />
    <BaseInput v-model="form.name" :label="t('admin.programs.name')" :error="errors.name" required />
    <TagInput v-model="form.hosts" :label="t('admin.programs.hosts')" :hint="t('admin.programs.hostsHint')" :error="errors.hosts" mono />
    <BaseInput v-model="form.oidc_issuer" :label="t('admin.programs.oidcIssuer')" :error="errors.oidc_issuer" mono required />
    <BaseInput v-model="form.oidc_jwks_uri" :label="t('admin.programs.oidcJwksUri')" :error="errors.oidc_jwks_uri" mono required />
    <BaseInput v-model="form.oidc_client_id" :label="t('admin.programs.oidcClientId')" :error="errors.oidc_client_id" mono required />
    <BaseInput v-model="form.oidc_audience" :label="t('admin.programs.oidcAudience')" :error="errors.oidc_audience" mono required />
    <BaseInput v-model="form.terms_version" :label="t('admin.programs.termsVersion')" :error="errors.terms_version" mono required />
    <BaseTextarea v-model="form.terms_text" :label="t('admin.programs.termsText')" :rows="4" resize="y" />
    <BaseSelect v-model="form.font" :label="t('admin.programs.font')">
      <option v-for="f in FONTS" :key="f" :value="f">{{ t(`admin.programs.fonts.${f}`) }}</option>
    </BaseSelect>
    <BaseInput v-model="form.primary_color" :label="t('admin.programs.primaryColor')" :hint="t('admin.programs.colorHint')" :error="errors.primary_color" mono />
    <BaseInput v-model="form.background_color" :label="t('admin.programs.backgroundColor')" :error="errors.background_color" mono />
    <BaseInput v-model="form.text_color" :label="t('admin.programs.textColor')" :error="errors.text_color" mono />
    <BaseInput v-model="form.logo_url" :label="t('admin.programs.logoUrl')" :error="errors.logo_url" mono />
    <p v-if="errors.form" role="alert" class="text-sm text-danger">{{ errors.form }}</p>
    <div class="flex flex-wrap gap-2">
      <BaseButton type="submit" :loading="busy">{{ t(editing ? 'common.save' : 'admin.programs.create') }}</BaseButton>
      <BaseButton v-if="editing" variant="secondary" :disabled="busy" @click="fill(null)">{{ t('common.cancel') }}</BaseButton>
    </div>
  </form>
</template>
