import { ref } from 'vue'

/** Runs one async action at a time; `busy` drives the submit button. */
export function useBusy() {
  const busy = ref(false)
  async function run(action) {
    if (busy.value) return undefined
    busy.value = true
    try {
      return await action()
    } finally {
      busy.value = false
    }
  }
  return { busy, run }
}
