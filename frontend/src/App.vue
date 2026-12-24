<template>
  <router-view></router-view>
</template>

<script>
import { onMounted } from "vue";
import { mutations } from "@/store/index.ts"; // Import your store's mutations
import { loadCoreIcons, loadFullIcons, scheduleFullIcons } from "@/utils/loadFullIcons.js";

mutations.setLoading("main-app", true);
export default {
  name: "app",
  computed: {},
  setup() {
    onMounted(async () => {
      const coreLoaded = await loadCoreIcons();

      mutations.setLoading("main-app", false);
      const loadingLoader = document.querySelector("body > .loader");
      if (loadingLoader) {
        loadingLoader.remove();
      }

      if (coreLoaded) scheduleFullIcons();
      else void loadFullIcons();
    });
  },
};
</script>
