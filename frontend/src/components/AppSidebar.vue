<!-- Copied from launch-kit frontend dc53580; keep in sync by hand.
     Adapted: navigation comes in as a prop; the tenant switcher, build commits and auth store are gone. -->
<script setup>
import { nextTick, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Cog6ToothIcon, ArrowRightStartOnRectangleIcon, XMarkIcon } from '@heroicons/vue/24/outline'

// The sidebar on the page background. Below 48rem it is the
// drawer that AppLayout opens through `open`.
// sections: [{ key, items: [{ key, to, icon }] }]; labels are nav.<key>.
const props = defineProps({
  open: Boolean,
  sections: { type: Array, default: () => [] },
  email: { type: String, default: '' },
})
const emit = defineEmits(['close', 'logout'])

const { t } = useI18n()
const route = useRoute()

// A list item stays marked on its detail pages (/partners/:id).
const isActive = (path) => route.path === path || route.path.startsWith(`${path}/`)

const itemClass = (active) => [
  'relative flex min-h-9 items-center gap-3 rounded-md px-3 text-sm max-md:min-h-11 max-md:text-base',
  'transition-colors duration-150 hover:bg-surface hover:text-text motion-reduce:transition-none',
  'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary',
  active
    ? 'font-semibold text-text before:absolute before:top-1/2 before:-left-3 before:h-4 before:w-[3px] before:-translate-y-1/2 before:rounded-r-sm before:bg-primary'
    : 'text-muted',
]

// Opening the drawer moves focus into it; AppLayout returns it on close.
const closeButton = ref(null)
watch(
  () => props.open,
  async (open) => {
    if (!open) return
    await nextTick()
    closeButton.value?.focus()
  },
)
</script>

<template>
  <aside
    id="app-sidebar"
    :aria-label="t('shell.sidebar')"
    :class="[
      'flex w-60 shrink-0 flex-col overflow-y-auto border-r border-border bg-bg px-3 pt-5 pb-4',
      'max-md:fixed max-md:inset-y-0 max-md:left-0 max-md:z-50 max-md:w-[min(20rem,86%)] max-md:pt-2',
      'max-md:motion-safe:transition-[translate,visibility] max-md:duration-300 max-md:ease-[cubic-bezier(0.32,0.72,0,1)]',
      open ? 'max-md:shadow-overlay' : 'max-md:invisible max-md:-translate-x-full',
    ]"
  >
    <div class="flex items-center gap-1 pb-6 max-md:pt-2">
      <span class="px-2 font-semibold tracking-tight">{{ t('shell.brand') }}</span>
      <button
        ref="closeButton"
        type="button"
        :aria-label="t('shell.closeNav')"
        class="ml-auto grid size-11 shrink-0 place-items-center rounded-(--radius) text-text hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary md:hidden"
        @click="emit('close')"
      >
        <XMarkIcon class="size-5" aria-hidden="true" />
      </button>
    </div>

    <nav class="grid flex-1 content-start gap-6" :aria-label="t('shell.sections')">
      <div v-for="section in sections" :key="section.key">
        <p :id="`nav-${section.key}`" class="px-3 pb-2 text-xs font-semibold tracking-widest text-muted uppercase">
          {{ t(`nav.${section.key}`) }}
        </p>
        <ul :aria-labelledby="`nav-${section.key}`" class="grid gap-px">
          <li v-for="item in section.items" :key="item.to">
            <RouterLink
              :to="item.to"
              :aria-current="isActive(item.to) ? 'page' : undefined"
              :class="itemClass(isActive(item.to))"
              @click="emit('close')"
            >
              <component :is="item.icon" class="size-5 shrink-0 text-muted" aria-hidden="true" />
              <span class="truncate">{{ t(`nav.${item.key}`) }}</span>
            </RouterLink>
          </li>
        </ul>
      </div>
    </nav>

    <div class="mt-8 grid gap-px border-t border-border pt-4">
      <p v-if="email" data-testid="who" class="px-3 pb-3 text-sm font-medium leading-snug break-all">{{ email }}</p>
      <RouterLink
        to="/settings"
        :aria-current="isActive('/settings') ? 'page' : undefined"
        :class="itemClass(isActive('/settings'))"
        @click="emit('close')"
      >
        <Cog6ToothIcon class="size-5 shrink-0 text-muted" aria-hidden="true" />
        <span class="truncate">{{ t('nav.settings') }}</span>
      </RouterLink>
      <button type="button" :class="[itemClass(false), 'w-full text-left']" @click="emit('logout')">
        <ArrowRightStartOnRectangleIcon class="size-5 shrink-0 text-muted" aria-hidden="true" />
        <span class="truncate">{{ t('nav.signOut') }}</span>
      </button>
    </div>
  </aside>
</template>
