<template>
  <div class="account-actions" :aria-label="$t('profileSettings.accountOptions')">
    <button
      v-if="!user.disableQuickToggles && !getters.isInvalidShare()"
      type="button"
      class="account-icon"
      :aria-label="$t('index.toggleClick')"
      :title="$t('index.toggleClick')"
      :aria-pressed="!!user.singleClick"
      @click="mutations.updateCurrentUser({ singleClick: !user.singleClick })"
    ><i class="material-symbols" aria-hidden="true">ads_click</i></button>
    <button
      v-if="!user.disableQuickToggles && !themeLocked"
      type="button"
      class="account-icon"
      :aria-label="themeLabel"
      :title="themeLabel"
      @click="mutations.cycleDarkMode()"
    ><i class="material-symbols" aria-hidden="true">{{ themeIcon }}</i></button>
    <button
      type="button"
      class="account-icon"
      :aria-label="$t('general.help')"
      :title="$t('general.help')"
      @click="mutations.showPrompt('help')"
    ><i class="material-symbols" aria-hidden="true">help</i></button>
    <template v-if="user.username && user.username !== 'anonymous'">
      <button
        v-if="!user.disableSettings"
        type="button"
        class="account-profile"
        :title="`${accountName} · ${$t('general.settings')}`"
        @click="openSettings"
      ><i class="material-symbols" aria-hidden="true">person</i><span>{{ accountName }}</span></button>
      <div v-else class="account-profile" :title="accountName">
        <i class="material-symbols" aria-hidden="true">person</i><span>{{ accountName }}</span>
      </div>
      <button
        v-if="!globalVars.noAuth"
        type="button"
        class="account-icon"
        :aria-label="$t('general.logout')"
        :title="$t('general.logout')"
        @click="signOut"
      ><i class="material-symbols" aria-hidden="true">logout</i></button>
    </template>
    <button
      v-else-if="getters.isShare() && !state.shareInfo?.disableLoginOption"
      type="button"
      class="account-icon"
      :aria-label="$t('general.login')"
      :title="$t('general.login')"
      @click="router.push({ path: '/login', query: { redirect: route.fullPath } })"
    ><i class="material-symbols" aria-hidden="true">login</i></button>
  </div>
</template>

<script setup>
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";
import { useI18n } from "@/i18n/index.ts";
import { getters, mutations, state } from "@/store/index.ts";
import { logout } from "@/utils/auth.js";
import { globalVars } from "@/utils/constants.ts";
import { normalizeDarkMode } from "@/utils/theme.js";
import { url } from "@/utils/index.ts";

const router = useRouter();
const route = useRoute();
const { t } = useI18n();
const user = computed(() => state.user || {});
const accountName = computed(() => user.value.displayName || user.value.username);
const themeLocked = computed(() => ["dark", "light"].includes(state.shareInfo?.enforceDarkLightMode));
const theme = computed(() => normalizeDarkMode(user.value.darkMode));
const themeIcon = computed(() => ({ auto: "routine", light: "light_mode", dark: "dark_mode" })[theme.value]);
const themeLabel = computed(() => {
  const labels = {
    auto: t("profileSettings.darkModeSystem"),
    light: t("profileSettings.darkModeLight"),
    dark: t("profileSettings.darkModeDark"),
  };
  return `${t("index.toggleDark")} — ${labels[theme.value]}`;
});

function openSettings() {
  if (!getters.isSettings()) {
    mutations.setPreviousHistoryItem({
      name: state.req?.name,
      source: state.req?.source,
      path: state.req?.path,
      isShare: getters.isShare(),
    });
  }
  void router.push({ path: "/settings", hash: "#profile-main" });
}

async function signOut() {
  if (getters.isShare() && state.shareInfo?.hash) {
    const base = `${globalVars.baseURL}internal/share/${state.shareInfo.hash}`;
    const subpath = url.removeLeadingSlash(state.req?.path || "/");
    await logout(subpath ? `${base}/${url.encodedPath(subpath)}` : base);
    return;
  }
  await logout();
}
</script>

<style scoped>
.account-actions {
  display: flex;
  align-items: center;
  flex: 0 1 auto;
  min-width: 0;
  gap: .25em;
}

.account-icon,
.account-profile {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: .35em;
  min-height: 2.4em;
  padding: .25em .5em;
  border: 0;
  border-radius: var(--borderRadius);
  background: transparent;
  color: inherit;
  font: inherit;
}

.account-icon,
.account-profile i {
  flex-shrink: 0;
}

.account-profile {
  min-width: 0;
  max-width: 14em;
}

.account-profile span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-actions button {
  cursor: pointer;
}

.account-actions button:hover,
.account-actions button:focus-visible {
  background: var(--surfaceSecondary);
}

.account-icon[aria-pressed="true"] {
  color: var(--primaryColor);
}

@media (max-width: 600px) {
  .account-actions { gap: .05em; }
  .account-profile { max-width: 7em; }
  .account-icon, .account-profile { padding-inline: .3em; }
  .account-actions i { font-size: 1.25em; }
}
</style>
