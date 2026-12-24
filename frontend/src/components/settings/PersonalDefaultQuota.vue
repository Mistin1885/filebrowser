<template>
  <section class="card personal-default-quota" :aria-label="t('usage.personalDefaultQuota')">
    <div class="quota-summary">
      <div>
        <h3>{{ t('usage.personalDefaultQuota') }}</h3>
        <p v-if="limitBytes != null">{{ limitBytes > 0 ? size(limitBytes) : t('usage.workspaceQuotaUnset') }}</p>
        <p v-else-if="!error" role="status">{{ t('general.loading', { suffix: '…' }) }}</p>
      </div>
      <button v-if="!editing && limitBytes != null" class="button button--flat button--blue" type="button" @click="edit">
        {{ t('general.edit') }}
      </button>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <form v-if="editing" class="quota-form" novalidate @submit.prevent="save">
      <p>{{ t('usage.personalDefaultQuotaHelp') }}</p>
      <ToggleSwitch v-model="enabled" :name="t('general.limit')" :disabled="saving" />
      <QuotaCustomLimitInput
        v-if="enabled"
        v-model:amount="amount"
        v-model:unit="unit"
        :aria-label="t('usage.storageQuota')"
        :disabled="saving"
      />
      <div class="quota-actions">
        <button class="button button--flat button--grey" type="button" :disabled="saving" @click="cancel">
          {{ t('general.cancel') }}
        </button>
        <button class="button button--flat button--blue" type="submit" :disabled="saving || !validChange">
          {{ t('general.save') }}
        </button>
      </div>
    </form>
  </section>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue';
import { useI18n } from '@/i18n/index.ts';
import { getHumanReadableFilesize as size } from '@/utils/filesizes.js';
import { bytesFromCustomAmount, customAmountFromBytes } from '@/utils/quotaUnits.js';
import { workspaceApi } from '@/utils/workspaces.js';
import QuotaCustomLimitInput from './QuotaCustomLimitInput.vue';
import ToggleSwitch from './ToggleSwitch.vue';

const { t } = useI18n();
const limitBytes = ref(null);
const amount = ref(1);
const unit = ref('gb');
const enabled = ref(false);
const editing = ref(false);
const saving = ref(false);
const error = ref('');
const initialInput = computed(() => customAmountFromBytes(limitBytes.value));
const nextLimit = computed(() => {
  if (!enabled.value) return 0;
  if (limitBytes.value > 0 && amount.value === initialInput.value.amount && unit.value === initialInput.value.unit) {
    return limitBytes.value;
  }
  return bytesFromCustomAmount(amount.value, unit.value);
});
const validChange = computed(() => Number.isSafeInteger(nextLimit.value)
  && (!enabled.value || nextLimit.value > 0)
  && nextLimit.value !== limitBytes.value);

onMounted(async () => {
  try {
    limitBytes.value = (await workspaceApi.personalDefaultQuota()).limitBytes;
  } catch (err) {
    error.value = err.message;
  }
});

function edit() {
  amount.value = initialInput.value.amount;
  unit.value = initialInput.value.unit;
  enabled.value = true;
  error.value = '';
  editing.value = true;
}

function cancel() {
  error.value = '';
  editing.value = false;
}

async function save() {
  if (saving.value || !validChange.value) return;
  saving.value = true;
  error.value = '';
  try {
    limitBytes.value = (await workspaceApi.savePersonalDefaultQuota(nextLimit.value)).limitBytes;
    editing.value = false;
  } catch (err) {
    error.value = err.message;
  } finally {
    saving.value = false;
  }
}
</script>

<style scoped>
.personal-default-quota {
  margin: 0 0 1rem;
  padding: .85rem 1.25rem;
}

.quota-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: .75rem;
}

.quota-summary h3 {
  margin: 0;
  font-size: 1em;
  text-align: left;
}

.quota-summary p {
  margin: .25rem 0 0;
  font-size: .9em;
}

.quota-form {
  display: grid;
  gap: .75rem;
  max-width: 32rem;
  margin-top: .85rem;
}

.quota-form p {
  margin: 0;
  font-size: .9em;
  line-height: 1.5;
}

.quota-actions {
  display: flex;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: .5rem;
}

.quota-summary .button,
.quota-actions .button {
  margin: 0;
}
</style>
