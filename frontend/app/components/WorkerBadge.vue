<script setup lang="ts">
import type { WorkerStatus } from '~/utils/api'

// Shows whether a Temporal worker is running. While it is offline, workflows
// keep their timers in Temporal but nothing advances until a worker returns.
defineProps<{ status?: WorkerStatus }>()

const META: Record<WorkerStatus['status'], { label: string, color: 'success' | 'error' | 'neutral', icon: string, title: string }> = {
  online: { label: 'Worker online', color: 'success', icon: 'i-lucide-cpu', title: 'A Temporal worker is running the workflows.' },
  offline: { label: 'Worker offline', color: 'error', icon: 'i-lucide-power-off', title: 'No worker is running: timers still fire in Temporal, but nothing advances until a worker starts again.' },
  unknown: { label: 'Worker unknown', color: 'neutral', icon: 'i-lucide-circle-help', title: 'Temporal could not say whether a worker is running.' },
}
</script>

<template>
  <USkeleton v-if="!status" class="h-6 w-28" />
  <UBadge
    v-else
    :color="META[status.status].color"
    :icon="META[status.status].icon"
    :label="META[status.status].label"
    :title="status.detail ?? META[status.status].title"
    variant="subtle"
    size="lg"
    :aria-live="'polite'"
  />
</template>
