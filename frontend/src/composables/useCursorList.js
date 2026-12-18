import { ref } from 'vue'

/**
 * A list read page by page through `next_cursor`.
 * @param {(cursor?: string) => Promise<{data?: {items: any[], next_cursor?: string}, error?: object}>} fetchPage
 */
export function useCursorList(fetchPage) {
  const items = ref([])
  const next = ref(undefined)
  const loading = ref(false)
  const failed = ref(false)
  const loaded = ref(false)
  let epoch = 0 // bumped by reset(); a response of an older epoch is dropped

  /** Loads the first page, or the next one; after a failure it repeats the same page. */
  async function load() {
    if (loading.value) return
    loading.value = true
    failed.value = false
    const mine = epoch
    let result
    try {
      result = await fetchPage(next.value)
    } catch {
      result = { error: true } // openapi-fetch rethrows network errors
    }
    if (mine !== epoch) return
    loading.value = false
    if (result.error) {
      failed.value = true
      return
    }
    items.value.push(...result.data.items)
    next.value = result.data.next_cursor
    loaded.value = true
  }

  /** Empties the list, e.g. after a filter change or an action; call load() for the first page again. */
  function reset() {
    epoch++
    items.value = []
    next.value = undefined
    loading.value = false
    failed.value = false
    loaded.value = false
  }

  return { reset, items, loading, failed, loaded, hasMore: () => next.value != null, load }
}
