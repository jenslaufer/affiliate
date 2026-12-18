<script setup>
// A read-only value with a button that copies it.
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { useToastStore } from '../stores/toast.js'
import BaseButton from './BaseButton.vue'
import { fieldClasses } from './field.js'

const props = defineProps({
  value: { type: String, required: true },
  label: { type: String, required: true },
})

const { t } = useI18n()
const toast = useToastStore()
const id = useId()

async function copy() {
  try {
    await navigator.clipboard.writeText(props.value)
    toast.add('success', t('copy.done', { label: props.label }))
  } catch {
    toast.add('error', t('copy.failed'))
  }
}
</script>

<template>
  <div class="grid gap-1">
    <label :for="id" class="text-sm font-medium">{{ label }}</label>
    <div class="flex gap-2">
      <input
        :id="id"
        :value="value"
        readonly
        :class="[fieldClasses(false), 'min-h-11 min-w-0 flex-1 px-3.5 py-2 font-mono text-sm']"
        @focus="$event.target.select()"
      />
      <BaseButton variant="secondary" @click="copy">{{ t('copy.action') }}</BaseButton>
    </div>
  </div>
</template>
