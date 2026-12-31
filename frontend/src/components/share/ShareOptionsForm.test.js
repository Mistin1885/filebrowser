import { describe, expect, it, vi } from "vitest";
import { createApp, h } from "vue";
import ShareOptionsForm from "./ShareOptionsForm.vue";

vi.mock("@/store/index.ts", () => ({ getters: { isAdmin: () => false } }));
vi.mock("@/utils/constants.ts", () => ({ globalVars: { onlyOfficeUrl: "" } }));

function render(props = {}) {
  const components = Object.fromEntries(
    Object.keys(ShareOptionsForm.components).map(key => [key, () => null]),
  );
  components.SettingsItem = (_, { slots }) => slots.default();
  components.ToggleSwitch = ({ name, disabled }) => h("button", { disabled }, name);
  const app = createApp({ ...ShareOptionsForm, components }, {
    workspaceLink: true,
    modelValue: { shareType: "normal", allowCreate: true, allowModify: true, downloadsLimit: 5 },
    ...props,
  });
  const el = document.createElement("div");
  app.config.globalProperties.$t = key => key;
  app.mount(el);
  const result = { text: el.textContent.trim(), locked: el.querySelector("button:disabled")?.textContent };
  app.unmount();
  return result;
}

describe("workspace share options", () => {
  it("only exposes a download limit in public options even with write defaults", () => {
    expect(render({ publicLink: true }).text).toBe("prompts.downloadsLimit");
  });

  it("shows internal file permissions and honors enforced fields", () => {
    const { text, locked } = render({ enforced: { allowModify: true } });
    expect(locked).toBe("share.allowModify");
    expect(text).toContain("share.allowDelete");
    expect(text).not.toMatch(/allowCreate|allowReplacements|shareType|enableOnlyOffice|shareTheme|customizeSidebar/);
  });

  it("reserves upload and quota options for writable folders", () => {
    const { text } = render({ folder: true });
    for (const key of ["share.shareType", "share.allowCreate", "quotas.shareLimit"]) {
      expect(text).toContain(key);
    }
    expect(render({ readOnlySource: true }).text).not.toMatch(/allowModify|allowDelete|allowCreate/);
  });
});
