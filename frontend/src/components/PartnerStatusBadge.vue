<script setup>
// The status of a partner as a StatusBadge.
import { useI18n } from 'vue-i18n'
import StatusBadge from './StatusBadge.vue'

defineProps({
  status: {
    type: String,
    required: true,
    validator: (s) => ['none', 'applied', 'active', 'suspended', 'rejected'].includes(s),
  },
})

const TONES = { none: 'neutral', applied: 'warning', active: 'success', suspended: 'danger', rejected: 'danger' }
const { t } = useI18n()
</script>

<template>
  <StatusBadge :tone="TONES[status]">{{ t(`partnerStatus.${status}`) }}</StatusBadge>
</template>
