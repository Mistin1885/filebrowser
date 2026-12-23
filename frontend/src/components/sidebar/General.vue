<template>
  <SidebarLinks />
</template>

<script setup>
import { watch } from "vue";
import { state, getters, mutations } from "@/store/index.ts";
import SidebarLinks from "./Links.vue";

watch(() => state.route, () => {
  if (getters.isLoggedIn() && !getters.isStickySidebar() && !state.shareInfo?.singleFileShare) {
    mutations.closeSidebar();
  }
});
</script>
