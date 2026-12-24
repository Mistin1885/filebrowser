import { notify } from "@/notify/index.ts";
import { getApiPath } from "@/utils/url.js";
import { fetchJSON, fetchURL } from "./utils.ts";

/**
 * @param {string} source
 * @param {string} [path]
 * @param {string} [username]
 * @param {string} [space]
 */
export async function get(source, path, username, space) {
  try {
    const params = { source, space };
    if (path) params.path = path;
    if (username) params.username = username;
    return await fetchJSON(getApiPath("quotas", params));
  } catch (/** @type {any} */ err) {
    if (err.status !== 404) {
      notify.showError(err.message || "Error fetching quota");
    }
    throw err;
  }
}

/**
 * @param {Record<string, any>} body
 * @param {string} [space]
 */
export async function create(body, space) {
  try {
    return await fetchJSON(getApiPath("quotas", { space }), {
      method: "POST",
      body: JSON.stringify(body),
    });
  } catch (/** @type {any} */ err) {
    notify.showError(err.message || "Error creating quota");
    throw err;
  }
}

/**
 * @param {string} source
 * @param {string} path
 * @param {Record<string, any>} body
 * @param {string} [username]
 * @param {string} [space]
 */
export async function update(source, path, body, username, space) {
  try {
    const params = { source, path, space };
    if (username) params.username = username;
    const payload = { source, path, ...body };
    return await fetchJSON(getApiPath("quotas", params), {
      method: "PATCH",
      body: JSON.stringify(payload),
    });
  } catch (/** @type {any} */ err) {
    notify.showError(err.message || "Error updating quota");
    throw err;
  }
}

/**
 * @param {string} source
 * @param {string} path
 * @param {string} [username]
 * @param {string} [space]
 */
export async function remove(source, path, username, space) {
  try {
    const params = { source, path, space };
    if (username) params.username = username;
    await fetchURL(getApiPath("quotas", params), { method: "DELETE" });
  } catch (/** @type {any} */ err) {
    notify.showError(err.message || "Error deleting quota");
    throw err;
  }
}
