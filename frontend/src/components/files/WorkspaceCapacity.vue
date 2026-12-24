<template>
  <section v-if="capacity" class="workspace-capacity card" :aria-label="t('usage.workspaceUsed')">
    <div class="capacity-content">
      <span class="workspace-used">
        <i class="material-symbols" aria-hidden="true">storage</i>
        <span class="workspace-used-label">{{ t('usage.workspaceUsed') }}</span>
        <strong>{{ capacity.usedBytes == null ? '—' : size(capacity.usedBytes) }}</strong>
      </span>
      <UsageMeter
        v-if="showMeter"
        class="capacity-meter"
        :amount="capacity.usedBytes"
        :total="meterTotal"
        :label="meterLabel"
        :show-amount="false"
      >
        <template #caption>{{ meterLabel }}</template>
      </UsageMeter>
      <span v-else-if="quotaLabel" class="capacity-meter">{{ quotaLabel }}</span>
      <strong class="capacity-available">{{ availableLabel }}</strong>
    </div>
  </section>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { useI18n } from '@/i18n/index.ts';
import { state } from '@/store/index.ts';
import { eventBus } from '@/store/eventBus.ts';
import { getHumanReadableFilesize as size } from '@/utils/filesizes.js';
import { workspaceApi } from '@/utils/workspaces.js';
import UsageMeter from '@/components/settings/UsageMeter.vue';

const { t } = useI18n();
const route = useRoute();
const workspace = computed(() => {
  const id = route.query.workspace;
  return typeof id === 'string' && id ? id : 'personal';
});
const capacity = ref(null);
let request;
let timer;

const quotaLabel = computed(() => capacity.value?.limitBytes > 0
  ? t('usage.workspaceQuotaLimit', { size: size(capacity.value.limitBytes) })
  : '');
const meterTotal = computed(() => capacity.value?.limitBytes || capacity.value?.diskTotal || 0);
const meterLabel = computed(() => quotaLabel.value || t('usage.diskRatio'));
const showMeter = computed(() => meterTotal.value > 0 && capacity.value?.usedBytes != null);
const availableLabel = computed(() => {
  if (!quotaLabel.value) {
    return capacity.value?.diskTotal > 0
      ? t('usage.workspaceDiskTotal', { size: size(capacity.value.diskTotal) })
      : t('usage.workspaceQuotaUnset');
  }
  if (!showMeter.value) return t('usage.workspaceUsagePending');
  const remaining = Math.max(0, capacity.value.limitBytes - capacity.value.usedBytes);
  return t('usage.workspaceQuotaRemaining', { size: size(remaining) });
});

async function refresh() {
  request?.abort();
  const controller = new AbortController();
  request = controller;
  try {
    const next = await workspaceApi.capacity(workspace.value, controller.signal);
    if (!controller.signal.aborted) capacity.value = next;
  } catch {
    if (!controller.signal.aborted) capacity.value = null;
  }
}

watch(workspace, () => {
  capacity.value = null;
  void refresh();
}, { immediate: true });

watch(() => state.reload, (reload) => {
  if (reload) void refresh();
}, { flush: 'sync' });

onMounted(() => {
  eventBus.on('workspacePoliciesChanged', refresh);
  timer = window.setInterval(() => {
    if (!document.hidden) void refresh();
  }, 60000);
});

onUnmounted(() => {
  eventBus.off('workspacePoliciesChanged', refresh);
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
