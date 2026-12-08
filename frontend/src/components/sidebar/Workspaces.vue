<template>
  <nav class="workspace-navigation" :aria-label="$t('workspaces.navigation')">
    <a v-if="personal" :href="href(personal)" class="action button workspace-link" :class="{active: active === 'personal'}" :aria-current="active === 'personal' ? 'page' : undefined" @click.prevent="open(personal)">
      <i class="material-symbols">person</i><span>My Files</span><i class="material-symbols scope-icon">lock</i>
    </a>
    <div class="workspace-heading"><span>Team Space</span><i class="material-symbols scope-icon">groups</i></div>
    <p v-if="error" role="alert" class="workspace-empty">{{ error }}</p>
    <p v-else-if="loaded && !teams.length" class="workspace-empty">{{ $t('workspaces.noSpaces') }}</p>
    <a v-for="space in teams" :key="space.id" :href="href(space)" class="action button workspace-link" :class="{active: active === space.id}" :aria-current="active === space.id ? 'page' : undefined" @click.prevent="open(space)">
      <i class="material-symbols">folder_shared</i>
      <span class="workspace-name">{{ space.name }}<small>{{ $t('workspaces.' + space.role) }}</small></span>
    </a>
    <router-link to="/spaces/shared" class="action button workspace-link"><i class="material-symbols">person_add</i><span>{{ $t('workspaces.sharedWithMe') }}</span></router-link>
    <router-link to="/spaces/trash" class="action button workspace-link"><i class="material-symbols">delete</i><span>{{ $t('workspaces.trash') }}</span></router-link>
  </nav>
</template>
<script>
import { globalVars } from '@/utils/constants.ts';
import { selectedWorkspace, workspaceApi } from '@/utils/workspaces.js';
import { evaluateUploadNavigationGuard, showUploadNavigationConfirm } from '@/utils/uploadNavigationGuard.ts';
export default {
  data: () => ({ spaces: [], loaded: false, error: '' }),
  computed: {
    personal() { return this.spaces.find(s => s.id === 'personal'); },
    teams() { return this.spaces.filter(s => s.id !== 'personal'); },
    active() { return this.$route.path.startsWith('/files/') ? selectedWorkspace() : ''; },
  },
  async mounted() {
    try { this.spaces = (await workspaceApi.list()).spaces; }
    catch (e) { this.error = e.message; }
    finally { this.loaded = true; }
  },
  methods: {
    href(space) { return `${globalVars.baseURL}files/${encodeURIComponent(space.source)}/?workspace=${encodeURIComponent(space.id)}`; },
    open(space) {
      const target = { path: `/files/${space.source}/`, query: { workspace: space.id } };
      const guard = evaluateUploadNavigationGuard(this.$router.resolve(target));
      if (guard === 'prompt') { showUploadNavigationConfirm(target, this.$router); return; }
      if (guard !== 'allow') return;
      // A fresh document isolates listing, thumbnail and upload caches by workspace.
      window.location.assign(this.href(space));
    },
  },
};
</script>
<style scoped>
.workspace-navigation { padding: .35em .5em .6em; border-bottom: 1px solid var(--divider); }
.workspace-link { display: flex; align-items: center; justify-content: flex-start; gap: .7em; width: 100%; min-height: 2.8em; text-decoration: none; text-align: left; padding: .6em .75em; border-radius: var(--borderRadius); color: var(--textPrimary); }
.workspace-link.active, .workspace-link.router-link-active { background: var(--surfaceSecondary); box-shadow: inset 3px 0 var(--primaryColor); }
.workspace-heading { display:flex; justify-content: space-between; align-items:center; margin: 1em .75em .4em; font-weight:600; }
.workspace-name { min-width:0; overflow-wrap:anywhere; }
.workspace-name small { display:block; font-size:.78em; margin-top:.1em; }
.scope-icon { font-size:1.1em; margin-left:auto; }
.workspace-empty { margin:.7em; font-size:.85em; line-height:1.5; }
</style>
