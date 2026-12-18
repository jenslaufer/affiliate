// The admin's program switcher. One trusted admin manages every program; this
// holds the program list and the one currently selected in the switcher. List
// views add `program` to their query from programQuery; an empty selection means
// "all programs" (the backend then returns every program's rows).
//
// A plain reactive module, not a Pinia store: the list views read it without a
// Pinia instance, and it survives navigation between admin views.
import { computed, ref } from 'vue'
import { api } from '../api/client.js'

const KEY = 'admin.program'
const read = () => {
  try {
    return localStorage.getItem(KEY) ?? ''
  } catch {
    return '' // storage blocked (private mode)
  }
}

export const programs = ref([])
export const selected = ref(read()) // slug, or '' for all programs
export const loaded = ref(false)
let inflight = null

/** Sets the switcher selection and remembers it across reloads. */
export function setSelected(slug) {
  selected.value = slug || ''
  try {
    if (slug) localStorage.setItem(KEY, slug)
    else localStorage.removeItem(KEY)
  } catch {
    /* storage blocked */
  }
}

/** Fetches the program list and drops a selection no program matches any more. */
export async function loadPrograms() {
  const { data, error } = await api.GET('/v1/admin/programs')
  if (error) throw error
  programs.value = data
  loaded.value = true
  if (selected.value && !data.some((p) => p.slug === selected.value)) setSelected('')
  return data
}

/** Loads the list once; concurrent callers share the request. Retries after a failure. */
export function ensurePrograms() {
  if (loaded.value) return Promise.resolve(programs.value)
  inflight ??= loadPrograms().finally(() => {
    inflight = null
  })
  return inflight
}

/** Query fragment for list endpoints: `{ program }` when one is selected, else `{}`. */
export const programQuery = computed(() => (selected.value ? { program: selected.value } : {}))
