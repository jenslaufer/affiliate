import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { api } from '../api/client.js'

/** The signed-in partner (`GET /v1/me`). The backend creates it on the first call. */
export const useMeStore = defineStore('me', () => {
  const me = ref(null)
  const isAdmin = computed(() => me.value?.is_admin === true)
  const partnerStatus = computed(() => me.value?.partner?.status ?? 'none')

  /** Throws the problem body when the call fails. */
  async function load() {
    const { data, error } = await api.GET('/v1/me')
    if (error) throw error
    me.value = data
  }

  return { me, isAdmin, partnerStatus, load }
})
