<template>
  <section class="card workspace-policies" :aria-label="$t('usage.policies')">
    <div class="policy-heading">
      <div>
        <h3>{{ $t('usage.policies') }}</h3>
        <span v-if="report">{{ report.spaceName }}</span>
      </div>
      <button class="button action" type="button" :title="$t('general.close')" :aria-label="$t('general.close')" @click="$emit('close')">
        <i class="material-symbols" aria-hidden="true">close</i>
      </button>
    </div>
    <p v-if="error" class="policy-status" role="alert">{{ error }}</p>
    <LoadingSpinner v-else-if="!report" size="small" />
    <template v-else>
      <p class="policy-status">
        {{ $t('usage.policyRoleHelp') }}
        <span>{{ $t('access.defaultBehavior', { suffix: ' ' }) }}{{ $t(report.sourceDenyDefault ? 'access.deny' : 'access.allow') }}</span>
      </p>
      <ul class="policy-paths" :aria-busy="loading">
        <li v-for="entry in entries" :key="entry.actualPath" class="policy-row">
          <div class="policy-location">
            <strong>{{ report.source }}:{{ entry.actualPath }}</strong>
            <small v-if="entry.inherited">{{ $t('usage.inheritedPolicy') }}</small>
          </div>
          <div class="policy-column">
            <h4>{{ $t('usage.storageQuota') }}</h4>
            <div v-for="(quota, index) in entry.quotas" :key="index" class="policy-value">
              <span>{{ size(quota.usedBytes || 0) }} / {{ size(quota.limitBytes) }}</span>
              <small>{{ quota.unavailableOwner ? $t('usage.unknownQuotaOwner') : quota.displayName || quota.username || $t('usage.sharedQuota') }}</small>
              <small v-if="quota.measurementStatus === 'accounted_fallback'">{{ $t('quotas.accountedFallback') }}</small>
              <button v-if="!entry.inherited && !quota.unavailableOwner" type="button" class="button button--flat button--blue" @click="editQuota(entry, quota.username, quota.displayName)">
                {{ $t('general.edit') }}
              </button>
            </div>
            <span v-if="!entry.quotas?.length">{{ $t('usage.noFolderQuota') }}</span>
            <button v-if="!entry.inherited && !entry.quotas?.some(quota => !quota.username && !quota.unavailableOwner)" type="button" class="button button--flat button--blue" @click="editQuota(entry)">
              {{ $t('usage.setQuota') }}
            </button>
          </div>
          <div class="policy-column">
            <h4>{{ $t('general.access') }}</h4>
            <template v-if="entry.access">
              <div v-for="rule in accessLabels(entry.access)" :key="rule.label">
                <strong>{{ rule.label }}</strong>
                <span>{{ rule.names }}</span>
              </div>
              <small v-if="!entry.access.pathExists">{{ $t('messages.pathNotFoundMessage') }}</small>
            </template>
            <span v-else>{{ $t('usage.noFolderAccessRules') }}</span>
            <button v-if="!entry.inherited" type="button" class="button button--flat button--blue" @click="editAccess(entry)">
              {{ $t('usage.editAccessRules') }}
            </button>
          </div>
        </li>
      </ul>
    </template>
  </section>
</template>

<script>
import LoadingSpinner from '@/components/LoadingSpinner.vue';
import { mutations } from '@/store/index.ts';
import { eventBus } from '@/store/eventBus.ts';
import { getHumanReadableFilesize } from '@/utils/filesizes.js';
import { workspaceApi } from '@/utils/workspaces.js';

export default {
  components: { LoadingSpinner },
  props: {
    space: { type: String, required: true },
    path: { type: String, default: '' },
  },
  emits: ['close'],
  data: () => ({ report: null, error: '', loading: false, request: null }),
  computed: {
    entries() {
      const relative = this.path ? '/' + this.path.replace(/^\/+|\/+$/g, '') : '/';
      const actualPath = relative === '/' ? this.report.actualPath : this.report.actualPath + relative;
      const current = this.report.entries.find(entry => entry.actualPath === actualPath);
      return [
        current || { path: relative, actualPath },
        ...this.report.entries.filter(entry => entry !== current),
      ];
    },
  },
  watch: {
    space() {
      this.report = null;
      this.load();
    },
  },
  mounted() {
    this.load();
    eventBus.on('workspacePoliciesChanged', this.load);
    eventBus.on('accessRulesChanged', this.load);
  },
  beforeUnmount() {
    this.request?.abort();
    eventBus.off('workspacePoliciesChanged', this.load);
    eventBus.off('accessRulesChanged', this.load);
  },
  methods: {
    size: getHumanReadableFilesize,
    async load() {
      this.request?.abort();
      const request = new AbortController();
      this.request = request;
      this.loading = true;
      this.error = '';
      try {
        const report = await workspaceApi.policies(this.space, request.signal);
        if (!request.signal.aborted) this.report = report;
      } catch (error) {
        if (!request.signal.aborted) this.error = error.message;
      } finally {
        if (!request.signal.aborted) this.loading = false;
      }
    },
    policyProps(entry) {
      return {
        path: entry.path,
        policySpace: this.space,
        actualPath: entry.actualPath,
        spaceName: this.report.spaceName,
      };
    },
    editQuota(entry, username, displayName) {
      mutations.showPrompt({
        name: 'Quota',
        props: { ...this.policyProps(entry), item: { path: entry.path }, source: this.report.source, username, displayName },
      });
    },
    editAccess(entry) {
      mutations.showPrompt({
        name: 'access',
        props: { ...this.policyProps(entry), sourceName: this.report.source },
      });
    },
    accessLabels(rule) {
      const labels = [];
      if (rule.denyAll) labels.push({ label: this.$t('usage.denyAllPolicy') });
      for (const direction of ['deny', 'allow']) {
        for (const kind of ['users', 'groups']) {
          if (!rule[direction][kind].length) continue;
          labels.push({
            label: this.$t(direction === 'allow' ? 'access.allow' : 'access.deny') + ' · ' + this.$t(kind === 'users' ? 'general.user' : 'general.group'),
            names: rule[direction][kind].join(', '),
          });
        }
      }
      return labels;
    },
  },
};
</script>

<style scoped>
.workspace-policies {
  min-width: 0;
  margin: 0 0 1rem;
  overflow: hidden;
}
.policy-heading,
.policy-status {
  padding: .75rem 1.25rem;
  margin: 0;
}
.policy-heading {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: .75rem;
  border-bottom: 1px solid var(--divider);
}
.policy-heading h3,
.policy-column h4 {
  margin: 0;
  text-align: left;
}
.policy-heading span {
  display: block;
  margin-top: .25rem;
}
.policy-heading .button {
  margin: 0;
}
.policy-status {
  font-size: .9em;
}
.policy-status span {
  display: block;
  margin-top: .3rem;
}
.policy-paths {
  list-style: none;
  padding: 0;
  margin: 0;
}
.policy-row {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, .9fr) minmax(0, 1fr);
  align-items: start;
  gap: .75rem 1.25rem;
  padding: .85rem 1.25rem;
  border-top: 1px solid var(--divider);
}
.policy-location,
.policy-column,
.policy-value {
  display: grid;
  justify-items: start;
  gap: .3rem;
  overflow-wrap: anywhere;
}
.policy-column h4 {
  font-size: .9em;
}
.policy-column > div > span {
  display: block;
}
.policy-column button {
  margin: 0;
  padding-inline: .5rem;
}
@media (max-width: 1100px) {
  .policy-row {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .policy-location {
    grid-column: 1 / -1;
  }
}
@media (max-width: 600px) {
  .policy-row {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
