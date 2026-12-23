<template>
  <section class="workspace-management" :aria-label="$t('workspaces.permissions')">
    <div class="workspace-page-heading">
      <h2>{{ $t('workspaces.permissions') }}</h2>
      <p>{{ $t(admin ? 'workspaces.adminHelp' : 'workspaces.managerHelp') }}</p>
    </div>
    <p v-if="error" role="alert" class="workspace-notice error">{{ error }}</p>
    <p v-if="saved" role="status" class="workspace-notice">{{ $t('workspaces.saved') }}</p>
    <LoadingSpinner v-if="loading" size="small" />
    <template v-else>
      <div class="workspace-picker">
        <div class="group-picker">
          <label>{{ $t('workspaces.selectGroup') }}</label>
          <ExpandDropdown :model-value="selectedId" :options="groupOptions" :default-placeholder-if-empty="$t('workspaces.selectGroup')" :allow-search="true" :aria-label="$t('workspaces.selectGroup')" :disabled="saving || dirty || creating" @update:model-value="selectGroup" />
        </div>
        <button v-if="admin" class="button workspace-icon primary" :disabled="saving || dirty || creating" :title="$t('workspaces.newGroup')" :aria-label="$t('workspaces.newGroup')" @click="create"><i class="material-symbols" aria-hidden="true">add</i></button>
      </div>
      <p v-if="dirty" class="workspace-hint">{{ $t('workspaces.unsavedHelp') }}</p>
      <div v-if="editing" class="card workspace-panel">
        <div class="workspace-panel-heading">
          <div><h3>{{ creating ? $t('workspaces.newGroup') : editing.name }}</h3><span class="workspace-caption">Team Space <span aria-hidden="true">·</span> {{ $t(editing.archived ? 'workspaces.archived' : 'workspaces.active') }}<template v-if="editing.autoJoinGitHub"> · {{ $t('workspaces.githubDefaultSpace') }}</template></span></div>
          <button v-if="admin && !creating" class="action button workspace-icon" :aria-label="$t('workspaces.groupSettings')" :title="$t('workspaces.groupSettings')" :aria-expanded="showDetails" @click="showDetails=!showDetails"><i class="material-symbols" aria-hidden="true">edit</i></button>
        </div>
        <div v-if="creating || showDetails" class="group-details">
          <label for="workspace-name">{{ $t('workspaces.groupName') }}</label>
          <input id="workspace-name" v-model="editing.name" class="input" :disabled="saving" maxlength="80" autocomplete="off" />
          <ToggleSwitch v-if="!creating" :model-value="editing.archived" :name="$t('workspaces.archived')" :description="$t('workspaces.archiveHelp')" :disabled="saving" @update:model-value="setArchived" />
          <ToggleSwitch v-if="admin && (cloudflareEnabled || editing.autoJoinGitHub)"
            v-model="editing.autoJoinGitHub"
            :name="$t('workspaces.githubDefaultSpace')"
            :description="$t('workspaces.githubDefaultSpaceHelp')"
            :disabled="saving || editing.archived" />
        </div>
        <div class="member-toolbar">
          <h3>{{ $t('workspaces.members') }} <span class="member-count">{{ editing.members.length }}</span></h3>
          <input v-model="search" class="input member-search" type="search" :placeholder="$t('workspaces.searchMembers')" :aria-label="$t('workspaces.searchMembers')" />
        </div>
        <div v-if="admin" class="workspace-add">
          <ExpandDropdown :model-value="newMember" :options="availableUsers" :default-placeholder-if-empty="$t('workspaces.chooseUser')" :allow-search="true" :aria-label="$t('workspaces.chooseUser')" :disabled="saving" @update:model-value="newMember=$event" />
          <button class="button" :disabled="!newMember || saving" @click="add"><i class="material-symbols" aria-hidden="true">person_add</i>{{ $t('workspaces.addMember') }}</button>
        </div>
        <div class="members-header" aria-hidden="true"><span>{{ $t('general.username') }}</span><span>{{ $t('workspaces.role') }}</span><span></span></div>
        <ul class="members-list" :aria-label="$t('workspaces.members')">
          <li v-for="member in pageMembers" :key="member.userId" class="member-row">
            <div class="member-identity"><span class="member-avatar" aria-hidden="true"><i class="material-symbols">person</i></span><span>{{ member.displayName || member.username }}</span></div>
            <div class="member-role"><ExpandDropdown :model-value="member.role" :options="roleOptions" :disabled="saving || (!admin && member.role==='manager')" :aria-label="`${member.displayName || member.username} — ${$t('workspaces.role')}`" @update:model-value="member.role=$event" /></div>
            <button v-if="admin" class="action button workspace-icon remove-member" :disabled="saving" :aria-label="`${$t('workspaces.remove')} ${member.displayName || member.username}`" :title="$t('workspaces.remove')" @click="remove(member.userId)"><i class="material-symbols" aria-hidden="true">person_remove</i></button>
          </li>
        </ul>
        <div v-if="!filteredMembers.length" class="workspace-empty"><i class="material-symbols" aria-hidden="true">group</i><p>{{ $t(search ? 'workspaces.noMatches' : 'workspaces.noMembers') }}</p></div>
        <div class="members-pagination">
          <span>{{ $t('workspaces.memberRange', {start:filteredMembers.length ? (page-1)*pageSize+1 : 0, end:Math.min(page*pageSize,filteredMembers.length), total:filteredMembers.length}) }}</span>
          <nav :aria-label="$t('workspaces.memberPages')"><button class="action button workspace-icon" :disabled="page<=1" :aria-label="$t('workspaces.previousPage')" @click="page--"><i class="material-symbols" aria-hidden="true">chevron_left</i></button><span>{{ page }} / {{ pageCount }}</span><button class="action button workspace-icon" :disabled="page>=pageCount" :aria-label="$t('workspaces.nextPage')" @click="page++"><i class="material-symbols" aria-hidden="true">chevron_right</i></button></nav>
        </div>
        <footer v-if="dirty || creating" class="workspace-save">
          <span>{{ $t('workspaces.pendingChanges') }}</span>
          <div><button class="button" :disabled="saving" @click="cancel">{{ $t('general.cancel') }}</button><button class="button button--flat button--blue" :disabled="saving || !editing.name.trim()" @click="save">{{ saving ? $t('general.loading', {suffix:'…'}) : $t('general.save') }}</button></div>
        </footer>
      </div>
      <div v-else class="card workspace-empty"><i class="material-symbols" aria-hidden="true">folder_shared</i><p>{{ $t('workspaces.noGroups') }}</p></div>
      <details class="workspace-role-guide"><summary>{{ $t('workspaces.roleGuide') }}</summary><p v-for="role in ['viewer','editor','manager']" :key="role"><strong>{{ $t('workspaces.'+role) }}</strong><span>{{ $t('workspaces.'+role+'Help') }}</span></p></details>
    </template>
  </section>
</template>
<script>
import { state } from '@/store/index.ts';
import { globalVars } from '@/utils/constants.ts';
import { workspaceApi } from '@/utils/workspaces.js';
import ExpandDropdown from '@/components/settings/ExpandDropdown.vue';
import ToggleSwitch from '@/components/settings/ToggleSwitch.vue';
import LoadingSpinner from '@/components/LoadingSpinner.vue';
export default {
  components: { ExpandDropdown, ToggleSwitch, LoadingSpinner },
  data: () => ({groups:[], users:[], loading:true, saving:false, error:'', saved:false, editing:null, original:'', selectedId:'', newMember:null, creating:false, showDetails:false, search:'', page:1, pageSize:10}),
  computed: {
    admin: () => !!state.user.permissions.admin,
    cloudflareEnabled: () => !!globalVars.cloudflareAvailable,
    dirty() { return !!this.editing && JSON.stringify(this.editing)!==this.original; },
    groupOptions() { return this.groups.map(g=>({value:g.id,label:g.name+(g.archived ? ` · ${this.$t('workspaces.archived')}` : '')})); },
    roleOptions() { return ['viewer','editor',...(this.admin || this.editing?.members.some(m=>m.role==='manager') ? ['manager'] : [])].map(value=>({value,label:this.$t('workspaces.'+value),disabled:!this.admin && value==='manager'})); },
    availableUsers() { return this.users.filter(u=>!this.editing?.members.some(m=>m.userId===u.userId)).map(u=>({value:u.userId,label:u.displayName || u.username})); },
    filteredMembers() { return (this.editing?.members || []).filter(m=>(m.displayName || m.username).toLocaleLowerCase().includes(this.search.trim().toLocaleLowerCase())).slice().sort((a,b)=>(a.displayName || a.username).localeCompare(b.displayName || b.username)); },
    pageCount() { return Math.max(1,Math.ceil(this.filteredMembers.length/this.pageSize)); },
    pageMembers() { return this.filteredMembers.slice((this.page-1)*this.pageSize,this.page*this.pageSize); },
  },
  watch: {
    search() { this.page=1; },
    pageCount() { this.page=Math.min(this.page,this.pageCount); },
  },
  mounted() { this.reload(); window.addEventListener('beforeunload',this.beforeUnload); },
  beforeUnmount() { window.removeEventListener('beforeunload',this.beforeUnload); },
  methods: {
    beforeUnload(e) { if(this.dirty) { e.preventDefault(); e.returnValue=''; } },
    async reload(id=this.selectedId) {
      this.loading=true;
      try { const data=await workspaceApi.management(); this.groups=data.groups; this.users=data.users; this.selectGroup(this.groups.find(g=>g.id===id)?.id || this.groups[0]?.id || ''); }
      catch(e) { this.error=e.message; }
      finally { this.loading=false; }
    },
    selectGroup(id) {
      this.saved=false; this.selectedId=id; const group=this.groups.find(g=>g.id===id);
      this.editing=group ? JSON.parse(JSON.stringify(group)) : null;
      if(this.editing) delete this.editing.role;
      this.original=JSON.stringify(this.editing); this.creating=false; this.showDetails=false; this.search=''; this.page=1; this.newMember=null;
    },
    create() { this.editing={id:'',name:'',revision:0,archived:false,autoJoinGitHub:false,members:[]}; this.original=''; this.creating=true; this.saved=false; this.error=''; this.search=''; this.page=1; },
    setArchived(archived) {
      this.editing.archived = archived;
      if (archived) this.editing.autoJoinGitHub = false;
    },
    cancel() { this.selectGroup(this.selectedId); this.error=''; },
    add() { const user=this.users.find(u=>u.userId===this.newMember); if(user) { this.editing.members.push({...user,role:'viewer'}); this.search=user.displayName || user.username; } this.newMember=null; this.saved=false; },
    remove(id) { this.editing.members=this.editing.members.filter(m=>m.userId!==id); this.saved=false; },
    async save() {
      this.saving=true; this.error=''; this.saved=false;
      try {
        const search=this.search, page=this.page;
        const group=await workspaceApi.save(this.editing);
        await this.reload(group.id);
        this.search=search;
        await this.$nextTick();
        this.page=Math.min(page,this.pageCount);
        this.saved=true;
      }
      catch(e) { this.error=e.status===409 ? this.$t('workspaces.conflict') : e.message; }
      finally { this.saving=false; }
    },
  },
};
</script>
<style scoped>
.workspace-management { width:100%; min-width:0; padding:1em 0 2em; text-align:left; }
.workspace-page-heading { margin-bottom:1.75em; }
.workspace-page-heading h2 { margin:0 0 .5em; font-size:1.5em; font-weight:500; text-align:left; }
.workspace-page-heading p { margin:0; line-height:1.65; }
.workspace-picker { display:flex; align-items:flex-end; gap:.75em; max-width:36em; margin-bottom:1.5em; }
.group-picker { flex:1; min-width:0; }
.group-picker label, .group-details label { display:block; margin-bottom:.6em; font-weight:500; }
.workspace-management .workspace-icon { display:inline-flex; align-items:center; justify-content:center; width:2.75em; height:2.75em; min-width:2.75em; padding:0; margin:0; flex-shrink:0; border-radius:var(--borderRadius); }
.workspace-management .primary { background:var(--primaryColor); color:var(--onPrimaryColor,white); }
.workspace-panel { overflow:visible; margin-bottom:1.25em; }
.workspace-panel-heading { display:flex; align-items:center; justify-content:space-between; gap:1em; padding:1.25em 1.5em; border-bottom:1px solid var(--divider); }
.workspace-panel h3 { margin:0; text-align:left; font-size:1.1em; font-weight:500; overflow-wrap:anywhere; }
.workspace-caption { display:block; font-size:.85em; margin-top:.5em; }
.group-details { padding:1.25em 1.5em; background:var(--surfaceSecondary); border-bottom:1px solid var(--divider); }
.group-details .input { width:100%; margin-bottom:.5em; }
.member-toolbar { padding:1.25em 1.5em .75em; display:flex; align-items:center; justify-content:space-between; gap:1em; }
.member-count { display:inline-block; font-size:.8em; margin-left:.4em; padding:.15em .55em; background:var(--surfaceSecondary); border-radius:1em; }
.member-search { width:16em; max-width:100%; margin:0; }
.workspace-add { display:flex; align-items:center; gap:.75em; padding:0 1.5em 1.25em; }
.workspace-add > :first-child { flex:1; min-width:0; }
.workspace-add .button { display:flex; align-items:center; justify-content:center; gap:.4em; margin:0; white-space:nowrap; }
.members-header, .member-row { display:grid; grid-template-columns:minmax(0,1fr) 12em 2.75em; align-items:center; gap:1em; padding:.8em 1.5em; }
.members-header { background:color-mix(in srgb,var(--primaryColor) 10%,var(--surfacePrimary)); color:var(--primaryColor); border-block:1px solid var(--divider); font-size:.9em; }
.members-list { list-style:none; padding:0; margin:0; }
.member-row { min-height:4.5em; border-bottom:1px solid var(--divider); }
.member-identity { display:flex; align-items:center; gap:.75em; min-width:0; overflow-wrap:anywhere; }
.member-avatar { display:flex; align-items:center; justify-content:center; width:2.2em; height:2.2em; flex-shrink:0; background:var(--surfaceSecondary); border-radius:50%; }
.member-avatar i { font-size:1.2em; }
.member-role { min-width:0; }
.workspace-management :deep(.expand-dropdown) { width:100%; max-width:100%; min-width:0; }
.workspace-management :deep(.expand-dropdown-anchor) { padding:0 .35em; }
.workspace-management :deep(.expand-dropdown-trigger) { min-height:2.75em; }
.workspace-management :deep(.expand-dropdown-trigger-label) { overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.members-pagination { display:flex; align-items:center; justify-content:space-between; gap:1em; padding:.75em 1.5em; font-size:.9em; }
.members-pagination nav { display:flex; align-items:center; gap:.4em; white-space:nowrap; }
.workspace-save { display:flex; justify-content:space-between; align-items:center; gap:1em; padding:1em 1.5em; border-top:1px solid var(--divider); }
.workspace-save > div { display:flex; gap:.6em; }
.workspace-save .button { margin:0; }
.workspace-empty { text-align:center; padding:3em 1em; }
.workspace-empty > i { font-size:2em; color:var(--primaryColor); }
.workspace-empty p { margin:.75em 0 0; }
.workspace-notice { border:1px solid var(--divider); border-left:3px solid var(--primaryColor); padding:.9em 1em; border-radius:var(--borderRadius); overflow-wrap:anywhere; }
.workspace-notice.error { border-left-color:var(--red); }
.workspace-hint { margin:-.5em 0 1.25em; font-size:.9em; }
.workspace-role-guide { padding:.5em 0; line-height:1.6; }
.workspace-role-guide summary { cursor:pointer; }
.workspace-role-guide p { display:flex; gap:1em; margin:.75em 0; }
.workspace-role-guide strong { min-width:7em; }
@media(max-width:600px) {
  .workspace-management { padding-top:.5em; }
  .workspace-page-heading { margin-bottom:1.25em; }
  .workspace-page-heading h2 { font-size:1.25em; }
  .workspace-page-heading p { font-size:.9em; }
  .workspace-panel-heading, .group-details { padding:1em; }
  .member-toolbar { align-items:stretch; flex-direction:column; padding:1em; gap:.75em; }
  .member-search { width:100%; }
  .workspace-add { padding:0 1em 1em; flex-wrap:wrap; }
  .workspace-add > :first-child { flex-basis:100%; }
  .workspace-add .button { width:100%; }
  .members-header { display:none; }
  .member-row { grid-template-columns:minmax(0,1fr) 2.75em; gap:.75em; padding:1em; }
  .member-identity { grid-column:1; }
  .member-role { grid-column:1; grid-row:2; }
  .remove-member { grid-column:2; grid-row:1 / 3; }
  .members-pagination { padding:.75em 1em; gap:.4em; flex-wrap:wrap; }
  .workspace-save { padding:1em; flex-wrap:wrap; }
  .workspace-save > div { margin-left:auto; }
  .workspace-role-guide p { flex-direction:column; gap:0; }
}
</style>
