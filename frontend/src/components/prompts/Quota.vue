<template>
  <div class="card-content quota-prompt-content">
    <p v-if="spaceName" class="quota-source">{{ spaceName }}</p>
    <p class="quota-path">{{ actualPath ? `${source}:${actualPath}` : targetPath }}</p>
    <p v-if="!actualPath" class="quota-source">{{ source }}</p>
    <p v-if="props.username" class="quota-source">{{ props.displayName || props.username }}</p>
    <QuotaFolderBar
      class="quota-usage-bar"
      :source="source"
      :path="actualPath || targetPath"
      :enabled="enabled"
      :limit-bytes="limitBytes"
      :snapshot="snapshot"
    />
    <p v-if="loadError" role="alert">{{ loadError }}</p>

    <div class="settings-items">
      <ActivityViewerButton :href="activityViewerHref" />
    </div>
    <div class="settings-items">
      <ToggleSwitch
        class="item"
        v-model="enabled"
        :name="t('general.limit')"
        :description="t('quotas.folderDescription')"
      />
    </div>
    <div v-if="enabled">
      <ExpandDropdown
        v-model="meter"
        :options="meterOptions"
        :aria-label="t('quotas.usageCounting')"
      />
      <p v-if="indexingDisabled" class="quota-help">{{ t("quotas.indexingDisabledMeterHint") }}</p>
      <p v-else-if="measurementHelp" class="quota-help">{{ measurementHelp }}</p>

      <p>{{ t("general.limit") }}</p>
      <div class="quota-custom-row">
        <QuotaCustomLimitInput
          v-model:amount="customAmount"
          v-model:unit="customUnit"
          :aria-label="t('general.limit')"
        />
      </div>
    </div>
  </div>
  <div class="card-actions">
    <button
      type="button"
      class="button button--flat button--grey"
      :aria-label="t('general.cancel')"
      :title="t('general.cancel')"
      @click="close"
    >
      {{ t("general.cancel") }}
    </button>
    <button
      v-if="quotaExists"
      type="button"
      class="button button--flat button--red"
      :aria-label="t('general.remove')"
      :title="t('general.remove')"
      :disabled="busy"
      @click="removeQuota"
    >
      {{ t("general.remove") }}
    </button>
    <button
      type="button"
      class="button button--flat button--blue"
      :disabled="!dirty || loading || busy || Boolean(loadError)"
      :aria-label="t('general.save')"
      :title="t('general.save')"
      @click="save"
    >
      {{ t("general.save") }}
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useI18n } from "@/i18n/index.ts";
import { mutations, state } from "@/store/index.ts";
import { quotasApi } from "@/api/index.js";
import ToggleSwitch from "@/components/settings/ToggleSwitch.vue";
import ExpandDropdown from "@/components/settings/ExpandDropdown.vue";
import QuotaFolderBar from "@/components/prompts/QuotaFolderBar.vue";
import ActivityViewerButton from "@/components/settings/ActivityViewerButton.vue";
import QuotaCustomLimitInput from "@/components/settings/QuotaCustomLimitInput.vue";
import { activityViewerPresets } from "@/utils/activityViewerLink.js";
import { eventBus } from "@/store/eventBus.ts";
import { notify } from "@/notify/index.ts";
import { bytesFromCustomAmount, customAmountFromBytes } from "@/utils/quotaUnits.js";
import type { FileListItem, FolderQuota, QuotaMeter, QuotaSnapshot, QuotaUnit } from "@/store/types.ts";

type QuotaResponse = FolderQuota | FolderQuota[];

interface QuotaBody {
  limitBytes: number;
  meter: QuotaMeter;
}

const props = withDefaults(
  defineProps<{
    promptId?: number | null;
    item: Pick<FileListItem, "path">;
    source: string;
    path?: string;
    policySpace?: string;
    username?: string;
    displayName?: string;
    actualPath?: string;
    spaceName?: string;
  }>(),
  {
    promptId: null,
    path: "",
  }
);

const { t } = useI18n();

const enabled = ref(false);
const loading = ref(true);
const busy = ref(false);
const loadError = ref("");
const actualPath = ref(props.actualPath);
const policySpace = ref(props.policySpace);
const spaceName = ref(props.spaceName);
const customAmount = ref(10);
const customUnit = ref<QuotaUnit>("gb");
const meter = ref<QuotaMeter>("index_size");
const quotaExists = ref(false);
const snapshot = ref<QuotaSnapshot>({});
// Limit and meter as loaded, to tell whether there is something to save
const saved = ref<(QuotaBody & { inputBytes: number }) | null>(null);

const indexingDisabled = computed(() => Boolean(state.sources.info?.[props.source]?.indexingDisabled));
const meterOptions = computed(() => {
  const opts: { value: QuotaMeter; label: string }[] = [
    { value: "index_size", label: t("quotas.meterIndexScope") },
    { value: "accounted", label: t("quotas.meterAccounted") },
  ];
  if (indexingDisabled.value) {
    return opts.filter((o) => o.value === "accounted");
  }
  return opts;
});
const measurementHelp = computed(() =>
  meter.value === "accounted" ? t("quotas.meterAccountedHint") : t("quotas.meterIndexHint")
);
const targetPath = computed(() => props.path || props.item.path || "/");
const limitBytes = computed(() => {
  if (!enabled.value) return 0;
  const inputBytes = bytesFromCustomAmount(customAmount.value, customUnit.value);
  return inputBytes === saved.value?.inputBytes ? saved.value.limitBytes : inputBytes;
});
const dirty = computed(() => {
  if (!enabled.value) return quotaExists.value;
  if (!saved.value) return true;
  return limitBytes.value !== saved.value.limitBytes || meter.value !== saved.value.meter;
});
const activityViewerHref = computed(() => activityViewerPresets.quotas(props.source, actualPath.value || targetPath.value));

onMounted(async () => {
  if (indexingDisabled.value) {
    meter.value = "accounted";
  }
  await load();
});

function close() {
  mutations.closeTopPrompt();
}

// The quotas endpoints answer with a list
function firstQuota(raw: QuotaResponse) {
  return Array.isArray(raw) ? raw[0] : raw;
}

function errorMessage(err: unknown) {
  return (err instanceof Error && err.message) || t("prompts.operationFailed");
}

function applySnapshot(data?: QuotaSnapshot) {
  if (!data) return;
  snapshot.value = {
    usedBytes: data.usedBytes,
    reservedBytes: data.reservedBytes,
    measurementStatus: data.measurementStatus,
  };
}

async function load() {
  try {
    const data = firstQuota((await quotasApi.get(props.source, targetPath.value, props.username, policySpace.value)) as QuotaResponse);
    if (!data) return;
    policySpace.value = data.policySpace || props.policySpace;
    actualPath.value = data.actualPath || props.actualPath;
    spaceName.value = data.spaceName || props.spaceName;
    applySnapshot(data);
    if ((data.limitBytes || 0) > 0) {
      quotaExists.value = true;
      enabled.value = true;
      meter.value = data.configuredMeter || data.meter || "index_size";
      if (indexingDisabled.value) {
        meter.value = "accounted";
      }
      syncLimitFromBytes(data.limitBytes);
      saved.value = {
        limitBytes: data.limitBytes,
        meter: meter.value,
        inputBytes: bytesFromCustomAmount(customAmount.value, customUnit.value),
      };
    }
  } catch (err) {
    loadError.value = errorMessage(err);
  } finally {
    loading.value = false;
  }
}

function syncLimitFromBytes(bytes: number) {
  const { amount, unit } = customAmountFromBytes(bytes);
  customAmount.value = amount;
  customUnit.value = unit;
}

async function save() {
  if (busy.value || loading.value || loadError.value) return;
  busy.value = true;
  try {
    if (!enabled.value) {
      if (quotaExists.value) {
        await quotasApi.remove(props.source, targetPath.value, props.username, policySpace.value);
      }
      eventBus.emit("workspacePoliciesChanged");
      notify.showSuccess(t("general.saved"));
      close();
      return;
    }
    const body: QuotaBody = {
      limitBytes: limitBytes.value,
      meter: indexingDisabled.value ? "accounted" : meter.value,
    };
    if (quotaExists.value) {
      const updated = await quotasApi.update(props.source, targetPath.value, body, props.username, policySpace.value);
      applySnapshot(firstQuota(updated as QuotaResponse));
    } else {
      const created = await quotasApi.create({
        source: props.source,
        path: targetPath.value,
        username: props.username,
        ...body,
      }, policySpace.value);
      quotaExists.value = true;
      applySnapshot(firstQuota(created as QuotaResponse));
    }
    eventBus.emit("workspacePoliciesChanged");
    notify.showSuccess(t("general.saved"));
    close();
  } catch (err) {
    notify.showError(errorMessage(err));
  } finally {
    busy.value = false;
  }
}

async function removeQuota() {
  if (!quotaExists.value || busy.value) return;
  busy.value = true;
  try {
    await quotasApi.remove(props.source, targetPath.value, props.username, policySpace.value);
    eventBus.emit("workspacePoliciesChanged");
    notify.showSuccess(t("general.removed"));
    close();
  } catch (err) {
    notify.showError(errorMessage(err));
  } finally {
    busy.value = false;
  }
}
</script>

<style scoped>
.quota-prompt-content {
  padding-left: 1em;
  padding-right: 1em;
}

.quota-path {
  font-weight: 600;
  overflow-wrap: anywhere;
}

.quota-source {
  opacity: 0.8;
  margin-bottom: 1rem;
}

.quota-usage-bar {
  margin: 1em 0 1.5rem;
}

.quota-custom-row {
  width: 100%;
  gap: 0.5rem;
  align-items: center;
  margin-bottom: 1rem;
}

.quota-help {
  font-size: 0.85rem;
  opacity: 0.85;
  margin-bottom: 0.75rem;
}
</style>
