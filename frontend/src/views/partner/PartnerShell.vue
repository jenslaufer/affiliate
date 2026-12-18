<script setup>
// The signed-in partner's frame: navigation, identity and logout around the partner views.
import { computed } from 'vue'
import { partnerSections } from '../navSections.js'
import { useAuthStore } from '../../stores/auth.js'
import { useMeStore } from '../../stores/me.js'
import AppLayout from '../../components/AppLayout.vue'

const auth = useAuthStore()
const me = useMeStore()

const sections = computed(() => partnerSections(me))
const email = computed(() => me.me?.partner?.email ?? '')

function logout() {
  auth.signOut()
}
</script>

<template>
  <AppLayout :sections="sections" :email="email" @logout="logout" />
</template>
