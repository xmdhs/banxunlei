import { html } from "../vendor/lit.min.js";

export const CHART_COLORS = [
  "#2563eb", "#16a34a", "#d97706", "#dc2626", "#7c3aed",
  "#0891b2", "#db2777", "#65a30d", "#ea580c", "#4f46e5",
];

export function safeHexColor(c) {
  const s = String(c || "").trim();
  if (/^#[0-9a-fA-F]{3}([0-9a-fA-F]{3})?([0-9a-fA-F]{2})?$/.test(s)) {
    return s;
  }
  return "";
}

export function fmtDurationMs(ms, zeroText = "-") {
  const v = Number(ms || 0);
  if (v <= 0) return zeroText;
  const days = Math.floor(v / (1000 * 60 * 60 * 24));
  if (days > 0) return `${days} 天`;
  const hours = Math.floor(v / (1000 * 60 * 60));
  if (hours > 0) return `${hours} 小时`;
  const mins = Math.floor(v / (1000 * 60));
  if (mins > 0) return `${mins} 分钟`;
  return `${Math.max(1, Math.floor(v / 1000))} 秒`;
}

export function fmtBytes(n) {
  const v = Number(n || 0);
  if (v <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  let val = v;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i++;
  }
  return `${val.toFixed(i === 0 ? 0 : 2)} ${units[i]}`;
}

export function fmtSpeed(n) {
  const v = Number(n || 0);
  if (v <= 0) return "0 B/s";
  return `${fmtBytes(v)}/s`;
}

export function fmtTime(ms) {
  if (!ms) return "-";
  const d = new Date(ms);
  return Number.isNaN(d.getTime()) ? String(ms) : d.toLocaleString();
}

export function fmtRemaining(expireMs) {
  const diff = expireMs - Date.now();
  if (diff <= 0) return "已过期";
  const sec = Math.floor(diff / 1000);
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (h > 0) return `剩余 ${h}h ${m}m`;
  if (m > 0) return `剩余 ${m}m`;
  return `剩余 ${sec}s`;
}

export function fmtPct(p) {
  const v = Math.max(0, Math.min(100, Number(p || 0) * 100));
  return `${v.toFixed(1)}%`;
}

export function fmtGeoShort(g) {
  if (!g || g.error) return "";
  if (g.private) return "局域网 / 保留地址";
  const loc = [g.country, g.region, g.city]
    .filter((v, i, arr) => v && arr.indexOf(v) === i)
    .join(" · ");
  return [loc, g.isp].filter(Boolean).join(" | ");
}

export function singleHostIPFromCIDR(cidr) {
  const s = String(cidr || "").trim();
  if (s.endsWith("/32")) return s.slice(0, -3);
  if (s.endsWith("/128")) return s.slice(0, -4);
  if (s && !s.includes("/")) return s;
  return "";
}

export function threatbookURL(ip) {
  return `https://x.threatbook.com/v5/ip/${encodeURIComponent(String(ip || ""))}`;
}

export function censysURL(ip) {
  return `https://search.censys.io/hosts/${encodeURIComponent(String(ip || ""))}`;
}

export function renderProgressBar(p, okColor = false) {
  const pct = Math.max(0, Math.min(100, Number(p || 0) * 100));
  return html`
    <div class="progress-wrap">
      <div class="progress-bar">
        <div
          class="progress-fill ${okColor ? "ok" : ""}"
          style="width:${pct.toFixed(1)}%"
        ></div>
      </div>
      <span class="muted">${pct.toFixed(1)}%</span>
    </div>
  `;
}
