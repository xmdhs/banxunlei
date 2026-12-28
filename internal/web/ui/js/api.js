const STORAGE_KEY = "banxunlei_webui_token";

let currentToken = localStorage.getItem(STORAGE_KEY) || "";
let onAuthRequired = null;
const geoCache = new Map();

export function getToken() {
  return currentToken;
}

export function setToken(tok) {
  currentToken = String(tok || "").trim();
  localStorage.setItem(STORAGE_KEY, currentToken);
}

export function setAuthRequiredHandler(fn) {
  onAuthRequired = typeof fn === "function" ? fn : null;
}

const BASE_PATH = (() => {
  const p = location.pathname || "/";
  return p.endsWith("/") ? p : p.replace(/[^/]*$/, "");
})();

export function resolveAPI(path) {
  if (/^https?:\/\//i.test(path)) return path;
  return BASE_PATH + String(path || "").replace(/^\/+/, "");
}

export async function api(path, opts = {}) {
  const headers = Object.assign({}, opts.headers || {});
  if (currentToken) {
    headers["Authorization"] = "Bearer " + currentToken;
  }
  if (opts.body && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }
  const res = await fetch(resolveAPI(path), Object.assign({}, opts, { headers }));
  if (res.status === 401) {
    if (onAuthRequired) onAuthRequired();
    throw new Error("需要有效的 WebUI Token");
  }
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    data = { raw: text };
  }
  if (!res.ok) {
    throw new Error((data && data.error) || `HTTP ${res.status}`);
  }
  return data;
}

export function getCachedGeo(ip) {
  return geoCache.get(ip);
}

export function setCachedGeo(ip, info) {
  if (ip) geoCache.set(ip, info);
}

export async function fetchMissingGeo(ips, signal = undefined) {
  const missing = [];
  const seen = new Set();
  for (const raw of ips || []) {
    const ip = String(raw || "").trim();
    if (!ip || geoCache.has(ip) || seen.has(ip)) continue;
    seen.add(ip);
    missing.push(ip);
  }
  if (missing.length === 0) return false;
  try {
    const res = await api("/api/geoip/batch", {
      method: "POST",
      body: JSON.stringify({ ips: missing }),
      signal,
    });
    let updated = false;
    for (const [ip, info] of Object.entries(res || {})) {
      geoCache.set(ip, info);
      updated = true;
    }
    return updated;
  } catch {
    return false;
  }
}
