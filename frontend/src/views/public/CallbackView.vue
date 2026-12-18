<script setup>
// The OIDC redirect target: exchanges the code, then returns to the saved path.
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { peekReturnTo, restartOnce } from '../../auth/oidc.js'
import { useAuthStore } from '../../stores/auth.js'
import LoadError from '../../components/LoadError.vue'

const { t } = useI18n()
const router = useRouter()
const auth = useAuthStore()
const failed = ref(false)

async function complete() {
  failed.value = false
  try {
    await router.replace(await auth.completeLogin(window.location.href))
  } catch (error) {
    if (error.orphan && (await restartOnce())) return
    failed.value = true
  }
}

onMounted(complete)
</script>

<template>
  <main class="mx-auto max-w-md p-6">
    <LoadError v-if="failed" :text="t('auth.failed')" @retry="auth.login(peekReturnTo())" />
    <p v-else class="text-muted" role="status">{{ t('auth.signingIn') }}</p>
  </main>
</template>
