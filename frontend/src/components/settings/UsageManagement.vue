<template>
  <section class="usage-management" :aria-label="$t('usage.title')">
    <div class="usage-heading">
      <h2>{{ $t('usage.title') }}</h2>
      <button class="button usage-refresh" :disabled="refreshing || report.running" @click="refresh"><i class="material-symbols" aria-hidden="true">refresh</i>{{ $t(report.running ? 'usage.scanning' : 'usage.refresh') }}</button>
    </div>
    <p v-if="error || report.failed" class="usage-notice" role="alert">{{ error || $t('usage.failed') }}</p>
    <p class="usage-time" role="status">{{ report.at ? $t('usage.updated', {time:date(report.at)}) : $t('usage.initial') }} <span v-if="report.running && report.at">· {{ $t('usage.scanningHelp') }}</span></p>
    <p v-if="report.incomplete" class="usage-notice" role="status">{{ $t('usage.incompleteHelp') }}</p>
    <template v-if="report.ready">
      <div v-if="report.at" class="usage-summary">
        <div v-for="item in summary" :key="item.key" class="card usage-stat"><span><i class="material-symbols" aria-hidden="true">{{ item.icon }}</i>{{ item.label }}</span><strong>{{ size(value(report.totals[item.key])) }}</strong><small>{{ $t('usage.fileCount', {count:report.totals[item.key].files}) }}</small></div>
      </div>
      <div v-if="report.diskKnown" class="usage-disk">
        <div class="usage-disk-heading"><span><i class="material-symbols" aria-hidden="true">hard_drive</i>{{ $t('usage.sourceDisk') }}</span><strong>{{ $t('usage.availablePercent', {percent:diskAvailablePercent}) }}</strong></div>
        <div class="usage-disk-track" role="progressbar" :aria-label="$t('usage.availableCapacity')" :aria-valuenow="diskAvailablePercent" :aria-valuemin="0" :aria-valuemax="100" :aria-valuetext="$t('usage.availablePercent', {percent:diskAvailablePercent})"><span :style="{width:diskAvailablePercent+'%'}"></span></div>
        <div class="usage-disk-values"><span>{{ $t('usage.availableSize', {size:size(report.diskFree)}) }}</span><span>{{ $t('usage.totalSize', {size:size(report.diskTotal)}) }}</span></div>
      </div>
      <div class="usage-tabs" role="tablist" :aria-label="$t('usage.category')"><button v-for="tab in categories" :key="tab.key" class="button" role="tab" :aria-selected="kind===tab.key" :class="{selected:kind===tab.key}" @click="category(tab.key)">{{ tab.label }}</button></div>
      <PersonalDefaultQuota v-if="kind === 'personal' && !space" />
      <nav v-if="space" class="usage-breadcrumbs" :aria-label="$t('usage.location')"><button @click="openSpace('')">{{ $t(kind==='personal'?'usage.users':'usage.teams') }}</button><i class="material-symbols" aria-hidden="true">chevron_right</i><button @click="openPath('')">{{ report.spaceName }}</button><template v-for="crumb in crumbs" :key="crumb.path"><i class="material-symbols" aria-hidden="true">chevron_right</i><button @click="openPath(crumb.path)">{{ crumb.name }}</button></template></nav>
      <div v-if="space && area === 'files' && !policyVisible && !loading && !report.spaceOrphan" class="usage-policy-toolbar">
        <button class="button" type="button" @click="policyVisible = true">{{ $t('usage.policies') }}</button>
      </div>
      <WorkspacePolicies v-if="space && area === 'files' && policyVisible" :key="space" :space="space" :path="path" @close="policyVisible = false" />
      <div class="card usage-panel" :aria-busy="loading">
        <div class="usage-toolbar">
          <label class="usage-search"><span class="sr-only">{{ $t('usage.search') }}</span><input v-model="search" class="input" type="search" :placeholder="$t('usage.search')" /></label>
          <div class="usage-filters"><ExpandDropdown v-if="space" :model-value="area" :options="areaOptions" :aria-label="$t('usage.area')" @update:model-value="setArea" /><ExpandDropdown :model-value="metric" :options="metricOptions" :aria-label="$t('usage.metric')" @update:model-value="setMetric" /><ExpandDropdown :model-value="sort" :options="sortOptions" :aria-label="$t('usage.sort')" @update:model-value="setSort" /></div>
        </div>
        <div v-if="space && report.folder" class="usage-folder-total"><strong>{{ size(value(report.folder)) }}</strong><span>{{ $t('usage.fileCount',{count:report.folder.files}) }}</span><span v-if="report.folder.incomplete">{{ $t('usage.partial') }}</span></div>
        <div class="usage-columns" :class="{browse:space}" aria-hidden="true"><span>{{ $t('usage.name') }}</span><span>{{ $t(space ? 'usage.size' : 'usage.files') }}</span><span>{{ $t(space ? 'usage.share' : 'usage.trash') }}</span><span>{{ $t(space ? 'usage.modified' : 'usage.total') }}</span></div>
        <ul class="usage-list" :aria-label="$t('usage.title')">
          <li v-for="row in report.rows" :key="row.id" class="usage-row" :class="{browse:space}">
            <div class="usage-identity"><i class="material-symbols" aria-hidden="true">{{ icon(row) }}</i><div><button v-if="!row.pending && (!space || row.kind==='folder')" class="usage-name" @click="space ? openPath(row.id) : openSpace(row.id)">{{ row.name }}</button><span v-else class="usage-name">{{ row.name }}</span><button v-if="!space && !row.orphan" class="usage-policy-link" type="button" @click="openSpace(row.id, true)">{{ $t('usage.policies') }}</button><small>{{ row.pending ? $t('usage.pending') : $t('usage.fileCount',{count:row.files.files}) }}<span v-if="row.archived"> · {{ $t('workspaces.archived') }}</span><span v-if="row.orphan"> · {{ $t('usage.orphan') }}</span><span v-if="row.files.incomplete || row.trash?.incomplete"> · {{ $t('usage.partial') }}</span><span v-if="row.files.estimated"> · {{ $t('usage.estimated') }}</span><span v-if="row.files.shared"> · {{ $t('usage.hardlink') }}</span><span v-if="row.kind==='symlink' || row.kind==='special'"> · {{ $t('usage.excluded') }}</span></small></div></div>
            <template v-if="!row.pending">
              <div class="usage-number"><small class="mobile-label">{{ $t(space ? 'usage.size' : 'usage.files') }}</small><UsageMeter :amount="value(row.files)" :total="meterTotal" :label="`${row.name} · ${$t(space ? 'usage.folderRatio' : 'usage.diskRatio')}`" /></div>
              <div v-if="!space" class="usage-number"><small class="mobile-label">{{ $t('usage.trash') }}</small><UsageMeter :amount="value(row.trash)" :total="meterTotal" :label="`${row.name} · ${$t('usage.trash')} · ${$t('usage.diskRatio')}`" /></div>
              <div v-else class="usage-share"><small class="mobile-label">{{ $t('usage.share') }}</small><span>{{ percent(row.files) }}%</span></div>
              <div class="usage-number usage-last"><small class="mobile-label">{{ $t(space ? 'usage.modified' : 'usage.total') }}</small><span v-if="space">{{ date(row.files.modified*1000) }}</span><UsageMeter v-else :amount="value(row.files)+value(row.trash)" :total="meterTotal" :label="`${row.name} · ${$t('usage.total')} · ${$t('usage.diskRatio')}`" /></div>
            </template>
          </li>
        </ul>
        <div v-if="!report.rows?.length" class="usage-empty"><i class="material-symbols" aria-hidden="true">folder_open</i><p>{{ $t(report.spacePending ? 'usage.pending' : search ? 'workspaces.noMatches' : 'usage.empty') }}</p></div>
        <div class="usage-pagination"><span>{{ $t('usage.range',{start:report.total ? (report.page-1)*20+1 : 0,end:Math.min(report.page*20,report.total),total:report.total}) }}</span><nav :aria-label="$t('usage.pages')"><button class="button action" :disabled="loading || report.page<=1" :aria-label="$t('workspaces.previousPage')" @click="goPage(report.page-1)"><i class="material-symbols" aria-hidden="true">chevron_left</i></button><span>{{ report.page }} / {{ report.pages }}</span><button class="button action" :disabled="loading || report.page>=report.pages" :aria-label="$t('workspaces.nextPage')" @click="goPage(report.page+1)"><i class="material-symbols" aria-hidden="true">chevron_right</i></button></nav></div>
      </div>
      <details class="usage-guide"><summary>{{ $t('usage.notes') }}</summary><p>{{ $t('usage.accounting') }}</p><p>{{ $t('usage.boundary') }}</p><p>{{ $t('usage.trashHelp') }}</p></details>
    </template>
    <LoadingSpinner v-else-if="loading || report.running" size="small" />
  </section>
</template>
<script>
import { workspaceApi } from '@/utils/workspaces.js';
import { getHumanReadableFilesize } from '@/utils/filesizes.js';
import ExpandDropdown from '@/components/settings/ExpandDropdown.vue';
import PersonalDefaultQuota from '@/components/settings/PersonalDefaultQuota.vue';
import WorkspacePolicies from '@/components/settings/WorkspacePolicies.vue';
import UsageMeter from '@/components/settings/UsageMeter.vue';
import LoadingSpinner from '@/components/LoadingSpinner.vue';
export default {
 components:{ExpandDropdown,LoadingSpinner,PersonalDefaultQuota,UsageMeter,WorkspacePolicies},
 data:()=>({report:{},policyVisible:false,kind:'personal',space:'',path:'',area:'files',metric:'allocated',sort:'size',search:'',page:1,loading:true,refreshing:false,error:'',timer:null,debounce:null,request:0,disposed:false,ticks:0}),
 computed:{
  meterTotal(){return this.space ? this.value(this.report.folder) : this.report.diskKnown ? this.report.diskTotal : null;},
  diskAvailablePercent(){return this.report.diskTotal>0 ? Math.min(100,Math.max(0,Math.round(this.report.diskFree/this.report.diskTotal*1000)/10)) : 0;},
  categories(){return [{key:'personal',label:this.$t('usage.users')},{key:'teams',label:this.$t('usage.teams')}];},
  summary(){return [{key:'personal',label:this.$t('usage.personal'),icon:'person'},{key:'teams',label:this.$t('usage.teams'),icon:'folder_shared'},{key:'trash',label:this.$t('usage.trash'),icon:'delete'}];},
  metricOptions(){return ['allocated','bytes'].map(value=>({value,label:this.$t('usage.'+value)}));},
  sortOptions(){return ['size','name','files'].map(value=>({value,label:this.$t('usage.sort_'+value)}));},
  areaOptions(){return ['files','trash'].map(value=>({value,label:this.$t('usage.'+value)}));},
  crumbs(){let parts=this.path.split('/').filter(Boolean);return parts.map((name,i)=>({name,path:parts.slice(0,i+1).join('/')}));},
 },
 watch:{search(){clearTimeout(this.debounce);this.debounce=setTimeout(()=>{this.page=1;this.load();},250);}},
 mounted(){this.load();this.timer=setInterval(()=>{if(!this.loading && (this.report.running || !this.report.ready || ++this.ticks%12===0))this.load(false);},5000);},
 beforeUnmount(){this.disposed=true;clearInterval(this.timer);clearTimeout(this.debounce);this.request++;},
 methods:{
  size:getHumanReadableFilesize,
  value(node){return node?.[this.metric] || 0;},
  date(value){return value ? new Date(value).toLocaleString() : '—';},
  percent(node){return this.value(this.report.folder) ? Math.min(100,Math.round(this.value(node)/this.value(this.report.folder)*1000)/10) : 0;},
  icon(row){return !this.space ? (row.kind==='personal'?'person':'folder_shared') : ({folder:'folder',file:'draft',symlink:'link',special:'info'}[row.kind] || 'draft');},
  async load(showLoading=true){
   if(this.disposed)return;const request=++this.request;if(showLoading)this.loading=true;
   try {const result=await workspaceApi.usage({kind:this.kind,space:this.space,path:this.path,area:this.area,metric:this.metric,sort:this.sort,search:this.search,page:String(this.page)});if(request!==this.request)return;this.report=result;this.page=result.page || 1;this.error='';}
   catch(e){if(request===this.request)this.error=e.message;}
   finally{if(request===this.request)this.loading=false;}
  },
  async refresh(){this.refreshing=true;try{await workspaceApi.refreshUsage();await this.load(false);}catch(e){this.error=e.message;}finally{this.refreshing=false;}},
  reset(){this.page=1;this.search='';clearTimeout(this.debounce);this.load();},
  category(kind){this.kind=kind;this.space='';this.policyVisible=false;this.path='';this.area='files';this.reset();},
  openSpace(id, policies=false){this.space=id;this.policyVisible=policies;this.path='';this.area='files';this.reset();},
  openPath(path){this.path=path;this.reset();},
  setArea(area){this.area=area;this.path='';this.reset();},
  setMetric(metric){this.metric=metric;this.page=1;this.load();},
  setSort(sort){this.sort=sort;this.page=1;this.load();},
  goPage(page){this.page=page;this.load();},
 },
};
</script>
<style scoped>
.sr-only{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0}
.usage-management{width:100%;min-width:0;padding:1em 0 2em;text-align:left}
.usage-heading{display:flex;justify-content:space-between;align-items:flex-start;gap:1.5em;margin-bottom:.75em}
.usage-heading h2{margin:0 0 .5em;font-size:1.5em;font-weight:500;text-align:left}

.usage-refresh{display:flex;align-items:center;justify-content:center;gap:.4em;margin:0;white-space:nowrap;flex-shrink:0}
.usage-time{font-size:.9em;line-height:1.6;margin:1em 0 1.5em}
.usage-notice{padding:.85em 1em;border:1px solid var(--divider);border-left:3px solid var(--primaryColor);border-radius:var(--borderRadius);line-height:1.6;overflow-wrap:anywhere}
.usage-summary{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:1em}
.usage-stat{padding:1.25em;margin:0;display:flex;flex-direction:column;gap:.6em;min-width:0}
.usage-stat>span{display:flex;align-items:center;gap:.5em}.usage-stat i{color:var(--primaryColor)}
.usage-stat strong{font-size:1.8em;font-weight:500;overflow-wrap:anywhere}.usage-stat small{font-size:.85em}
.usage-disk{margin:1.5em 0;font-size:.9em;line-height:1.6}
.usage-disk-heading,.usage-disk-values{display:flex;align-items:center;justify-content:space-between;gap:.75em;flex-wrap:wrap}
.usage-disk-heading>span{display:flex;align-items:center;gap:.5em}.usage-disk-heading strong{font-weight:500;font-variant-numeric:tabular-nums}
.usage-disk-track{height:.65em;margin:.65em 0;border-radius:1em;background:var(--surfaceSecondary);box-shadow:inset 0 0 0 1px var(--divider);overflow:hidden}
.usage-disk-track>span{display:block;height:100%;background:var(--primaryColor);border-radius:inherit}
.usage-disk-values{font-variant-numeric:tabular-nums}
.usage-tabs{display:flex;gap:.5em;margin:1.5em 0 1em;border-bottom:1px solid var(--divider);padding-bottom:.65em}
.usage-tabs .button{margin:0;background:transparent;color:inherit;box-shadow:none}.usage-tabs .selected{background:var(--primaryColor);color:var(--onPrimaryColor,white)}
.usage-breadcrumbs{display:flex;flex-wrap:wrap;align-items:center;gap:.25em;margin:1em 0;line-height:1.5}
.usage-breadcrumbs button{border:0;background:none;color:var(--primaryColor);cursor:pointer;padding:.25em;overflow-wrap:anywhere;max-width:100%;text-align:left;font:inherit}
.usage-policy-toolbar{display:flex;justify-content:flex-start;margin-bottom:1em}.usage-policy-toolbar .button{margin:0}
.usage-policy-link{display:block;border:0;background:none;color:var(--primaryColor);padding:.3em 0 0;cursor:pointer;font:inherit;font-size:.85em;text-align:left}
.usage-policy-link:hover{text-decoration:underline}
.usage-panel{margin:0;overflow:visible;min-width:0}
.usage-toolbar{display:flex;flex-wrap:wrap;align-items:center;gap:1em;padding:1.25em}
.usage-search{flex:1;min-width:10em}.usage-search .input{width:100%;margin:0}
.usage-filters{display:flex;flex-wrap:wrap;gap:.65em;max-width:100%}.usage-filters>:deep(.expand-dropdown){width:12em;min-width:0}
.usage-management :deep(.expand-dropdown-anchor){padding:0 .35em}.usage-management :deep(.expand-dropdown-trigger){min-height:2.75em}.usage-management :deep(.expand-dropdown-trigger-label){overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.usage-folder-total{padding:0 1.25em 1em;display:flex;flex-wrap:wrap;gap:1em;align-items:center}.usage-folder-total strong{font-size:1.35em;font-weight:500}
.usage-columns,.usage-row{display:grid;grid-template-columns:minmax(0,1fr) repeat(3,8.5em);gap:1em;padding:.9em 1.25em;align-items:center}
.usage-columns{background:color-mix(in srgb,var(--primaryColor) 10%,var(--surfacePrimary));color:var(--primaryColor);border-block:1px solid var(--divider)}.usage-columns>span{font-size:.9em}.usage-columns>span:not(:first-child){text-align:right}
.usage-columns.browse,.usage-row.browse{grid-template-columns:minmax(0,1fr) 8.5em 7em 10em}
.usage-list{list-style:none;margin:0;padding:0}.usage-row{min-height:5em;border-bottom:1px solid var(--divider)}
.usage-identity{display:flex;gap:.75em;align-items:center;min-width:0}.usage-identity>i{font-size:1.4em;color:var(--primaryColor);flex-shrink:0}.usage-identity>div{min-width:0;overflow-wrap:anywhere}.usage-identity small{display:block;font-size:.8em;line-height:1.6;margin-top:.3em}
.usage-name{display:block;padding:0;margin:0;border:0;background:none;font:inherit;color:inherit;text-align:left;overflow-wrap:anywhere;max-width:100%}button.usage-name{cursor:pointer;color:var(--primaryColor)}button.usage-name:hover{text-decoration:underline}
.usage-number{text-align:right;font-variant-numeric:tabular-nums;overflow-wrap:anywhere}.browse .usage-last{font-size:.9em}.usage-share{text-align:right;font-size:.9em}

.usage-pagination{display:flex;align-items:center;justify-content:space-between;gap:1em;padding:.75em 1.25em;font-size:.9em}.usage-pagination nav{display:flex;align-items:center;gap:.4em;white-space:nowrap}.usage-pagination .button{display:flex;align-items:center;justify-content:center;width:2.75em;height:2.75em;padding:0;margin:0}
.usage-empty{text-align:center;padding:3em 1em}.usage-empty i{font-size:2em;color:var(--primaryColor)}.usage-empty p{margin:.75em 0 0}
.usage-guide{margin-top:1.25em;line-height:1.65;font-size:.9em}.usage-guide summary{cursor:pointer}.mobile-label{display:none}
@media(max-width:1100px){.usage-search{flex-basis:100%}.usage-filters{width:100%}.usage-filters>:deep(.expand-dropdown){flex:1;width:0}.usage-columns{display:none}.usage-row,.usage-row.browse{grid-template-columns:repeat(3,minmax(0,1fr));gap:1em}.usage-identity{grid-column:1/-1}.mobile-label{display:block;margin-bottom:.5em;font-size:.8em}.usage-number,.usage-share{text-align:left}.usage-last{font-size:1em}}
@media(max-width:600px){.usage-management{padding-top:.5em}.usage-heading{flex-direction:column;gap:.75em}.usage-heading h2{font-size:1.25em}.usage-summary{grid-template-columns:1fr;gap:.65em}.usage-stat{display:grid;grid-template-columns:1fr auto;padding:1em;gap:.5em}.usage-stat strong{font-size:1.25em;grid-column:2;grid-row:1/3;align-self:center}.usage-stat small{grid-column:1}.usage-time{margin:1em 0}.usage-toolbar{padding:1em;gap:.75em}.usage-search{flex-basis:100%}.usage-filters{width:100%;gap:.5em}.usage-filters>:deep(.expand-dropdown){flex:1 1 calc(50% - .5em);width:0}.usage-row,.usage-row.browse{padding:1em;gap:.8em;font-size:.9em}.usage-row.browse{grid-template-columns:repeat(2,minmax(0,1fr))}.usage-row.browse .usage-last{grid-column:1/-1}.usage-pagination{padding:.75em 1em;flex-wrap:wrap;gap:.4em}.usage-folder-total{padding:0 1em 1em}.usage-breadcrumbs{font-size:.9em}}
</style>
