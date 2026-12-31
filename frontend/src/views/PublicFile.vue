<template>
  <main>
    <form v-if="locked" @submit.prevent="load">
      <label>分享密碼 <input v-model="password" type="password" required autocomplete="off" /></label>
      <button :disabled="busy">開啟檔案</button>
    </form>
    <p v-if="message" role="status">{{ message }}</p>
    <template v-if="file">
      <div class="toolbar">
        <h1>{{ file.name }}</h1>
        <button :aria-expanded="qr" @click="qr = !qr">{{ qr ? '隱藏' : '顯示' }} QR Code</button>
        <a v-if="file.download" :href="endpoint('download')" download>下載</a>
      </div>
      <div v-if="qr" class="qr"><QrcodeVue :value="link" :size="208" level="M" /></div>
      <section v-if="file.view" aria-label="檔案預覽">
        <img v-if="kind === 'image'" :src="preview" :alt="file.name" />
        <video v-else-if="kind === 'video'" :src="preview" controls playsinline />
        <audio v-else-if="kind === 'audio'" :src="preview" controls />
        <iframe v-else-if="kind === 'pdf'" title="PDF 預覽" :src="preview + '#toolbar=0'" />
        <pre v-else-if="kind === 'text'">{{ text }}</pre>
        <p v-else>此檔案格式不支援線上預覽。</p>
      </section>
    </template>
  </main>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import QrcodeVue from "qrcode.vue";

const props = defineProps<{ baseURL: string; hash: string }>();
const file = ref<{ name: string; view: boolean; download: boolean }>();
const message = ref("載入中…");
const password = ref("");
const locked = ref(false);
const busy = ref(false);
const qr = ref(false);
const text = ref("");
const kind = ref("");
const link = location.origin + location.pathname;
const endpoint = (action: string) =>
  props.baseURL + "public/api/resources/" + action + "?hash=" + encodeURIComponent(props.hash);
const preview = endpoint("view");

async function load() {
  busy.value = true;
  try {
    const response = await fetch(endpoint("info"), {
      headers: password.value ? { "X-SHARE-PASSWORD": encodeURIComponent(password.value) } : {},
      redirect: "error",
    });
    if (response.status === 401) {
      message.value = locked.value ? "分享密碼錯誤，請再試一次。" : "";
      locked.value = true;
      return;
    }
    if (!response.ok) throw new Error();
    locked.value = false;
    const data = await response.json();
    file.value = data;
    document.title = data.name;
    message.value = "";
    if (data.download && new URLSearchParams(location.search).get("download") === "true") {
      location.assign(endpoint("download"));
      return;
    }
    if (!data.view) return;
    const ext = data.name.split(".").pop().toLowerCase();
    const formats = {
      image: "png jpg jpeg webp gif avif bmp", audio: "mp3 wav ogg m4a",
      video: "mp4 mov webm", pdf: "pdf", text: "txt log csv md json yaml yml xml tsv py go js css html sh",
    };
    kind.value = Object.entries(formats).find(([, list]) => list.split(" ").includes(ext))?.[0] || "";
    if (kind.value === "text") {
      const result = await fetch(preview, { headers: { Range: "bytes=0-1048575" } });
      if (!result.ok) throw new Error();
      text.value = await result.text();
      if (Number(result.headers.get("Content-Range")?.split("/")[1]) > 1048576) {
        text.value += "\n…僅預覽前 1 MiB";
      }
    }
  } catch {
    message.value = file.value ? "無法載入預覽。" : "此分享連結已失效或無法使用。";
  } finally {
    busy.value = false;
    password.value = "";
  }
}
onMounted(load);
</script>

<style scoped>
main { font: 16px/1.55 system-ui,sans-serif; max-width: 1100px; margin: 4vh auto; padding: 0 4vw; color: #17283c; }
.toolbar, form { display: flex; gap: .75rem; align-items: center; flex-wrap: wrap; padding: 1rem 0; }
h1 { font-size: 1.2rem; margin: 0 auto 0 0; overflow-wrap: anywhere; }
button, a, input { font: inherit; border-radius: .55rem; border: 1px solid #849ab2; padding: .45rem .9rem; }
button, a { cursor: pointer; background: white; color: #1b5186; text-decoration: none; }
a { background: #185a9d; border-color: #185a9d; color: white; }
section { display: grid; place-items: center; min-height: 45vh; background: #8097af16; border-radius: .8rem; overflow: hidden; }
img, video { max-width: 100%; max-height: 74vh; }
iframe { border: none; width: 100%; height: 74vh; }
pre { width: 95%; white-space: pre-wrap; overflow-wrap: anywhere; max-height: 70vh; overflow: auto; }
.qr { width: fit-content; margin: 1rem auto; padding: 1rem; background: white; border-radius: .6rem; }
:global(html.dark-mode) main { color: #e4edf8; }
</style>
