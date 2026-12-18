<script setup>
// The admin's program switcher, shown in the admin shell toolbar. It scopes the
// list views (partners, products, payouts) to one program, or all. Hidden when
// the instance runs a single program, where there is nothing to switch between.
import { onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { programs, selected, setSelected, ensurePrograms } from '../stores/programFilter.js'
import BaseSelect from './BaseSelect.vue'

const { t } = useI18n()
onMounted(() => ensurePrograms().catch(() => {}))
</script>

<template>
  <div v-if="programs.length > 1" class="mb-6 max-w-xs">
    <BaseSelect :model-value="selected" :label="t('admin.program.label')" @update:model-value="setSelected">
      <option value="">{{ t('admin.program.all') }}</option>
      <option v-for="p in programs" :key="p.id" :value="p.slug">{{ p.name }}</option>
    </BaseSelect>
  </div>
</template>
