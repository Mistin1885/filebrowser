import { getters, state } from "@/store/index.ts";
import { globalVars, tools } from "@/utils/constants.ts";
import { getObjectProperty } from "@/utils/object.js";

export function isAdminTool(toolId) {
  return toolId === "fileWatcher" || toolId === "activityViewer";
}

export function isAdminToolLink(target) {
  if (!target) return false;
  const base = new URL(globalVars.baseURL || "/", window.location.origin);
  let link;
  try {
    link = new URL(target, base);
  } catch {
    return false;
  }
  if (link.origin !== base.origin) return false;
  const path = link.pathname.startsWith(base.pathname)
    ? link.pathname.slice(base.pathname.length)
    : link.pathname.slice(1);
  if (path === "settings") {
    return isAdminTool(link.hash.slice(1).replace(/-main$/, ""));
  }
  return path.startsWith("tools/") && isAdminTool(path.slice("tools/".length).replace(/\/$/, ""));
}

export function toolIdFromPath(path) {
  const tool = tools().find((entry) => entry.path === path);
  return tool?.id || null;
}

function policyItemFor(toolId, policyItems) {
  if (!Array.isArray(policyItems)) {
    return null;
  }
  return policyItems.find((entry) => entry?.toolId === toolId) || null;
}

export function resolveHasToolAccess(toolId, {
  user = state.user,
  policyItems = state.toolAccessDefaultsPolicy?.items,
  isAdmin = getters.isAdmin(),
} = {}) {
  if (!toolId) {
    return false;
  }
  if (isAdmin) {
    return true;
  }
  if (isAdminTool(toolId)) return false;
  const policyItem = policyItemFor(toolId, policyItems);
  if (policyItem?.enforced) {
    return !!policyItem.enabled;
  }
  const userValue = getObjectProperty(user?.toolAccess, toolId);
  if (typeof userValue === "boolean") {
    return userValue;
  }
  if (policyItem) {
    return !!policyItem.enabled;
  }
  return true;
}

export function hasToolAccess(toolId) {
  return resolveHasToolAccess(toolId);
}

export function isToolEnforced(toolId, policyItems = state.toolAccessDefaultsPolicy?.items) {
  const item = policyItemFor(toolId, policyItems);
  return !!item?.enforced;
}

export function availableTools() {
  return tools().filter((tool) => hasToolAccess(tool.id));
}

export function catalogToolById(toolId) {
  return tools().find((tool) => tool.id === toolId) || null;
}

export function hasAnyToolAccess() {
  return availableTools().length > 0;
}

export function toolAccessPolicyItems() {
  const items = state.toolAccessDefaultsPolicy?.items;
  return Array.isArray(items) ? items : [];
}

export function normalizeUserToolAccess(toolAccess = {}, policyItems = []) {
  const normalized = {};
  const items = Array.isArray(policyItems) ? policyItems : [];
  for (const tool of tools()) {
    if (isAdminTool(tool.id)) continue;
    const policyItem = policyItemFor(tool.id, items);
    if (policyItem?.enforced) {
      normalized[tool.id] = !!policyItem.enabled;
      continue;
    }
    const userValue = getObjectProperty(toolAccess, tool.id);
    if (typeof userValue === "boolean") {
      normalized[tool.id] = userValue;
      continue;
    }
    normalized[tool.id] = policyItem ? !!policyItem.enabled : true;
  }
  return normalized;
}
