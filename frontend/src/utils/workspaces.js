import { reactive } from 'vue';
import { state } from '@/store/index.ts';
import { fetchJSON } from '@/api/utils.ts';
import { getApiPath } from '@/utils/url.js';

export const workspaceNavigation = reactive({spaces: []});
export const workspaceApi = {
  usage: (params) => fetchJSON(getApiPath("workspaces/usage",params)),
  policies: (space, signal) => fetchJSON(getApiPath("workspaces/policies", { space }), { signal }),
  capacity: (workspace, signal) => fetchJSON(getApiPath("workspaces/capacity", { workspace }), { signal }),
  personalDefaultQuota: () => fetchJSON(getApiPath("workspaces/usage/personal-default")),
  savePersonalDefaultQuota: (limitBytes) => fetchJSON(getApiPath("workspaces/usage/personal-default"), {
    method: "PUT",
    body: JSON.stringify({ limitBytes }),
  }),
  refreshUsage: () => fetchJSON(getApiPath("workspaces/usage"),{method:"POST"}),
  list: async () => { const data=await fetchJSON(getApiPath('workspaces')); workspaceNavigation.spaces=data.spaces || []; return data; },
  management: () => fetchJSON(getApiPath('workspaces/manage')),
  save: (group) => fetchJSON(getApiPath('workspaces/manage'), {method: 'PUT', body: JSON.stringify(group)}),
};
export function selectedWorkspace() {
  return new URLSearchParams(window.location.search).get('workspace') || 'personal';
}
// Shared by the settings sidebar and the actual page renderer. Backend endpoints
// independently enforce roles; a guessed URL must not unlock administrator pages.
export function workspaceSettingVisible(setting) {
  if (setting.id === 'usage') return !!(state.user?.teamSpaces && state.user.permissions.admin);
  if (setting.id === 'workspaces') return !!(state.user?.teamSpaces && (state.user.permissions.admin || state.user.spaceManager));
  if (!state.user?.teamSpaces) return null;
  if (setting.id === 'users' || setting.id === 'main') return !!state.user.permissions.admin;
  if (['groups', 'access'].includes(setting.id)) return false;
  return null;
}

export function selectedWorkspaceName() { return workspaceNavigation.spaces.find(s => s.id === selectedWorkspace())?.name || (selectedWorkspace() === "personal" ? "My Files" : "Team Space"); }
