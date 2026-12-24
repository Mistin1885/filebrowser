<template>
  <div class="usage-meter" :title="label">
    <div :class="{ 'usage-meter-heading': $slots.caption }">
      <slot name="caption" />
      <span class="usage-meter-value">{{ showAmount ? `${size(amount)} (${percentLabel})` : percentLabel }}</span>
    </div>
    <div class="usage-meter-track" role="progressbar" :aria-label="label" :aria-valuemin="0" :aria-valuemax="100" :aria-valuenow="percent === null ? undefined : Math.min(100, percent)" :aria-valuetext="`${size(amount)} · ${percentLabel}`">
      <span :style="{width:Math.min(100, percent || 0)+'%', minWidth:percent > 0 ? '2px' : '0'}"></span>
    </div>
  </div>
</template>
<script>
import { getHumanReadableFilesize } from '@/utils/filesizes.js';
export default {
 props:{amount:{type:Number,default:0},total:{type:Number,default:null},label:{type:String,required:true},showAmount:{type:Boolean,default:true}},
 computed:{
  percent(){return this.total>0 ? Math.max(0,this.amount/this.total*100) : this.total===0 && this.amount===0 ? 0 : null;},
  percentLabel(){return this.percent===null ? '—' : this.percent>0 && this.percent<0.1 ? '<0.1%' : `${Math.round(this.percent*10)/10}%`;},
 },
 methods:{size:getHumanReadableFilesize},
};
</script>
<style scoped>
.usage-meter{min-width:0;font-variant-numeric:tabular-nums}
.usage-meter-heading{display:flex;justify-content:space-between;align-items:baseline;gap:.5em}
.usage-meter-value{display:block;white-space:nowrap;line-height:1.5}
.usage-meter-track{height:.65em;margin-top:.4em;border-radius:1em;background:var(--surfaceSecondary);box-shadow:inset 0 0 0 1px var(--divider);overflow:hidden}
.usage-meter-track>span{display:block;height:100%;background:var(--primaryColor);border-radius:inherit}
</style>
