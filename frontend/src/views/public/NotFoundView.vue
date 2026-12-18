<script setup>
// Any path no route claims.
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
</script>

<template>
  <main class="mx-auto max-w-md p-6">
    <h1 class="mb-3 text-xl font-semibold tracking-tight">{{ t('notFound.title') }}</h1>
    <RouterLink to="/" class="underline underline-offset-2">{{ t('notFound.home') }}</RouterLink>
  </main>
</template>
