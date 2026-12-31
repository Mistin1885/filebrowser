<template>
  <div class="workspace-collection">
    <div class="collection-heading"><h2>{{ $t(trash ? 'workspaces.trash' : 'workspaces.sharedWithMe') }}</h2></div>
    <div class="collection-content">
      <p>{{ $t(trash ? 'workspaces.trashHelp' : 'workspaces.sharedHelp') }}</p>
      <p v-if="error" role="alert">{{ error }}</p>
      <SettingsTable :columns="columns" :items="items" :item-key="trash ? 'id' : 'hash'" :loading="loading" :aria-label="$t(trash ? 'workspaces.trash' : 'workspaces.sharedWithMe')">
        <template #empty><div class="collection-empty"><i class="material-symbols" aria-hidden="true">{{ trash ? 'delete' : 'folder_shared' }}</i><p>{{ $t('files.lonely') }}</p></div></template>
        <template #cell-name="{row}"><a v-if="!trash" :href="shareURL(row)">{{ row.name }}</a><span v-else>{{ row.path }}</span></template>
        <template #cell-date="{row}">{{ new Date(row.deletedAt * 1000).toLocaleString() }}</template>
        <template #cell-actions="{row}"><button v-if="trash && canRestore" class="button" :disabled="restoring" @click="restore(row)"><i class="material-symbols">restore</i>{{ $t('workspaces.restore') }}</button></template>
      </SettingsTable>
    </div>
  </div>
</template>
<script>
import { fetchJSON } from '@/api/utils.ts';
import { getApiPath } from '@/utils/url.js';
import { globalVars } from '@/utils/constants.ts';
import { state } from '@/store/index.ts';
import SettingsTable from '@/components/settings/Table.vue';
export default {
  components: {SettingsTable},
  data:()=>({items:[],loading:true,restoring:false,error:''}),
  computed:{
    trash(){return this.$route.params.kind==='trash';},
    canRestore:()=>state.user.scopes?.some(s=>s.permissions?.create&&s.permissions?.modify),
    columns(){return [{key:'name',label:this.$t('general.name')},this.trash?{key:'date',label:this.$t('workspaces.deletedAt')}:{key:'owner',label:this.$t('workspaces.sharedBy')},...(this.trash?[{key:'actions',label:'',align:'right'}]:[])];},
  },
  watch:{'$route.fullPath'(){this.reload();}},
  mounted(){this.reload();},
  methods:{
    shareURL(row){return `${globalVars.baseURL}internal/share/${encodeURIComponent(row.hash)}/`;},
    async reload(){this.loading=true;this.error='';try{this.items=await fetchJSON(getApiPath(this.trash?'workspaces/trash':'workspaces/shared'));}catch(e){this.error=e.message;}finally{this.loading=false;}},
    async restore(row){this.restoring=true;this.error='';try{await fetchJSON(getApiPath('workspaces/trash'),{method:'POST',body:JSON.stringify({id:row.id})});await this.reload();}catch(e){this.error=e.status===409?this.$t('workspaces.restoreConflict'):e.message;}finally{this.restoring=false;}},
  },
};
</script>
<style scoped>
.workspace-collection { width:calc(100% - 2em); max-width:1000px; min-width:0; flex:0 0 auto; align-self:center; margin:1.5em auto; box-sizing:border-box; text-align:left; }
.collection-heading h2 { margin:0 0 .5em; text-align:left; font-size:1.5em; font-weight:500; }
.collection-content > p { margin:0 0 1.5em; line-height:1.6; }
.collection-empty { padding:3em 1em; text-align:center; }
.collection-empty i { font-size:2em; color:var(--primaryColor); }
.collection-empty p { font-size:1em; margin:.75em 0 0; }
.workspace-collection :deep(td) { overflow-wrap:anywhere; }
@media(max-width:600px) { .collection-heading h2 { font-size:1.25em; } .collection-content > p { font-size:.9em; } }
.workspace-collection a { color:var(--primaryColor); overflow-wrap:anywhere; }
.workspace-collection .button { display:inline-flex; align-items:center; gap:.4em; }
</style>
