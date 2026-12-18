<script setup>
// The admin area frame: navigation, identity and logout around the admin views.
import { computed } from 'vue'
import { adminSections } from '../navSections.js'
import { useAuthStore } from '../../stores/auth.js'
import { useMeStore } from '../../stores/me.js'
import AppLayout from '../../components/AppLayout.vue'
import ProgramSwitcher from '../../components/ProgramSwitcher.vue'

const auth = useAuthStore()
const me = useMeStore()

const sections = computed(() => adminSections(me))
const email = computed(() => me.me?.partner?.email ?? '')

function logout() {
  auth.signOut()
}
</script>

<template>
  <AppLayout :sections="sections" :email="email" @logout="logout">
    <template #toolbar><ProgramSwitcher /></template>
  </AppLayout>
</template>
