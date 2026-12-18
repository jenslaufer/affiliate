<!-- Copied from launch-kit frontend dc53580; keep in sync by hand.
     Adapted: the tenant label is gone. -->
<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Bars3Icon } from '@heroicons/vue/24/outline'

// Phone only (< 48rem): menu button and brand. On wider screens the
// sidebar is always visible and each page shows its own title.
defineProps({ open: Boolean })
defineEmits(['toggle-sidebar'])

const { t } = useI18n()

const menuButton = ref(null)
defineExpose({ focusMenu: () => menuButton.value?.focus() })
</script>

<template>
  <header class="sticky top-0 z-30 flex h-14 shrink-0 items-center gap-2 border-b border-border bg-bg pr-3 pl-1 md:hidden">
    <button
      ref="menuButton"
      type="button"
      :aria-label="t('shell.openNav')"
      :aria-expanded="open ? 'true' : 'false'"
      aria-controls="app-sidebar"
      class="grid size-11 shrink-0 place-items-center rounded-(--radius) text-text transition-colors duration-150 hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary motion-reduce:transition-none"
      @click="$emit('toggle-sidebar')"
    >
      <Bars3Icon class="size-6" aria-hidden="true" />
    </button>
    <span class="font-semibold tracking-tight">{{ t('shell.brand') }}</span>
  </header>
</template>
