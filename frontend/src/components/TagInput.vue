<script setup>
// A list of short strings: Enter (or leaving the field) adds, the x on a chip removes.
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { XMarkIcon } from '@heroicons/vue/16/solid'
import BaseInput from './BaseInput.vue'
import Chip from './Chip.vue'

const props = defineProps({
  modelValue: { type: Array, default: () => [] },
  label: String,
  hint: String,
  error: String,
  mono: Boolean,
})
const emit = defineEmits(['update:modelValue'])
const { t } = useI18n()
const draft = ref('')

function commit() {
  const value = draft.value.trim()
  draft.value = ''
  if (value && !props.modelValue.includes(value)) emit('update:modelValue', [...props.modelValue, value])
}
const remove = (tag) => emit('update:modelValue', props.modelValue.filter((x) => x !== tag))
</script>

<template>
  <div class="grid gap-2">
    <BaseInput v-model="draft" :label="label" :hint="hint" :error="error" :mono="mono" @keydown.enter.prevent="$event.isComposing || commit()" @focusout="commit" />
    <ul v-if="modelValue.length" :aria-label="label" class="flex flex-wrap gap-2">
      <li v-for="tag in modelValue" :key="tag">
        <Chip :class="['inline-flex items-center gap-1', mono && 'font-mono']">
          <span class="truncate">{{ tag }}</span>
          <button type="button" class="inline-flex items-center rounded-full focus-visible:outline-2 focus-visible:outline-link" @click="remove(tag)">
            <XMarkIcon class="size-3.5" aria-hidden="true" />
            <span class="sr-only">{{ t('admin.tags.remove', { name: tag }) }}</span>
          </button>
        </Chip>
      </li>
    </ul>
  </div>
</template>
