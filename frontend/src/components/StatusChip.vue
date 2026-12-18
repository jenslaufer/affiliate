<script setup>
// The status of a ledger entry as a StatusBadge.
import { useI18n } from 'vue-i18n'
import StatusBadge from './StatusBadge.vue'

defineProps({
  status: {
    type: String,
    required: true,
    validator: (s) => ['pending', 'payable', 'in_payout', 'paid', 'blocked'].includes(s),
  },
})

const TONES = { pending: 'neutral', payable: 'success', in_payout: 'warning', paid: 'success', blocked: 'danger' }
const { t } = useI18n()
</script>

<template>
  <StatusBadge :tone="TONES[status]">{{ t(`entryStatus.${status}`) }}</StatusBadge>
</template>
