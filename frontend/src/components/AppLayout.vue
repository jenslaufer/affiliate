<!-- Copied from launch-kit frontend dc53580; keep in sync by hand.
     Adapted: a #toolbar slot above the content, for the admin program switcher. -->
<script setup>
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import { RouterView } from 'vue-router'
import AppSidebar from './AppSidebar.vue'
import AppTopBar from './AppTopBar.vue'
import ToastContainer from './ToastContainer.vue'
import ConfirmDialog from './ConfirmDialog.vue'
import { trapTab } from './focusTrap.js'

// Navigation, identity and logout come from the shell that mounts this layout.
defineProps({
  sections: { type: Array, default: () => [] },
  email: { type: String, default: '' },
})
defineEmits(['logout'])

// Every view renders its own PageHeader and follows the theme.

// Phone drawer (< 48rem). Esc, the scrim and the close button close it;
// focus then returns to the menu button. Tab stays inside while it is open.
const drawerOpen = ref(false)
const topBar = ref(null)

async function closeDrawer() {
  if (!drawerOpen.value) return
  drawerOpen.value = false
  await nextTick()
  topBar.value?.focusMenu()
}

function toggleDrawer() {
  if (drawerOpen.value) closeDrawer()
  else drawerOpen.value = true
}

function onKeydown(e) {
  if (e.key === 'Escape') closeDrawer()
  else if (drawerOpen.value) trapTab(e, document.getElementById('app-sidebar'))
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div class="flex h-dvh overflow-hidden bg-bg text-text">
    <AppSidebar :open="drawerOpen" :sections="sections" :email="email" @close="closeDrawer" @logout="$emit('logout')" />
    <Transition
      enter-active-class="transition-opacity duration-300 motion-reduce:transition-none"
      leave-active-class="transition-opacity duration-300 motion-reduce:transition-none"
      enter-from-class="opacity-0"
      leave-to-class="opacity-0"
    >
      <div
        v-if="drawerOpen"
        data-testid="drawer-scrim"
        aria-hidden="true"
        class="fixed inset-0 z-40 bg-scrim md:hidden"
        @click="closeDrawer"
      />
    </Transition>

    <div class="flex min-w-0 flex-1 flex-col">
      <AppTopBar ref="topBar" :open="drawerOpen" @toggle-sidebar="toggleDrawer" />
      <main class="min-w-0 flex-1 overflow-y-auto">
        <div class="min-h-full bg-bg px-5 pt-6 pb-16 text-text md:px-10 md:pt-12 lg:px-16">
          <slot name="toolbar" />
          <RouterView />
        </div>
      </main>
    </div>

    <ToastContainer />
    <ConfirmDialog />
  </div>
</template>
