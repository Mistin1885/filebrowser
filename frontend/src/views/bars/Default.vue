<template>
  <header v-if="!isOnlyOffice" class="flexbar" :class="{ 'has-search': showSearch, 'has-sidebar-toggle': showSidebarToggle }" :inert="overlayShown">
    <div v-if="showSidebarToggle || showCloseButton" class="header-start">
      <button
        v-if="showSidebarToggle"
        type="button"
        class="sidebar-panel-toggle"
        :aria-label="sidebarToggleLabel"
        :title="sidebarToggleLabel"
        :aria-expanded="sidebarExpanded"
        aria-controls="sidebar"
        @click="toggleSidebar"
      >
        <i class="material-symbols" aria-hidden="true">{{ sidebarExpanded ? "chevron_left" : "chevron_right" }}</i>
      </button>
      <action
        v-if="showCloseButton"
        class="nav-toggle-button button"
        icon="close"
        :label="$t('general.close')"
        @action="multiAction"
      />
    </div>
    <div class="search-bar-container"
         v-if="showSearch && !isSearchActive" @click="openSearch" >
      <i class="material-symbols">search</i>
      <input
        type="text"
        id="search-bar-input"
        :placeholder="$t('general.search', { suffix: '...' })"
        readonly
      />
    </div>
    <div v-if="!showSearch" class="topTitle">{{ getTopTitle }}</div>
    <div class="header-actions">
      <action
        v-if="showHeaderSwitchView && !disableNavButtons"
        class="menu-button button"
        :icon="viewIcon"
        :label="viewModeActionLabel"
        @action="switchView"
        :disabled="viewModeChangeLocked"
      />
      <action
        v-else-if="!disableNavButtons && canShowFileActions"
        class="menu-button button"
        icon="folder_open"
        :label="$t('sidebar.fileActions')"
        @action="toggleOverflow"
      />
      <AccountActions />
    </div>
  </header>
</template>

<script>
import { router } from "@/router/index.ts";
import { getters, state, mutations } from "@/store/index.ts";
import Action from "@/components/Action.vue";
import AccountActions from "./AccountActions.vue";
import { globalVars } from "@/utils/constants.ts";
import { url } from "@/utils/index.ts";

export default {
  name: "UnifiedHeader",
  components: {
    Action,
    AccountActions,
  },
  data() {
    return {
      viewModes: ["list", "normal", "icons"],
    };
  },
  computed: {
    getTopTitle() {
      if (this.$route.name === "WorkspaceCollection") {
        return this.$t(this.$route.params.kind === "trash" ? "workspaces.trash" : "workspaces.sharedWithMe");
      }
      if (getters.isSettings()) {
        return this.$t("general.settings");
      }
      if (getters.isShare()) {
        if (state.req?.type === "directory" || state.shareInfo?.shareType === "upload") {
          return state.shareInfo?.title;
        }
        return state.req.name;
      }
      const currentTool = getters.currentTool();
      if (currentTool) {
        return currentTool.name;
      }
      return state.req.name;
    },
    disableNavButtons() {
      const isShare = getters.isShare();
      const regularDisabled = globalVars.disableNavButtons && this.isListingView;
      const shareDisabled = isShare && state.shareInfo?.hideNavButtons && getters.currentView() === "listingView";
      const uploadShare = isShare && state.shareInfo?.shareType === "upload"
      return regularDisabled || shareDisabled || uploadShare;
    },
    isOnlyOffice() {
      return ["onlyOfficeEditor", "wopiEditor"].includes(getters.currentView());
    },
    isListingView() {
      return getters.currentView() === "listingView";
    },
    isAdvancedSearchRoute() {
      return (state.route?.path || "") === "/tools/advancedSearch";
    },
    showHeaderSwitchView() {
      return this.isListingView || this.isAdvancedSearchRoute;
    },
    canShowFileActions() {
      return getters.isPreviewView() && !this.isSidebarFloating;
    },
    showSidebarToggle() {
      return getters.canToggleSidebar() && !this.overlayShown;
    },
    sidebarExpanded: () => getters.isSidebarVisible(),
    sidebarToggleLabel() {
      return this.$t(this.sidebarExpanded ? "sidebar.collapseNavigation" : "sidebar.expandNavigation");
    },
    showCloseButton() {
      return !this.disableNavButtons && (getters.isSettings() || getters.isPreviewView() || getters.currentView() === "editor");
    },
    viewIcon() {
      const icons = {
        list: "view_list",
        compact: "view_list",
        normal: "view_module",
        gallery: "grid_view",
      };
      return icons[getters.viewMode()] || "grid_view";
    },
    isShare() {
      return getters.isShare();
    },
    isSidebarFloating() {
      return getters.isSidebarVisible() && !getters.isStickySidebar();
    },
    showSearch() {
      return getters.isLoggedIn() && getters.currentView() === "listingView" && !getters.isShare();
    },
    isSearchActive() {
      return state.isSearchActive;
    },
    overlayShown() {
      return state.isSearchActive || getters.currentPromptName() !== "";
    },
    viewModeChangeLocked() {
      return getters.viewModeChangeLocked();
    },
    viewModeActionLabel() {
      if (this.viewModeChangeLocked) {
        return this.$t("profileSettings.enforcedByAdmin");
      }
      return this.$t("buttons.switchView");
    },
  },
  methods: {
    toggleSidebar() {
      mutations.toggleSidebarPanel();
    },
    openSearch() {
      if (!state.isSearchActive) {
        mutations.closeHovers();
        mutations.closeSidebar();
        mutations.resetSelected();
        mutations.setSearch(true);
        setTimeout(() => {
          document.querySelector("#search-input").focus();
        }, 100);
      }
    },
    toggleOverflow() {
      if (getters.currentPromptName() === "OverflowMenu") {
        mutations.closeHovers();
      } else {
        mutations.showPrompt({ name: "OverflowMenu" });
      }
    },
    /** Match StatusBar.adjustViewMode: list vs compact, icons vs gallery from gallery size. */
    resolveViewModeForFamily(baseMode) {
      const size = state.user?.gallerySize ?? 5;
      if (baseMode === "list") {
        return size <= 3 ? "compact" : "list";
      }
      if (baseMode === "icons") {
        return size <= 4 ? "icons" : "gallery";
      }
      return baseMode;
    },
    /** Map concrete viewMode to one of the three switch-view families (list|compact → list, etc.). */
    viewModeCycleIndex(mode) {
      if (mode === "list" || mode === "compact") {
        return 0;
      }
      if (mode === "normal") {
        return 1;
      }
      if (mode === "gallery" || mode === "icons") {
        return 2;
      }
      return 1;
    },
    switchView() {
      mutations.closeHovers();
      const current = getters.viewMode();
      const cycleIndex = this.viewModeCycleIndex(current);
      const nextIndex = (cycleIndex + 1) % this.viewModes.length;
      const baseMode = this.viewModes.at(nextIndex);
      const newViewMode = this.resolveViewModeForFamily(baseMode);
      mutations.updateDisplayPreferences({ viewMode: newViewMode });
      void mutations.updateCurrentUser({ viewMode: newViewMode });
    },
    multiAction() {
      const cv = getters.currentView();

      // Check for unsaved editor changes before navigation
      if (cv === "editor" && state.editor.dirty) {
        this.showSaveBeforeExitPrompt(() => this.performNavigation(cv));
        return;
      }

      this.performNavigation(cv);
    },
    performNavigation(cv) {
      mutations.closeHovers();
      if (cv === "settings") {
        if (state.previousHistoryItem?.name) {
          const prev = state.previousHistoryItem;
          mutations.setPreviousHistoryItem(null);
          url.goToItem(prev.source, prev.path, prev, false, prev.isShare);
          return;
        }
        if (state.shareInfo?.hash && state.req?.source === state.shareInfo.hash) {
          url.goToItem(state.shareInfo.hash, state.req.path, {}, false, true);
          return;
        }
        // otherwise navigate to files
        void router.push({ path: "/files" });
        return;
      }
      if (getters.isPreviewView()) {
        const prev = state.previousHistoryItem;
        // Consume the remembered item: leaving it set would send the next
        // close back to this same file instead of its parent directory.
        mutations.setPreviousHistoryItem(null);
        if (prev?.name && !this.isCurrentPreviewItem(prev)) {
          url.goToItem(prev.source, prev.path, prev, false, prev.isShare);
          return;
        }
        // navigate to parent directory of current url
        const parentPath = url.removeLastDir(state.route.path);
        void router.push({ path: parentPath });
        return;
      }

      router.go(-1);
    },
    /** True when a remembered history item points at the file being previewed. */
    isCurrentPreviewItem(item) {
      const current = state.req;
      if (!item?.path || !current?.path || item.returnTo) return false;
      return item.source === current.source && item.path === current.path;
    },
    showSaveBeforeExitPrompt(onConfirmAction) {
      mutations.showPrompt({
        name: "SaveBeforeExit",
        pinned: true,
        confirm: async () => {
          // Save and exit - trigger the save action
          // If save fails, this will throw and be caught by SaveBeforeExit component
          if (!state.editor.saveHandler) {
            throw new Error("No editor save handler registered");
          }
          await state.editor.saveHandler();
          mutations.setEditorDirty(false);
          onConfirmAction();
        },
        discard: () => {
          // Discard changes and exit
          mutations.setEditorDirty(false);
          onConfirmAction();
        },
        cancel: () => {
          // Keep editing - do nothing
        },
      });
    },
  },
};
</script>

<style scoped>
header {
  background-color: var(--panel-bg);
  backdrop-filter: var(--panel-blur);
  color: var(--textPrimary);
  justify-content: flex-start;
  gap: .5em;
}

.topTitle {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  text-align: center;
}

header.has-search {
  display: grid;
  grid-template-columns: minmax(0, 1fr) min(32rem, 40%) minmax(0, 1fr);
}

.header-start {
  grid-column: 1;
  justify-self: start;
  display: flex;
  flex: none;
  align-items: center;
  gap: inherit;
}

.sidebar-panel-toggle {
  display: grid;
  place-items: center;
  inline-size: 2.25em;
  block-size: 2.25em;
  padding: 0;
  border: 1px solid var(--divider);
  border-radius: var(--borderRadius);
  color: var(--textPrimary);
  background: var(--surfacePrimary);
  cursor: pointer;
}

.sidebar-panel-toggle:hover,
.sidebar-panel-toggle:focus-visible {
  background: var(--surfaceSecondary);
}

.header-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  min-width: 0;
  margin-inline-start: auto;
  gap: inherit;
}

.has-search .header-actions {
  grid-column: 3;
  max-width: 100%;
}

:deep(.action.nav-toggle-button .line),
:deep(.action.menu-button),
:deep(.action.overflow-menu-button) {
  stroke: #546e7a;
  color: #546e7a;
}


.search-bar-container {
  display: flex;
  align-items: center;
  background-color: color-mix(in srgb, var(--surfaceSecondary) 75%, transparent);
  border-radius: var(--borderRadius);
  padding: 0.5em 0.75em;
  transition: background-color 0.2s ease;
  gap: 0.5em;
  min-width: 0;
  grid-column: 2;
  width: 100%;
  height: 3em;
  box-sizing: border-box;
}

.search-bar-container:hover {
  filter:brightness(1.15);
}

#search-bar-input {
  background: transparent;
  border: none;
  outline: none;
  color: var(--textPrimary);
  min-width: 0;
  width: 100%;
  font-size: 0.95em;
  user-select: none;
}

@media (width <= 768px) {
  .search-bar-container { padding-inline: .4em; }
  header { gap: .25em; }

  header.has-search {
    grid-template-columns: auto minmax(0, 1fr);
    grid-template-rows: 2.5em 2.5em;
    align-content: center;
  }

  .has-search .header-start {
    grid-area: 2 / 1;
  }

  .has-search .header-actions {
    grid-area: 1 / 1 / 2 / -1;
  }

  .search-bar-container {
    grid-area: 2 / 1 / 3 / -1;
    justify-self: center;
    width: min(100% - 1em, 28rem);
    height: 2.5em;
  }

  .has-sidebar-toggle .search-bar-container {
    grid-column: 2;
    width: min(100%, 28rem);
  }
}

.search-bar-container .material-symbols {
  font-size: 1.25em;
  user-select: none;
}

#search-bar-input::placeholder {
  color: gray;
}

</style>
