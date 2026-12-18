<script setup>
// Shown when the first /v1/me request fails: what failed, and a retry for the page asked for.
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { safePath } from '../../auth/oidc.js'
import LoadError from '../../components/LoadError.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const retry = () => router.replace(safePath(route.query.to))
</script>

<template>
  <main class="mx-auto max-w-md p-6">
    <LoadError :text="t('startup.failed')" @retry="retry" />
  </main>
</template>
