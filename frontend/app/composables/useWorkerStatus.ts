import type { WorkerStatus } from '~/utils/api'

/**
 * Polls GET /api/worker, which asks Temporal whether a worker is serving the
 * task queue. If the API itself cannot be reached, the status is unknown.
 */
export function useWorkerStatus() {
  const api = useApi()
  const { data, error } = usePoller(() => api.getWorkerStatus())
  const status = computed<WorkerStatus | undefined>(() =>
    error.value ? { status: 'unknown', detail: 'The API cannot be reached.' } : data.value)
  return { status }
}
