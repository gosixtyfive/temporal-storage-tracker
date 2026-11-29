import type { ApiError } from '~/utils/api'

export interface PollerOptions<T> {
  intervalMs?: number
  /** Called after each successful poll with the previous and new values. */
  onUpdate?: (prev: T | undefined, next: T) => void
}

/**
 * Calls fetch every intervalMs. Requests never overlap (the next one is
 * scheduled after the previous finishes), polling pauses while the tab is
 * hidden and refreshes as soon as it is visible again, and on errors the last
 * value is kept so the page does not go blank.
 */
export function usePoller<T>(fetch: () => Promise<T>, { intervalMs = 2000, onUpdate }: PollerOptions<T> = {}) {
  const data = ref<T>() as Ref<T | undefined>
  const error = ref<ApiError>()

  let timer: ReturnType<typeof setTimeout> | undefined
  let inFlight: Promise<void> | undefined
  let active = true

  async function poll() {
    try {
      const next = await fetch()
      const prev = data.value
      data.value = next
      error.value = undefined
      onUpdate?.(prev, next)
    }
    catch (err) {
      error.value = toApiError(err)
    }
  }

  /** Polls now (joining a request already in flight) and reschedules. */
  async function refresh() {
    clearTimeout(timer)
    inFlight ??= poll().finally(() => {
      inFlight = undefined
    })
    await inFlight
    schedule()
  }

  function schedule() {
    clearTimeout(timer)
    if (active && document.visibilityState === 'visible') {
      timer = setTimeout(refresh, intervalMs)
    }
  }

  function onVisibilityChange() {
    if (document.visibilityState === 'visible') {
      void refresh()
    }
    else {
      clearTimeout(timer)
    }
  }

  onMounted(() => {
    document.addEventListener('visibilitychange', onVisibilityChange)
    void refresh()
  })
  onBeforeUnmount(() => {
    active = false
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', onVisibilityChange)
  })

  return { data, error, refresh }
}
