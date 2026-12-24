import { afterEach, describe, expect, it, vi } from 'vitest';
import { createApp } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';

const { capacity } = vi.hoisted(() => ({ capacity: vi.fn() }));

vi.mock('@/utils/workspaces.js', () => ({ workspaceApi: { capacity } }));
vi.mock('@/store/index.ts', () => ({ state: {} }));
vi.mock('@/i18n/index.ts', () => ({
  useI18n: () => ({ t: (key, params) => params ? `${key} ${params.size}` : key }),
}));

import WorkspaceCapacity from './WorkspaceCapacity.vue';

let app;
async function render(workspace) {
  const el = document.createElement('div');
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/files', component: WorkspaceCapacity }],
  });
  await router.push({ path: '/files', query: { workspace } });
  app = createApp(WorkspaceCapacity).use(router);
  app.mount(el);
  return { el, router };
}

afterEach(() => {
  app?.unmount();
  capacity.mockReset();
});

describe('workspace capacity meter', () => {
  it('uses the current workspace quota when switching between spaces', async () => {
    capacity.mockImplementation(async (workspace) => workspace === 'personal'
      ? { usedBytes: 256, limitBytes: 1024 }
      : { usedBytes: 1024, limitBytes: 2048 });
    const { el, router } = await render('personal');
    const progress = () => el.querySelector('[role="progressbar"]');
    await vi.waitFor(() => expect(progress()?.getAttribute('aria-valuenow')).toBe('25'));
    expect(el.textContent).toContain('usage.workspaceQuotaLimit 1.0 KB');

    await router.push('/files?workspace=team-42');
    await vi.waitFor(() => expect(progress()?.getAttribute('aria-valuenow')).toBe('50'));
    expect(capacity).toHaveBeenLastCalledWith('team-42', expect.any(AbortSignal));
    expect(el.textContent).toContain('usage.workspaceQuotaLimit 2.0 KB');
    expect(el.textContent).toContain('usage.workspaceQuotaRemaining 1.0 KB');
  });

  it('shows space usage as a percentage of disk capacity when no workspace limit is set', async () => {
    capacity.mockResolvedValue({ usedBytes: 1024, diskTotal: 4096, diskFree: 3072, diskKnown: true });
    const { el } = await render('personal');
    await vi.waitFor(() => expect(el.textContent).toContain('usage.workspaceDiskTotal 4.0 KB'));
    expect(el.textContent).toContain('1.0 KB');
    expect(el.querySelector('[role="progressbar"]')?.getAttribute('aria-label')).toBe('usage.diskRatio');
    expect(el.querySelector('[role="progressbar"]')?.getAttribute('aria-valuenow')).toBe('25');
  });
});
