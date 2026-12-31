import { createApp } from "vue";
import { afterEach, expect, it, vi } from "vitest";
import PublicFile from "./PublicFile.vue";

vi.mock("qrcode.vue", () => ({ default: { template: "<canvas />" } }));

let app;
afterEach(() => {
  app.unmount();
  vi.unstubAllGlobals();
});

function render() {
  const root = document.createElement("div");
  app = createApp(PublicFile, { baseURL: "/fb/", hash: "test" });
  app.mount(root);
  return root;
}

it("only requests the shared file and renders text without navigation or member actions", async () => {
  const request = vi.fn()
    .mockResolvedValueOnce(Response.json({ name: "sample.html", view: true, download: true }))
    .mockResolvedValueOnce(new Response('<a href="/settings">test</a>'));
  vi.stubGlobal("fetch", request);
  const root = render();
  await vi.waitFor(() => expect(root.querySelector("pre")?.textContent).toContain("<a"));
  expect(request.mock.calls.map(([url]) => url)).toEqual([
    "/fb/public/api/resources/info?hash=test",
    "/fb/public/api/resources/view?hash=test",
  ]);
  expect(root.querySelectorAll("a")).toHaveLength(1);
  expect(root.querySelector("a").getAttribute("href")).toBe("/fb/public/api/resources/download?hash=test");
  expect(root.querySelectorAll("button")).toHaveLength(1);
  root.querySelector("button").click();
  await vi.waitFor(() => expect(root.querySelector("canvas")).toBeTruthy());
});

it("invalid links stay on the anonymous page", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("", { status: 404 })));
  const root = render();
  await vi.waitFor(() => expect(root.textContent).toContain("失效"));
  expect(root.querySelector("a,button,input")).toBeNull();
  expect(fetch).toHaveBeenCalledTimes(1);
});
