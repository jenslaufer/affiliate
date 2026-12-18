<script setup>
// Where an applicant waits, or learns the decision. A rejection is final here:
// the backend accepts no second application.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useMeStore } from '../../stores/me.js'
import EmptyState from '../../components/EmptyState.vue'

const { t } = useI18n()
const status = computed(() => useMeStore().partnerStatus)
</script>

<template>
  <main class="mx-auto max-w-2xl px-5 py-12 text-text">
    <EmptyState :title="t(`status.${status}.title`)" :text="t(`status.${status}.text`)" />
  </main>
</template>
