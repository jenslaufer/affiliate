<script setup>
// An amount in the UI language; a negative one is also marked by its sign.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { formatMoney } from '../utils/money.js'

const props = defineProps({
  money: { type: Object, required: true }, // { amount, currency }
})

const { locale } = useI18n()
const text = computed(() => formatMoney(props.money, locale.value))
</script>

<template>
  <span :class="['tabular-nums whitespace-nowrap', money.amount < 0 && 'text-danger']">{{ text }}</span>
</template>
