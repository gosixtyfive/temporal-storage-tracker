import type { Item } from '~/utils/api'
import type { PollerOptions } from '~/composables/usePoller'

/** Polls GET /api/items (see usePoller for the polling rules). */
export function usePolledItems(options: PollerOptions<Item[]> = {}) {
  const api = useApi()
  const { data: items, error, refresh } = usePoller(() => api.listItems(), options)

  /** Replaces one item in place, for example with an Update's response. */
  function replace(item: Item) {
    if (items.value) {
      items.value = items.value.map(it => (it.id === item.id ? item : it))
    }
  }

  return { items, error, refresh, replace }
}
