<template>
  <section v-if="capacity" class="workspace-capacity card" :aria-label="t('usage.workspaceUsed')">
    <div class="capacity-content">
      <span class="workspace-used">
        <i class="material-symbols" aria-hidden="true">storage</i>
        <span class="workspace-used-label">{{ t('usage.workspaceUsed') }}</span>
        <strong>{{ capacity.usedBytes == null ? '—' : size(capacity.usedBytes) }}</strong>
      </span>
      <UsageMeter v-if="meter" class="capacity-meter" :amount="meter.total - meter.free" :total="meter.total" :label="meter.label">
        <template #caption>{{ meter.label }}</template>
      </UsageMeter>
      <strong v-if="meter" class="capacity-available">{{ t('usage.availableSize', { size: size(meter.free) }) }}</strong>
    </div>
  </section>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useI18n } from '@/i18n/index.ts';
import { state } from '@/store/index.ts';
import { getHumanReadableFilesize as size } from '@/utils/filesizes.js';
import { workspaceApi } from '@/utils/workspaces.js';
import UsageMeter from '@/components/settings/UsageMeter.vue';

const { t } = useI18n();
const capacity = ref(null);
let request;
let timer;

const meter = computed(() => {
  const data = capacity.value;
  if (!data) return null;
  const { quota, diskKnown, diskTotal, diskFree } = data;
  if (quota && (!diskKnown || quota.freeBytes <= diskFree)) {
    return { label: t('usage.uploadQuota'), total: quota.limitBytes, free: quota.freeBytes };
  }
  if (diskKnown && diskTotal > 0) {
    return { label: t('usage.sharedDisk'), total: diskTotal, free: Math.min(diskFree, diskTotal) };
  }
  return null;
});

async function refresh() {
  request?.abort();
  const controller = new AbortController();
  request = controller;
  try {
    const next = await workspaceApi.capacity(controller.signal);
    if (!controller.signal.aborted) capacity.value = next;
  } catch {
    if (!controller.signal.aborted) capacity.value = null;
  }
}

watch(() => state.reload, (reload) => {
  if (reload) void refresh();
}, { flush: 'sync' });

onMounted(() => {
  void refresh();
  timer = window.setInterval(() => {
    if (!document.hidden) void refresh();
  }, 60000);
});

onUnmounted(() => {
  window.clearInterval(timer);
  request?.abort();
});
</script>

<style scoped>
.workspace-capacity {
  container: workspace-usage / inline-size;
  display: flex;
  align-items: center;
  box-sizing: border-box;
  min-height: 3rem;
  margin: 0;
  padding: .25rem var(--listing-col-gap) .25rem .85rem;
  border: 1px solid var(--divider);
  font-size: .9em;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;
}

.capacity-content {
  display: grid;
  flex: 1;
  align-items: center;
  grid-template-columns: minmax(10.5rem, 1fr) minmax(0, 3fr) minmax(10.5rem, 1fr);
  gap: .25rem 1rem;
  min-width: 0;
}

.workspace-used {
  display: flex;
  align-items: center;
  gap: .45em;
  min-width: 0;
}

.workspace-used-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.workspace-used i,
.workspace-used strong,
.capacity-available {
  flex: none;
  white-space: nowrap;
}

.workspace-used i {
  color: var(--primaryColor);
  font-size: 1.3em;
}

.capacity-meter {
  grid-area: 1 / 2;
  justify-self: center;
  width: min(100%, 38rem);
}

.capacity-meter :deep(.usage-meter-track) {
  height: .375rem;
  margin-top: .2rem;
}

.capacity-available {
  grid-area: 1 / 3;
  justify-self: end;
}

@container workspace-usage (width < 42rem) {
  .capacity-content {
    grid-template-columns: minmax(0, 1fr) max-content;
  }

  .capacity-available {
    grid-area: 1 / 2;
  }

  .capacity-meter {
    grid-area: 2 / 1 / 3 / -1;
    width: 100%;
  }
}

@media (width <= 768px) {
  .workspace-capacity {
    padding-inline: .85rem;
  }
}
</style>
