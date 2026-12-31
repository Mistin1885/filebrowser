import { createApp } from "vue";
import PublicFile from "./views/PublicFile.vue";

const root = document.querySelector<HTMLElement>("#app");
if (root?.dataset.hash && root.dataset.base) {
  createApp(PublicFile, { baseURL: root.dataset.base, hash: root.dataset.hash }).mount(root);
}
