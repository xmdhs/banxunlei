(() => {
  const STORAGE_KEY = "banxunlei_webui_token";
  const CHART_COLORS = [
    "#2563eb", "#16a34a", "#d97706", "#dc2626", "#7c3aed",
    "#0891b2", "#db2777", "#65a30d", "#ea580c", "#4f46e5"
  ];

  const state = {
    token: localStorage.getItem(STORAGE_KEY) || "",
    tab: "overview",
    autoRefreshTimer: null,
    activeTorrents: [],
    modules: [],

    activeBanPage: 1,
    activeBanTotal: 0,
    logPage: 1,
    logTotal: 0,
    logTorrentFilter: "",
    logTorrentLabel: "",
    torrentPage: 1,
    torrentTotal: 0,
    rankPage: 1,
    rankTotal: 0,
    chartDays: 7,
    lookupIP: "",
    btnRulesCategory: "deny",
    btnRulesPage: 1,
    btnRulesTotal: 0,

    cfgMode: "form",
    cfgObject: null,
    banCache: new Map(),
    geoCache: new Map(),
  };

  const $ = (id) => document.getElementById(id);

  function esc(s) {
    return String(s ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  const PURIFY_CFG = {
    USE_PROFILES: { html: true, svg: true },
    FORBID_TAGS: ["script", "iframe", "object", "embed", "form", "style", "link", "meta"],
    FORBID_ATTR: ["onerror", "onload", "onclick", "onmouseover", "onfocus", "onblur"],
  };

  function sanitizeHTML(html) {
    const raw = String(html ?? "");
    if (window.DOMPurify && typeof window.DOMPurify.sanitize === "function") {
      return window.DOMPurify.sanitize(raw, PURIFY_CFG);
    }
    return raw;
  }

  function setSafeHTML(el, html) {
    if (!el) return;
    el.innerHTML = sanitizeHTML(html);
  }

  function safeHexColor(c) {
    const s = String(c || "").trim();
    if (/^#[0-9a-fA-F]{3}([0-9a-fA-F]{3})?([0-9a-fA-F]{2})?$/.test(s)) {
      return s;
    }
    return "";
  }

  function fmtDurationMs(ms) {
    const v = Number(ms || 0);
    if (v <= 0) return "-";
    const days = Math.floor(v / (1000 * 60 * 60 * 24));
    if (days > 0) return `${days} 天`;
    const hours = Math.floor(v / (1000 * 60 * 60));
    if (hours > 0) return `${hours} 小时`;
    const mins = Math.floor(v / (1000 * 60));
    if (mins > 0) return `${mins} 分钟`;
    return `${Math.max(1, Math.floor(v / 1000))} 秒`;
  }

  function fmtBytes(n) {
    const v = Number(n || 0);
    if (v <= 0) return "0 B";
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let i = 0, val = v;
    while (val >= 1024 && i < units.length - 1) {
      val /= 1024;
      i++;
    }
    return `${val.toFixed(i === 0 ? 0 : 2)} ${units[i]}`;
  }

  function fmtSpeed(n) {
    const v = Number(n || 0);
    if (v <= 0) return "0 B/s";
    return `${fmtBytes(v)}/s`;
  }

  function fmtTime(ms) {
    if (!ms) return "-";
    return new Date(ms).toLocaleString();
  }

  function fmtRemaining(expireMs) {
    const diff = expireMs - Date.now();
    if (diff <= 0) return "已过期";
    const sec = Math.floor(diff / 1000);
    const h = Math.floor(sec / 3600);
    const m = Math.floor((sec % 3600) / 60);
    if (h > 0) return `剩余 ${h}h ${m}m`;
    if (m > 0) return `剩余 ${m}m`;
    return `剩余 ${sec}s`;
  }

  function fmtPct(p) {
    const v = Math.max(0, Math.min(100, Number(p || 0) * 100));
    return `${v.toFixed(1)}%`;
  }

  function progressBarHTML(p, okColor = false) {
    const pct = Math.max(0, Math.min(100, Number(p || 0) * 100));
    return `<div class="progress-wrap">
      <div class="progress-bar"><div class="progress-fill ${okColor ? "ok" : ""}" style="width:${pct.toFixed(1)}%"></div></div>
      <span class="muted">${pct.toFixed(1)}%</span>
    </div>`;
  }

  const BASE_PATH = (() => {
    const p = location.pathname || "/";
    return p.endsWith("/") ? p : p.replace(/[^/]*$/, "");
  })();

  function resolveAPI(path) {
    if (/^https?:\/\//i.test(path)) return path;
    return BASE_PATH + String(path || "").replace(/^\/+/, "");
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    if (state.token) {
      headers["Authorization"] = "Bearer " + state.token;
    }
    if (opts.body && !headers["Content-Type"]) {
      headers["Content-Type"] = "application/json";
    }
    const res = await fetch(resolveAPI(path), Object.assign({}, opts, { headers }));
    if (res.status === 401) {
      showTokenModal();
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


  function fmtGeoShort(g) {
    if (!g || g.error) return "";
    if (g.private) return "局域网 / 保留地址";
    const loc = [g.country, g.region, g.city]
      .filter((v, i, arr) => v && arr.indexOf(v) === i)
      .join(" · ");
    return [loc, g.isp].filter(Boolean).join(" | ");
  }

  async function enrichGeoElements(container) {
    const nodes = Array.from(container.querySelectorAll("[data-geo-ip]"));
    if (nodes.length === 0) return;
    const missing = [];
    const seen = new Set();
    for (const el of nodes) {
      const ip = el.dataset.geoIp;
      if (!ip) continue;
      if (state.geoCache.has(ip)) {
        const txt = fmtGeoShort(state.geoCache.get(ip));
        if (txt) el.textContent = txt;
      } else if (!seen.has(ip)) {
        seen.add(ip);
        missing.push(ip);
      }
    }
    if (missing.length === 0) return;
    try {
      const res = await api("/api/geoip/batch", { method: "POST", body: JSON.stringify({ ips: missing }) });
      for (const [ip, info] of Object.entries(res || {})) {
        state.geoCache.set(ip, info);
      }
      for (const el of nodes) {
        const ip = el.dataset.geoIp;
        if (state.geoCache.has(ip)) {
          const txt = fmtGeoShort(state.geoCache.get(ip));
          if (txt) el.textContent = txt;
        }
      }
    } catch {}
  }

  function showTokenModal() {
    $("token-input").value = state.token;
    $("token-modal").classList.remove("hidden");
    $("token-input").focus();
  }

  function hideTokenModal() {
    $("token-modal").classList.add("hidden");
  }

  function populateModuleSelects(modules) {
    if (!Array.isArray(modules)) return;
    state.modules = modules;
    for (const id of ["active-ban-module", "log-module"]) {
      const sel = $(id);
      const cur = sel.value;
      setSafeHTML(sel, `<option value="">全部模块</option>` +        modules.map((m) => `<option value="${esc(m)}">${esc(m)}</option>`).join(""));
      if (modules.includes(cur)) sel.value = cur;
    }
  }

  // ==================== 1. Overview & Active Torrents ====================
  async function loadOverview() {
    const [d, activeSnap] = await Promise.all([
      api("/api/overview"),
      api("/api/torrents/active"),
    ]);

    $("stat-active").textContent = d.active_ips ?? 0;
    $("stat-today").textContent = d.today_bans ?? 0;
    $("stat-total").textContent = d.total_bans ?? 0;
    $("stat-torrents").textContent = d.active_torrents ?? 0;
    $("stat-peers").textContent = d.active_peers ?? 0;
    $("stat-ext").textContent = d.external_rules ?? 0;
    populateModuleSelects(d.modules || []);

    const dot = $("qb-dot");
    dot.classList.toggle("ok", !!d.qb_connected);
    dot.classList.toggle("err", !d.qb_connected);
    $("qb-root").textContent = d.qb_root || "-";
    setSafeHTML($("qb-status"), d.qb_connected      ? `<span class="pill ok">已连接</span>`
      : `<span class="pill err">未连接</span>`);
    $("last-scan").textContent = d.last_scan_at ? "最近扫描: " + fmtTime(d.last_scan_at) : "尚未完成扫描";
    $("scan-err").textContent = d.last_scan_error || "无";
    $("scan-err").className = d.last_scan_error ? "v err-text" : "v muted";

    const b = d.btn || {};
    const sum = $("btn-summary");
    if (!b.enabled) {
      sum.textContent = "未启用";
      sum.className = "pill";
    } else if (b.config_success) {
      sum.textContent = "已连接";
      sum.className = "pill ok";
    } else {
      sum.textContent = "连接异常";
      sum.className = "pill warn";
    }
    $("btn-url").textContent = b.config_url || "-";
    $("btn-install-id").textContent = b.installation_id || "-";
    $("btn-submit").textContent = b.submit ? "已开启" : "已关闭";
    $("btn-result").textContent = b.config_result || "-";

    const grid = $("ability-grid");
    grid.textContent = "";
    const abilities = [...(b.abilities || [])].sort((a, c) =>
      String(a.name || "").localeCompare(String(c.name || ""))
    );
    abilities.forEach((ab) => {
      const div = document.createElement("div");
      div.className = "ability";
      const ok = !!ab.last_success;
      const msg = ab.last_message || "";
      const updatedAt = ab.last_update_at || 0;
      const isStandby = ok && !updatedAt && msg === "Standby";
      let pillClass = "ok";
      let pillText = "正常";
      if (!ok) {
        pillClass = "err";
        pillText = "异常";
      } else if (isStandby) {
        pillClass = "warn";
        pillText = "待同步";
      }
      setSafeHTML(div, `        <div class="ability-head">
          <span class="name">${esc(ab.name)}</span>
          <span class="pill ${pillClass}">${pillText}</span>
        </div>
        <div class="meta">${esc(msg || "-")}</div>
        <div class="meta">更新: ${fmtTime(updatedAt)}</div>
      `);
      grid.appendChild(div);
    });

    renderActiveTorrents(activeSnap);
  }

  function renderActiveTorrents(snap) {
    const list = (snap && snap.torrents) || [];
    state.activeTorrents = list;
    $("active-torrents-meta").textContent = snap && snap.updated_at
      ? `快照时间: ${fmtTime(snap.updated_at)} · 共 ${snap.total_torrents || 0} 个活跃种子 / ${snap.total_peers || 0} 个在线 Peer`
      : "尚未捕获活跃种子快照";

    const tbody = $("active-torrents-tbody");
    if (list.length === 0) {
      setSafeHTML(tbody, `<tr><td colspan="6" class="empty-state">当前无活跃上传/下载种子</td></tr>`);
      return;
    }
    setSafeHTML(tbody, list.map((t, idx) => `      <tr>
        <td>
          <strong>${esc(t.name || t.hash)}</strong>
          ${t.is_private ? `<span class="pill warn" style="margin-left:6px;">私种</span>` : ""}
          <div class="sub-line"><code>${esc(t.hash)}</code></div>
        </td>
        <td>${fmtBytes(t.size)}</td>
        <td>${progressBarHTML(t.progress, true)}</td>
        <td>${fmtSpeed(t.up_speed)}</td>
        <td><span class="pill ${t.peer_count > 0 ? "accent" : ""}">${t.peer_count}</span></td>
        <td>
          <button class="btn secondary sm" data-view-peers="${idx}" ${t.peer_count === 0 ? "disabled" : ""}>
            查看 Peers (${t.peer_count})
          </button>
        </td>
      </tr>
    `).join(""));

    tbody.querySelectorAll("[data-view-peers]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const t = state.activeTorrents[Number(btn.dataset.viewPeers)];
        if (t) openPeersModal(t);
      });
    });
  }

  function openPeersModal(torrent) {
    $("peers-modal-title").textContent = `在线 Peer · ${torrent.name || torrent.hash} (${torrent.peer_count})`;
    const tbody = $("peers-modal-tbody");
    const peers = torrent.peers || [];
    if (peers.length === 0) {
      setSafeHTML(tbody, `<tr><td colspan="7" class="empty-state">该种子当前无在线 Peer</td></tr>`);
    } else {
      setSafeHTML(tbody, peers.map((p) => `        <tr>
          <td><button class="ip-link" data-goto-ip="${esc(p.ip)}">${esc(p.ip)}:${p.port || 0}</button><div class="sub-line" data-geo-ip="${esc(p.ip)}"></div></td>
          <td>
            <div>${esc(p.client || "-")}</div>
            <div class="sub-line"><code>${esc(p.peer_id || "-")}</code></div>
          </td>
          <td>${progressBarHTML(p.progress)}</td>
          <td>
            <div>↑ ${fmtBytes(p.uploaded)}</div>
            <div class="sub-line">↓ ${fmtBytes(p.downloaded)}</div>
          </td>
          <td><code>${esc(p.flags || "-")}</code></td>
          <td>${p.banned ? `<span class="pill err">已封禁</span>` : `<span class="pill ok">正常</span>`}</td>
          <td>
            <div class="btn-group">
              <button class="btn secondary sm" data-goto-ip="${esc(p.ip)}">档案</button>
              ${p.banned ? "" : `<button class="btn danger sm" data-quick-ban="${esc(p.ip)}">封禁</button>`}
            </div>
          </td>
        </tr>
      `).join(""));
    }

    tbody.querySelectorAll("[data-goto-ip]").forEach((el) => {
      el.addEventListener("click", () => {
        $("peers-modal").classList.add("hidden");
        gotoIPLookup(el.dataset.gotoIp);
      });
    });
    tbody.querySelectorAll("[data-quick-ban]").forEach((el) => {
      el.addEventListener("click", () => {
        $("peers-modal").classList.add("hidden");
        openManualBanModal(el.dataset.quickBan);
      });
    });

    $("peers-modal").classList.remove("hidden");
    enrichGeoElements(tbody);
  }

  // ==================== 2. Active Bans & 3. Ban Logs ====================
  function renderBanRows(tbody, items, isActiveView) {
    if (!items || items.length === 0) {
      setSafeHTML(tbody, `<tr><td colspan="6" class="empty-state">暂无匹配的封禁记录</td></tr>`);
      return;
    }
    const now = Date.now();
    setSafeHTML(tbody, items.map((r) => {
      state.banCache.set(r.id, r);
      const isActive = !r.unbanned && r.expire_at > now;
      const statusPill = r.unbanned
        ? `<span class="pill">已解封</span>`
        : isActive
          ? `<span class="pill err">生效中 · ${fmtRemaining(r.expire_at)}</span>`
          : `<span class="pill">已过期</span>`;
      const tbUrl = `https://x.threatbook.com/v5/ip/${encodeURIComponent(r.peer_ip)}`;
      const censysUrl = `https://search.censys.io/hosts/${encodeURIComponent(r.peer_ip)}`;

      return `
        <tr>
          <td>
            <button class="ip-link" data-goto-ip="${esc(r.peer_ip)}">${esc(r.peer_ip)}${r.peer_port ? ":" + r.peer_port : ""}</button>
            <div class="sub-line" data-geo-ip="${esc(r.peer_ip)}"></div>
            <div class="sub-line">
              <a href="${tbUrl}" target="_blank" rel="noopener">微步</a> ·
              <a href="${censysUrl}" target="_blank" rel="noopener">Censys</a>
            </div>
          </td>
          <td>
            <div>${esc(r.peer_client_name || "-")}</div>
            <div class="sub-line"><code>${esc(r.peer_id || "-")}</code></div>
          </td>
          <td>
            <span class="pill accent">${esc(r.module || "-")}</span>
            <div class="sub-line"><code>${esc(r.rule || "-")}</code></div>
            ${r.description ? `<div class="sub-line">${esc(r.description)}</div>` : ""}
          </td>
          <td>
            <div>${esc(r.torrent_name || "-")} ${r.torrent_is_private ? `<span class="pill warn">私种</span>` : ""}</div>
            <div class="sub-line">↑ ${fmtBytes(r.to_peer_traffic)} / ↓ ${fmtBytes(r.from_peer_traffic)} ${r.peer_flag ? `· <code>${esc(r.peer_flag)}</code>` : ""}</div>
            ${progressBarHTML(r.peer_progress)}
          </td>
          <td>
            ${statusPill}
            <div class="sub-line">封禁: ${fmtTime(r.ban_at)}</div>
            <div class="sub-line">到期: ${fmtTime(r.expire_at)}</div>
          </td>
          <td>
            <div class="btn-group">
              <button class="btn secondary sm" data-ban-detail="${r.id}">详情</button>
              <button class="btn secondary sm" data-goto-ip="${esc(r.peer_ip)}">档案</button>
              ${isActive ? `<button class="btn danger sm" data-unban-ip="${esc(r.peer_ip)}">解封</button>` : ""}
            </div>
          </td>
        </tr>
      `;
    }).join(""));

    tbody.querySelectorAll("[data-goto-ip]").forEach((el) => {
      el.addEventListener("click", () => gotoIPLookup(el.dataset.gotoIp));
    });
    tbody.querySelectorAll("[data-ban-detail]").forEach((el) => {
      el.addEventListener("click", () => {
        const rec = state.banCache.get(Number(el.dataset.banDetail));
        if (rec) openBanDetailModal(rec);
      });
    });
    enrichGeoElements(tbody);
    tbody.querySelectorAll("[data-unban-ip]").forEach((el) => {
      el.addEventListener("click", async () => {
        const ip = el.dataset.unbanIp;
        if (!confirm(`确定解封 IP ${ip} 吗？`)) return;
        try {
          await api("/api/bans/unban", { method: "POST", body: JSON.stringify({ ip }) });
          if (isActiveView) await loadActiveBans();
          else await loadBanLogs();
          await loadOverview();
        } catch (err) {
          alert("解封失败: " + err.message);
        }
      });
    });
  }

  function openBanDetailModal(r) {
    let sdText = r.structured_data || "{}";
    try {
      sdText = JSON.stringify(JSON.parse(sdText), null, 2);
    } catch {}
    setSafeHTML($("detail-modal-body"), `      <div class="kv-list" style="margin-bottom:12px;">
        <div><span class="k">IP:端口</span><span class="v"><code>${esc(r.peer_ip)}:${r.peer_port || 0}</code></span></div>
        <div><span class="k">模块 / 规则</span><span class="v">${esc(r.module)} / <code>${esc(r.rule)}</code></span></div>
        <div><span class="k">客户端</span><span class="v">${esc(r.peer_client_name || "-")}</span></div>
        <div><span class="k">PeerID</span><span class="v"><code>${esc(r.peer_id || "-")}</code></span></div>
        <div><span class="k">种子名称</span><span class="v">${esc(r.torrent_name || "-")}</span></div>
        <div><span class="k">InfoHash</span><span class="v"><code>${esc(r.torrent_hash || "-")}</code></span></div>
        <div><span class="k">Peer 进度 / 本地进度</span><span class="v">${fmtPct(r.peer_progress)} / ${fmtPct(r.downloader_progress)}</span></div>
        <div><span class="k">可上报 BTN</span><span class="v">${r.reportable ? "是" : "否"}</span></div>
      </div>
      <div class="muted" style="margin-bottom:6px;">规则命中上下文 (structured_data)</div>
      <pre class="json-view">${esc(sdText)}</pre>
    `);
    $("detail-modal").classList.remove("hidden");
  }

  async function loadActiveBans() {
    const q = encodeURIComponent($("active-ban-search").value.trim());
    const mod = encodeURIComponent($("active-ban-module").value);
    const [sortBy, order] = ($("active-ban-sort").value || "ban_at:desc").split(":");
    const data = await api(`/api/bans?active=1&q=${q}&module=${mod}&sort=${sortBy}&order=${order}&page=${state.activeBanPage}&pageSize=20`);
    state.activeBanTotal = data.total || 0;
    const totalPages = Math.max(1, Math.ceil(state.activeBanTotal / (data.pageSize || 20)));
    $("active-page-info").textContent = `第 ${state.activeBanPage} / ${totalPages} 页（共 ${state.activeBanTotal} 条生效记录）`;
    $("active-page-prev").disabled = state.activeBanPage <= 1;
    $("active-page-next").disabled = state.activeBanPage >= totalPages;
    renderBanRows($("active-bans-tbody"), data.items || [], true);
  }

  async function loadBanLogs() {
    const q = encodeURIComponent($("log-search").value.trim());
    const mod = encodeURIComponent($("log-module").value);
    const tor = encodeURIComponent(state.logTorrentFilter || "");
    const badge = $("log-torrent-filter");
    if (state.logTorrentFilter) {
      $("log-torrent-label").textContent = "种子: " + (state.logTorrentLabel || state.logTorrentFilter);
      badge.classList.remove("hidden");
    } else {
      badge.classList.add("hidden");
    }
    const data = await api(`/api/bans?active=0&q=${q}&module=${mod}&torrent=${tor}&page=${state.logPage}&pageSize=20`);
    state.logTotal = data.total || 0;
    const totalPages = Math.max(1, Math.ceil(state.logTotal / (data.pageSize || 20)));
    $("log-page-info").textContent = `第 ${state.logPage} / ${totalPages} 页（共 ${state.logTotal} 条历史记录）`;
    $("log-page-prev").disabled = state.logPage <= 1;
    $("log-page-next").disabled = state.logPage >= totalPages;
    renderBanRows($("logs-tbody"), data.items || [], false);
  }

  // ==================== 4. Torrent Stats ====================
  async function loadTorrentStats() {
    const q = encodeURIComponent($("torrent-stat-search").value.trim());
    const data = await api(`/api/stats/torrents?q=${q}&page=${state.torrentPage}&pageSize=20`);
    state.torrentTotal = data.total || 0;
    const totalPages = Math.max(1, Math.ceil(state.torrentTotal / (data.pageSize || 20)));
    $("torrent-page-info").textContent = `第 ${state.torrentPage} / ${totalPages} 页（共 ${state.torrentTotal} 个种子）`;
    $("torrent-page-prev").disabled = state.torrentPage <= 1;
    $("torrent-page-next").disabled = state.torrentPage >= totalPages;

    const tbody = $("torrent-stats-tbody");
    const items = data.items || [];
    if (items.length === 0) {
      setSafeHTML(tbody, `<tr><td colspan="7" class="empty-state">暂无种子封禁统计数据</td></tr>`);
      return;
    }
    setSafeHTML(tbody, items.map((t) => {
      const key = t.torrent_hash || t.torrent_name;
      return `
        <tr>
          <td>
            <strong>${esc(t.torrent_name || t.torrent_hash)}</strong>
            ${t.torrent_is_private ? `<span class="pill warn" style="margin-left:6px;">私种</span>` : ""}
            ${t.torrent_hash ? `<div class="sub-line"><code>${esc(t.torrent_hash)}</code></div>` : ""}
          </td>
          <td>${fmtBytes(t.torrent_size)}</td>
          <td><span class="pill err">${t.ban_count}</span></td>
          <td>${t.unique_ips}</td>
          <td>${fmtBytes(t.total_uploaded)}</td>
          <td>${fmtTime(t.last_ban_at)}</td>
          <td>
            <button class="btn secondary sm" data-filter-torrent="${esc(key)}" data-filter-label="${esc(t.torrent_name || key)}">
              查看日志
            </button>
          </td>
        </tr>
      `;
    }).join(""));

    tbody.querySelectorAll("[data-filter-torrent]").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.logTorrentFilter = btn.dataset.filterTorrent;
        state.logTorrentLabel = btn.dataset.filterLabel;
        state.logPage = 1;
        switchTab("ban-logs", {
          torrent: state.logTorrentFilter,
          label: state.logTorrentLabel,
        });
      });
    });
  }

  // ==================== 5. IP Lookup & History ====================
  function gotoIPLookup(ip) {
    const targetIP = (ip || "").trim();
    state.lookupIP = targetIP;
    $("ip-lookup-input").value = targetIP;
    switchTab("ip-lookup", { ip: targetIP });
  }

  async function loadIPLookup(ip) {
    ip = (ip || "").trim();
    state.lookupIP = ip;
    if (!ip) {
      $("ip-lookup-empty").classList.remove("hidden");
      $("ip-lookup-content").classList.add("hidden");
      $("ip-link-threatbook").classList.add("hidden");
      $("ip-link-censys").classList.add("hidden");
      return;
    }
    $("ip-lookup-empty").classList.add("hidden");
    $("ip-lookup-content").classList.remove("hidden");
    $("ip-link-threatbook").href = `https://x.threatbook.com/v5/ip/${encodeURIComponent(ip)}`;
    $("ip-link-censys").href = `https://search.censys.io/hosts/${encodeURIComponent(ip)}`;
    $("ip-link-threatbook").classList.remove("hidden");
    $("ip-link-censys").classList.remove("hidden");

    $("ip-geo-badge").textContent = "查询中";
    $("ip-geo-badge").className = "pill";
    setSafeHTML($("ip-geo-kv"), `<div class="muted">查询中...</div>`);
    api(`/api/geoip?ip=${encodeURIComponent(ip)}`).then((g) => {
      state.geoCache.set(ip, g);
      if (g.error) {
        $("ip-geo-badge").textContent = "查询失败";
        $("ip-geo-badge").className = "pill warn";
        setSafeHTML($("ip-geo-kv"), `<div class="muted">${esc(g.error)}</div>`);
        return;
      }
      $("ip-geo-badge").textContent = g.private ? "私有/保留 IP" : (g.country || "已解析");
      $("ip-geo-badge").className = "pill ok";
      const coord = (g.latitude && g.longitude) ? `${g.latitude}, ${g.longitude}` : "-";
      setSafeHTML($("ip-geo-kv"), `        <div><span class="k">国家 / 地区</span><span class="v">${esc(g.country || "-")}</span></div>
        <div><span class="k">省 / 州</span><span class="v">${esc(g.region || "-")}</span></div>
        <div><span class="k">城市</span><span class="v">${esc(g.city || "-")}</span></div>
        <div><span class="k">运营商 (ISP)</span><span class="v">${esc(g.isp || "-")}</span></div>
        <div><span class="k">经纬度</span><span class="v">${esc(coord)}</span></div>
      `);
    }).catch((err) => {
      $("ip-geo-badge").textContent = "不可用";
      $("ip-geo-badge").className = "pill";
      setSafeHTML($("ip-geo-kv"), `<div class="muted">${esc(err.message)}</div>`);
    });

    setSafeHTML($("ip-local-bans"), `<div class="muted">加载中...</div>`);
    setSafeHTML($("ip-local-swarm"), `<div class="muted">加载中...</div>`);
    setSafeHTML($("ip-local-pcb"), `<div class="muted">加载中...</div>`);
    setSafeHTML($("ip-btn-info"), `<div class="muted">查询中...</div>`);
    setSafeHTML($("ip-btn-comments"), `<div class="muted">加载中...</div>`);

    try {
      const local = await api(`/api/ip/history?ip=${encodeURIComponent(ip)}`);
      renderIPLocalDetail(local);
    } catch (err) {
      setSafeHTML($("ip-local-bans"), `<div class="err-text">查询本地记录失败: ${esc(err.message)}</div>`);
    }

    // BTN IP profile
    try {
      const info = await api(`/api/btn/ip?ip=${encodeURIComponent(ip)}`);
      $("ip-btn-badge").textContent = "已获取";
      $("ip-btn-badge").className = "pill ok";
      renderBTNIPProfile(info);
    } catch (err) {
      $("ip-btn-badge").textContent = "不可用";
      $("ip-btn-badge").className = "pill";
      setSafeHTML($("ip-btn-info"), `<div class="muted">${esc(err.message)}</div>`);
    }

    // BTN Comments
    await loadBTNComments(ip);
  }

  function renderBTNBanRows(records, limit) {
    const list = Array.isArray(records) ? records : [];
    const shown = limit > 0 ? list.slice(0, limit) : list;
    if (shown.length === 0) {
      return `<div class="empty-state">暂无社区封禁记录</div>`;
    }
    return `
      <div class="btn-records-wrap">
        <table>
          <thead>
            <tr>
              <th>时间</th>
              <th>客户端 / 端口</th>
              <th>规则 / 说明</th>
              <th>种子 / 流量 / 进度</th>
            </tr>
          </thead>
          <tbody>
            ${shown.map((r) => `
              <tr>
                <td style="white-space:nowrap;">${esc(fmtTime(r.populate_time || r.ban_time || r.time))}</td>
                <td>
                  <div>${esc(r.peer_client_name || "-")}</div>
                  <div class="sub-line">
                    ${r.peer_port ? `端口 ${esc(r.peer_port)}` : ""}
                    ${r.peer_id ? ` · <code>${esc(r.peer_id)}</code>` : ""}
                  </div>
                </td>
                <td>
                  ${r.rule ? `<code>${esc(r.rule)}</code>` : `<span class="muted">-</span>`}
                  ${r.description ? `<div class="sub-line">${esc(r.description)}</div>` : ""}
                </td>
                <td>
                  <div>${r.torrent ? `<code>${esc(r.torrent)}</code>` : `<span class="muted">-</span>`}</div>
                  <div class="sub-line">↑ ${fmtBytes(r.to_peer_traffic)} / ↓ ${fmtBytes(r.from_peer_traffic)} (${fmtPct(r.peer_progress)})</div>
                </td>
              </tr>
            `).join("")}
          </tbody>
        </table>
      </div>
    `;
  }

  function renderBTNSwarmRows(records, limit) {
    const list = Array.isArray(records) ? records : [];
    const shown = limit > 0 ? list.slice(0, limit) : list;
    if (shown.length === 0) {
      return `<div class="empty-state">暂无社区 Swarm 观测记录</div>`;
    }
    return `
      <div class="btn-records-wrap">
        <table>
          <thead>
            <tr>
              <th>首次 / 最后观测</th>
              <th>客户端 / 端口</th>
              <th>种子 / 流量 / 进度</th>
            </tr>
          </thead>
          <tbody>
            ${shown.map((r) => `
              <tr>
                <td style="white-space:nowrap;">
                  <div>${esc(fmtTime(r.first_time_seen))}</div>
                  <div class="sub-line">${esc(fmtTime(r.last_time_seen))}</div>
                </td>
                <td>
                  <div>${esc(r.peer_client_name || "-")}</div>
                  <div class="sub-line">${r.peer_port ? `端口 ${esc(r.peer_port)}` : "-"}</div>
                </td>
                <td>
                  <div>${r.torrent ? `<code>${esc(r.torrent)}</code>` : `<span class="muted">-</span>`}</div>
                  <div class="sub-line">↑ ${fmtBytes(r.to_peer_traffic)} / ↓ ${fmtBytes(r.from_peer_traffic)} (${fmtPct(r.peer_progress)})</div>
                </td>
              </tr>
            `).join("")}
          </tbody>
        </table>
      </div>
    `;
  }

  function openBTNRecordsModal(title, htmlContent) {
    $("btn-records-title").textContent = title;
    setSafeHTML($("btn-records-body"), htmlContent);
    $("btn-records-modal").classList.remove("hidden");
  }

  function renderBTNIPProfile(rawInfo) {
    const box = $("ip-btn-info");
    const info = (rawInfo && typeof rawInfo === "object")
      ? (rawInfo.lookup && rawInfo.lookup.activity ? rawInfo.lookup.activity : (rawInfo.data && typeof rawInfo.data === "object" && !Array.isArray(rawInfo.data) ? rawInfo.data : rawInfo))
      : null;

    if (!info || typeof info !== "object") {
      setSafeHTML(box, `<div class="muted">BTN 社区暂无该 IP 的档案数据</div>`);
      return;
    }

    const baseColor = safeHexColor(info.color);
    const labelDetails = Array.isArray(info.label_details) ? info.label_details : [];
    const labels = Array.isArray(info.labels) ? info.labels : [];

    let labelsHTML = "";
    if (labelDetails.length > 0) {
      labelsHTML = labelDetails.map((d) => {
        const c = safeHexColor(d && d.color) || baseColor;
        const dotStyle = c ? ` style="background:${c};"` : "";
        const metaParts = [];
        if (d && d.type) metaParts.push(d.type);
        if (d && d.source) metaParts.push(d.source);
        const meta = metaParts.length ? `<span class="btn-label-meta">(${esc(metaParts.join(" / "))})</span>` : "";
        return `<span class="btn-label-chip"><span class="btn-label-dot"${dotStyle}></span><span>${esc((d && d.name) || "-")}</span>${meta}</span>`;
      }).join("");
    } else if (labels.length > 0) {
      labelsHTML = labels.map((l) => {
        const dotStyle = baseColor ? ` style="background:${baseColor};"` : "";
        return `<span class="btn-label-chip"><span class="btn-label-dot"${dotStyle}></span><span>${esc(l)}</span></span>`;
      }).join("");
    } else {
      labelsHTML = `<span class="pill">暂无社区标签</span>`;
    }

    const bans = info.bans && typeof info.bans === "object" ? info.bans : null;
    const swarms = info.swarms && typeof info.swarms === "object" ? info.swarms : null;
    const traffic = info.traffic && typeof info.traffic === "object" ? info.traffic : null;
    const torrents = info.torrents && typeof info.torrents === "object" ? info.torrents : null;

    const statsCards = [];
    if (bans) {
      statsCards.push(`
        <div class="btn-stat-card">
          <div class="btn-stat-label">社区封禁次数</div>
          <div class="btn-stat-val">${Number(bans.total || 0).toLocaleString()}</div>
          <div class="btn-stat-sub">窗口：${esc(fmtDurationMs(bans.duration))}</div>
        </div>
      `);
    }
    if (swarms) {
      statsCards.push(`
        <div class="btn-stat-card">
          <div class="btn-stat-label">Swarm 观测数</div>
          <div class="btn-stat-val">${Number(swarms.total || 0).toLocaleString()}</div>
          <div class="btn-stat-sub">下载 ${Number(swarms.concurrent_download_torrents_count || 0)} / 做种 ${Number(swarms.concurrent_seeding_torrents_count || 0)}</div>
        </div>
      `);
    }
    if (traffic) {
      statsCards.push(`
        <div class="btn-stat-card">
          <div class="btn-stat-label">社区分享率</div>
          <div class="btn-stat-val">${Number(traffic.share_ratio || 0).toFixed(2)}</div>
          <div class="btn-stat-sub">↑ ${fmtBytes(traffic.to_peer_traffic)} / ↓ ${fmtBytes(traffic.from_peer_traffic)}</div>
        </div>
      `);
    }
    if (torrents) {
      statsCards.push(`
        <div class="btn-stat-card">
          <div class="btn-stat-label">关联种子数</div>
          <div class="btn-stat-val">${Number(torrents.count || 0).toLocaleString()}</div>
          <div class="btn-stat-sub">窗口：${esc(fmtDurationMs(torrents.duration))}</div>
        </div>
      `);
    }

    const banRecords = bans && Array.isArray(bans.records) ? bans.records : [];
    const swarmRecords = swarms && Array.isArray(swarms.records) ? swarms.records : [];
    const hasBansTab = bans !== null;
    const hasSwarmsTab = swarms !== null;
    const defaultTab = hasBansTab ? "bans" : (hasSwarmsTab ? "swarms" : "");

    let subtabsHTML = "";
    if (hasBansTab || hasSwarmsTab) {
      subtabsHTML = `
        <div class="btn-subtabs">
          <div class="btn-subtab-group">
            ${hasBansTab ? `<button type="button" class="btn-subtab ${defaultTab === "bans" ? "active" : ""}" data-btn-subtab="bans">封禁记录 (${banRecords.length})</button>` : ""}
            ${hasSwarmsTab ? `<button type="button" class="btn-subtab ${defaultTab === "swarms" ? "active" : ""}" data-btn-subtab="swarms">Swarm 记录 (${swarmRecords.length})</button>` : ""}
          </div>
          <button type="button" class="btn secondary sm hidden" id="btn-view-all-records">查看全部记录</button>
        </div>
        <div id="btn-subtab-panel"></div>
      `;
    }

    const rawJSON = JSON.stringify(rawInfo, null, 2);
    setSafeHTML(box, `
      <div class="btn-profile">
        <div class="btn-label-list">${labelsHTML}</div>
        ${statsCards.length ? `<div class="btn-summary-grid">${statsCards.join("")}</div>` : ""}
        ${subtabsHTML}
        <details class="btn-raw-details">
          <summary>查看原始 JSON 数据</summary>
          <pre class="json-view">${esc(rawJSON)}</pre>
        </details>
      </div>
    `);

    const panel = box.querySelector("#btn-subtab-panel");
    const viewAllBtn = box.querySelector("#btn-view-all-records");
    const INLINE_LIMIT = 8;

    const showSubtab = (key) => {
      if (!panel) return;
      box.querySelectorAll("[data-btn-subtab]").forEach((b) => {
        b.classList.toggle("active", b.dataset.btnSubtab === key);
      });
      if (key === "bans") {
        setSafeHTML(panel, renderBTNBanRows(banRecords, INLINE_LIMIT));
        if (viewAllBtn) {
          if (banRecords.length > INLINE_LIMIT) {
            viewAllBtn.textContent = `查看全部 ${banRecords.length} 条封禁记录`;
            viewAllBtn.classList.remove("hidden");
            viewAllBtn.onclick = () => openBTNRecordsModal(`BTN 社区封禁记录（共 ${banRecords.length} 条）`, renderBTNBanRows(banRecords, 0));
          } else {
            viewAllBtn.classList.add("hidden");
          }
        }
      } else if (key === "swarms") {
        setSafeHTML(panel, renderBTNSwarmRows(swarmRecords, INLINE_LIMIT));
        if (viewAllBtn) {
          if (swarmRecords.length > INLINE_LIMIT) {
            viewAllBtn.textContent = `查看全部 ${swarmRecords.length} 条 Swarm 记录`;
            viewAllBtn.classList.remove("hidden");
            viewAllBtn.onclick = () => openBTNRecordsModal(`BTN 社区 Swarm 记录（共 ${swarmRecords.length} 条）`, renderBTNSwarmRows(swarmRecords, 0));
          } else {
            viewAllBtn.classList.add("hidden");
          }
        }
      }
    };

    if (defaultTab) {
      showSubtab(defaultTab);
      box.querySelectorAll("[data-btn-subtab]").forEach((b) => {
        b.addEventListener("click", () => showSubtab(b.dataset.btnSubtab));
      });
    }
  }

  function renderIPLocalDetail(local) {
    const bans = local.bans || [];
    $("ip-bans-count").textContent = `${bans.length} 条`;
    if (bans.length === 0) {
      setSafeHTML($("ip-local-bans"), `<div class="muted">本地暂无该 IP 的封禁记录</div>`);
    } else {
      setSafeHTML($("ip-local-bans"), `        <table>
          <thead><tr><th>时间</th><th>模块 / 规则</th><th>客户端</th><th>种子 / 上传</th></tr></thead>
          <tbody>
            ${bans.slice(0, 15).map((b) => `
              <tr>
                <td>${fmtTime(b.ban_at)}</td>
                <td><span class="pill accent">${esc(b.module)}</span><div class="sub-line"><code>${esc(b.rule)}</code></div></td>
                <td>${esc(b.peer_client_name || "-")}<div class="sub-line"><code>${esc(b.peer_id || "-")}</code></div></td>
                <td>${esc(b.torrent_name || "-")}<div class="sub-line">↑ ${fmtBytes(b.to_peer_traffic)} (${fmtPct(b.peer_progress)})</div></td>
              </tr>
            `).join("")}
          </tbody>
        </table>
      `);
    }

    const swarm = local.swarm || [];
    $("ip-swarm-count").textContent = `${swarm.length} 条`;
    if (swarm.length === 0) {
      setSafeHTML($("ip-local-swarm"), `<div class="muted">本地暂无 Swarm 观测记录（仅启用 BTN Swarm 上报时采集）</div>`);
    } else {
      setSafeHTML($("ip-local-swarm"), `        <table>
          <thead><tr><th>客户端 / PeerID</th><th>进度</th><th>累计上传 / 下载</th><th>最后观测</th></tr></thead>
          <tbody>
            ${swarm.slice(0, 15).map((s) => `
              <tr>
                <td>${esc(s.peer_client_name || "-")}<div class="sub-line"><code>${esc(s.peer_id || "-")}</code></div></td>
                <td>${fmtPct(s.peer_progress)}</td>
                <td>↑ ${fmtBytes(s.to_peer_traffic)} / ↓ ${fmtBytes(s.from_peer_traffic)}</td>
                <td>${fmtTime(s.last_time_seen)}</td>
              </tr>
            `).join("")}
          </tbody>
        </table>
      `);
    }

    const pcb = local.pcb || [];
    $("ip-pcb-count").textContent = `${pcb.length} 条`;
    if (pcb.length === 0) {
      setSafeHTML($("ip-local-pcb"), `<div class="muted">本地暂无该 IP 的 PCB 追踪记录</div>`);
    } else {
      setSafeHTML($("ip-local-pcb"), `        <table>
          <thead><tr><th>Key</th><th>累计追踪上传</th><th>上次进度</th><th>最后活跃</th></tr></thead>
          <tbody>
            ${pcb.slice(0, 15).map((p) => `
              <tr>
                <td><code>${esc(p.key)}</code></td>
                <td>${fmtBytes(p.tracking_uploaded)}</td>
                <td>${fmtPct(p.last_report_progress)}</td>
                <td>${fmtTime(p.last_time_seen)}</td>
              </tr>
            `).join("")}
          </tbody>
        </table>
      `);
    }
  }

  async function loadBTNComments(ip) {
    try {
      const data = await api(`/api/btn/comments?scope=${encodeURIComponent(ip)}&page=0&size=20`);
      const list = Array.isArray(data) ? data : (data.content || data.items || data.data || []);
      if (!list || list.length === 0) {
        setSafeHTML($("ip-btn-comments"), `<div class="muted">暂无社区评论</div>`);
        return;
      }
      setSafeHTML($("ip-btn-comments"), list.map((c) => `        <div class="comment-item">
          <div style="display:flex;justify-content:space-between;align-items:center;gap:8px;">
            <div>
              <strong>${esc(c.author || c.user || "匿名")}</strong>
              ${c.tag ? `<span class="pill accent" style="margin-left:6px;">${esc(c.tag)}</span>` : ""}
              <span class="muted" style="margin-left:8px;">${esc(c.createdAt || c.created_at || "")}</span>
            </div>
            ${c.id ? `<button class="btn danger sm" data-del-comment="${c.id}">删除</button>` : ""}
          </div>
          <div style="margin-top:4px;">${esc(c.content || c.comment || "")}</div>
        </div>
      `).join(""));

      $("ip-btn-comments").querySelectorAll("[data-del-comment]").forEach((btn) => {
        btn.addEventListener("click", async () => {
          if (!confirm("确定删除该评论吗？")) return;
          try {
            await api(`/api/btn/comments/${btn.dataset.delComment}`, { method: "DELETE" });
            await loadBTNComments(ip);
          } catch (err) {
            alert("删除失败: " + err.message);
          }
        });
      });
    } catch (err) {
      setSafeHTML($("ip-btn-comments"), `<div class="muted">无法加载 BTN 评论: ${esc(err.message)}</div>`);
    }
  }

  // ==================== 6. Metrics & Top IP Ranks ====================
  async function loadMetrics() {
    await Promise.all([loadCharts(), loadRanks()]);
  }

  async function loadCharts() {
    const data = await api(`/api/stats/charts?days=${state.chartDays}`);
    renderDailyChart(data.daily || []);
    renderModuleDonut(data.by_module || []);
    renderTopClientsBar(data.top_clients || []);
  }

  function renderDailyChart(daily) {
    const box = $("chart-daily");
    const total = daily.reduce((s, d) => s + (d.count || 0), 0);
    $("chart-trend-total").textContent = `区间合计 ${total} 次`;
    if (daily.length === 0 || total === 0) {
      setSafeHTML(box, `<div class="empty-state">该时间范围内暂无封禁记录</div>`);
      return;
    }

    const W = 540, H = 210, padL = 34, padR = 14, padT = 18, padB = 34;
    const plotW = W - padL - padR;
    const plotH = H - padT - padB;
    const maxVal = Math.max(1, ...daily.map((d) => d.count));
    const step = plotW / daily.length;
    const barW = Math.max(4, Math.min(28, step * 0.62));
    const labelEvery = daily.length <= 10 ? 1 : daily.length <= 16 ? 2 : 5;

    let bars = "";
    let labels = "";
    daily.forEach((d, i) => {
      const h = (d.count / maxVal) * plotH;
      const x = padL + i * step + (step - barW) / 2;
      const y = padT + plotH - h;
      bars += `<rect x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${barW.toFixed(1)}" height="${Math.max(1, h).toFixed(1)}" rx="3" fill="#2563eb"><title>${esc(d.date)}: ${d.count}</title></rect>`;
      if (d.count > 0 && daily.length <= 14) {
        bars += `<text x="${(x + barW / 2).toFixed(1)}" y="${(y - 4).toFixed(1)}" text-anchor="middle" font-size="10" fill="#475569">${d.count}</text>`;
      }
      if (i % labelEvery === 0 || i === daily.length - 1) {
        labels += `<text x="${(x + barW / 2).toFixed(1)}" y="${H - 10}" text-anchor="middle" font-size="10" fill="#64748b">${esc(d.date.slice(5))}</text>`;
      }
    });

    setSafeHTML(box, `      <svg viewBox="0 0 ${W} ${H}" preserveAspectRatio="xMidYMid meet">
        <line x1="${padL}" y1="${padT}" x2="${padL}" y2="${padT + plotH}" stroke="#e2e8f0" />
        <line x1="${padL}" y1="${padT + plotH}" x2="${W - padR}" y2="${padT + plotH}" stroke="#cbd5e1" />
        <text x="${padL - 6}" y="${padT + 4}" text-anchor="end" font-size="10" fill="#64748b">${maxVal}</text>
        <text x="${padL - 6}" y="${padT + plotH}" text-anchor="end" font-size="10" fill="#64748b">0</text>
        ${bars}
        ${labels}
      </svg>
    `);
  }

  function renderModuleDonut(modules) {
    const box = $("chart-modules");
    const legend = $("chart-modules-legend");
    const total = modules.reduce((s, m) => s + (m.count || 0), 0);
    if (modules.length === 0 || total === 0) {
      setSafeHTML(box, `<div class="empty-state">暂无模块分布数据</div>`);
      legend.textContent = "";
      return;
    }

    const r = 64, cx = 90, cy = 90, circ = 2 * Math.PI * r;
    let offset = 0;
    let segs = "";
    modules.forEach((m, i) => {
      const frac = m.count / total;
      const len = frac * circ;
      const color = CHART_COLORS[i % CHART_COLORS.length];
      segs += `<circle cx="${cx}" cy="${cy}" r="${r}" fill="none" stroke="${color}" stroke-width="22" stroke-dasharray="${len.toFixed(2)} ${(circ - len).toFixed(2)}" stroke-dashoffset="${(-offset).toFixed(2)}" transform="rotate(-90 ${cx} ${cy})"><title>${esc(m.name)}: ${m.count}</title></circle>`;
      offset += len;
    });

    setSafeHTML(box, `      <svg viewBox="0 0 180 180" style="max-width:190px;">
        ${segs}
        <text x="${cx}" y="${cy - 4}" text-anchor="middle" font-size="18" font-weight="700" fill="#1e293b">${total}</text>
        <text x="${cx}" y="${cy + 14}" text-anchor="middle" font-size="11" fill="#64748b">总命中</text>
      </svg>
    `);

    setSafeHTML(legend, modules.map((m, i) => {
      const color = CHART_COLORS[i % CHART_COLORS.length];
      const pct = ((m.count / total) * 100).toFixed(1);
      return `
        <div class="legend-item">
          <div class="legend-left">
            <span class="legend-swatch" style="background:${color}"></span>
            <span>${esc(m.name)}</span>
          </div>
          <span class="muted">${m.count} (${pct}%)</span>
        </div>
      `;
    }).join(""));
  }

  function renderTopClientsBar(clients) {
    const box = $("chart-clients");
    if (clients.length === 0) {
      setSafeHTML(box, `<div class="empty-state">暂无被封客户端统计</div>`);
      return;
    }
    const maxVal = Math.max(1, ...clients.map((c) => c.count));
    setSafeHTML(box, clients.map((c) => `      <div class="bar-row">
        <div class="bar-label" title="${esc(c.name)}">${esc(c.name)}</div>
        <div class="bar-track"><div class="bar-fill" style="width:${((c.count / maxVal) * 100).toFixed(1)}%"></div></div>
        <div class="bar-val">${c.count}</div>
      </div>
    `).join(""));
  }

  async function loadRanks() {
    const q = encodeURIComponent($("rank-search").value.trim());
    const data = await api(`/api/stats/ranks?q=${q}&page=${state.rankPage}&pageSize=20`);
    state.rankTotal = data.total || 0;
    const totalPages = Math.max(1, Math.ceil(state.rankTotal / (data.pageSize || 20)));
    $("rank-page-info").textContent = `第 ${state.rankPage} / ${totalPages} 页（共 ${state.rankTotal} 个 IP）`;
    $("rank-page-prev").disabled = state.rankPage <= 1;
    $("rank-page-next").disabled = state.rankPage >= totalPages;

    const tbody = $("ranks-tbody");
    const items = data.items || [];
    if (items.length === 0) {
      setSafeHTML(tbody, `<tr><td colspan="7" class="empty-state">暂无封禁排行数据</td></tr>`);
      return;
    }
    const baseRank = (state.rankPage - 1) * (data.pageSize || 20);
    setSafeHTML(tbody, items.map((r, i) => `      <tr>
        <td><strong>#${baseRank + i + 1}</strong></td>
        <td><button class="ip-link" data-goto-ip="${esc(r.ip)}">${esc(r.ip)}</button><div class="sub-line" data-geo-ip="${esc(r.ip)}"></div></td>
        <td><span class="pill err">${r.ban_count}</span></td>
        <td>${r.unique_torrents}</td>
        <td>${fmtBytes(r.total_uploaded)}</td>
        <td>
          <div>${esc(r.last_client || "-")}</div>
          <div class="sub-line"><span class="pill accent">${esc(r.last_module || "-")}</span></div>
        </td>
        <td>${fmtTime(r.last_ban_at)}</td>
      </tr>
    `).join(""));

    enrichGeoElements(tbody);
    tbody.querySelectorAll("[data-goto-ip]").forEach((el) => {
      el.addEventListener("click", () => gotoIPLookup(el.dataset.gotoIp));
    });
  }

  // ==================== 7. Rules Overview ====================
  async function loadRules() {
    const r = await api("/api/rules");
    const defPeer = r.default_peer_id_rules || [];
    const defClient = r.default_client_name_rules || [];
    const customPeer = r.custom_peer_id_rules || [];
    const customClient = r.custom_client_name_rules || [];
    const scripts = r.builtin_scripts || [];

    setSafeHTML($("rules-kpi-grid"), `      <div class="kpi-card"><div class="kpi-label">内置默认规则</div><div class="kpi-value accent">${defPeer.length + defClient.length}</div></div>
      <div class="kpi-card"><div class="kpi-label">自定义黑名单</div><div class="kpi-value">${customPeer.length + customClient.length}</div></div>
      <div class="kpi-card"><div class="kpi-label">内置脚本规则</div><div class="kpi-value ok">${scripts.length}</div></div>
      <div class="kpi-card"><div class="kpi-label">连坐封禁 (AutoRange)</div><div class="kpi-value">${r.auto_range_ban ? "已开启" : "已关闭"}</div></div>
      <div class="kpi-card clickable" data-goto-btn-cat="deny"><div class="kpi-label">BTN 拒绝 / 允许 IP</div><div class="kpi-value">${r.btn_deny_count || 0} / ${r.btn_allow_count || 0}</div><div class="kpi-sub">查看明细 →</div></div>
      <div class="kpi-card clickable" data-goto-btn-cat="peer_identity"><div class="kpi-label">BTN 云端身份规则</div><div class="kpi-value">${r.btn_peer_identity_count || 0}</div><div class="kpi-sub">查看明细 →</div></div>
    `);
    $("rules-kpi-grid").querySelectorAll("[data-goto-btn-cat]").forEach((el) => {
      el.addEventListener("click", () => {
        switchTab("btn-rules", { cat: el.dataset.gotoBtnCat });
      });
    });

    const pcb = r.pcb || {};
    $("rules-pcb-badge").textContent = pcb.Enabled ? "已启用" : "已关闭";
    $("rules-pcb-badge").className = pcb.Enabled ? "pill ok" : "pill";
    setSafeHTML($("rules-pcb-kv"), `      <div><span class="k">最小检测体积</span><span class="v">${fmtBytes(pcb.MinimumSize)}</span></div>
      <div><span class="k">最大进度差</span><span class="v">${((pcb.MaximumDifference || 0) * 100).toFixed(1)}%</span></div>
      <div><span class="k">进度回退阈值</span><span class="v">${((pcb.RewindMaximumDifference || 0) * 100).toFixed(1)}%</span></div>
      <div><span class="k">超量下载拦截</span><span class="v">${pcb.BlockExcessiveClients ? `开启 (${pcb.ExcessiveThreshold}x)` : "关闭"}</span></div>
      <div><span class="k">IPv4 / IPv6 聚合前缀</span><span class="v">/${pcb.IPv4PrefixLength || 32} · /${pcb.IPv6PrefixLength || 56}</span></div>
      <div><span class="k">等待窗口 / 持久化</span><span class="v">${Math.round((pcb.MaxWaitDurationMs || 0) / 1000)}s / ${Math.round((pcb.PersistDurationMs || 0) / 86400000)}d</span></div>
    `);

    setSafeHTML($("rules-builtin-list"), scripts.length      ? scripts.map((s) => `<span class="rule-chip">${esc(s)}</span>`).join("")
      : `<span class="muted">已关闭内置脚本规则</span>`);

    setSafeHTML($("rules-ext-kv"), `      <div><span class="k">外部 IP 列表 URL</span><span class="v">${esc(r.external_ban_list_url || "未配置")}</span></div>
      <div><span class="k">外部 IP 规则数</span><span class="v">${r.external_rule_count || 0}</span></div>
      <div><span class="k">BTN 状态</span><span class="v">${r.btn_enabled ? "已启用" : "未启用"}</span></div>
      <div><span class="k">BTN 宽容白名单 IP</span><span class="v">${r.btn_permissive_count || 0}</span></div>
    `);

    setSafeHTML($("rules-custom-peerid"), customPeer.length      ? customPeer.map((x) => `<span class="rule-chip">${esc(x)}</span>`).join("")
      : `<span class="muted">无自定义规则</span>`);
    setSafeHTML($("rules-custom-client"), customClient.length      ? customClient.map((x) => `<span class="rule-chip">${esc(x)}</span>`).join("")
      : `<span class="muted">无自定义规则</span>`);

    $("rules-def-peerid-count").textContent = defPeer.length;
    $("rules-def-client-count").textContent = defClient.length;
    setSafeHTML($("rules-def-peerid"), defPeer.map((x) => `<span class="rule-chip">${esc(x)}</span>`).join(""));
    setSafeHTML($("rules-def-client"), defClient.map((x) => `<span class="rule-chip">${esc(x)}</span>`).join(""));
  }

  // ==================== 7.5 BTN Cloud Rules ====================
  const BTN_RULE_CATEGORIES = new Set(["deny", "allow", "permissive", "peer_identity"]);

  function singleHostIPFromCIDR(cidr) {
    const s = String(cidr || "").trim();
    if (s.endsWith("/32")) return s.slice(0, -3);
    if (s.endsWith("/128")) return s.slice(0, -4);
    if (s && !s.includes("/")) return s;
    return "";
  }

  function peerIdentityCategoryBadge(cat) {
    const map = {
      peer_id: { label: "PeerID", cls: "accent" },
      client_name: { label: "ClientName", cls: "warn" },
      ip: { label: "IP / CIDR", cls: "err" },
      port: { label: "Port", cls: "ok" },
    };
    const info = map[cat] || { label: cat || "-", cls: "" };
    return `<span class="pill ${info.cls}">${esc(info.label)}</span>`;
  }

  function updateBTNRulesSubtabs() {
    $("btn-rules-cats").querySelectorAll("[data-btn-cat]").forEach((btn) => {
      btn.classList.toggle("active", btn.dataset.btnCat === state.btnRulesCategory);
    });
  }

  async function loadBTNRules() {
    updateBTNRulesSubtabs();
    const pageSize = 50;
    const q = $("btn-rules-search").value.trim();
    const params = new URLSearchParams({
      category: state.btnRulesCategory,
      page: String(state.btnRulesPage),
      pageSize: String(pageSize),
    });
    if (q) params.set("q", q);

    const data = await api(`/api/btn/rules?${params.toString()}`);
    const counts = data.counts || {};
    ["deny", "allow", "permissive", "peer_identity"].forEach((k) => {
      const el = $(`btn-cat-count-${k}`);
      if (el) el.textContent = counts[k] ?? 0;
    });

    const metaParts = [];
    if (!data.enabled) {
      metaParts.push("BTN 未启用");
    } else {
      if (data.version) metaParts.push(`版本: ${data.version}`);
      if (data.last_update_at) metaParts.push(`更新: ${fmtTime(data.last_update_at)}`);
      metaParts.push(`当前匹配 ${data.total || 0} 条`);
    }
    $("btn-rules-meta").textContent = metaParts.join(" · ") || "-";

    const thead = $("btn-rules-thead");
    const tbody = $("btn-rules-tbody");
    const total = data.total || 0;
    state.btnRulesTotal = total;
    const startIdx = (state.btnRulesPage - 1) * pageSize;

    if (data.category === "peer_identity") {
      setSafeHTML(thead, `<tr>
        <th style="width:64px;">#</th>
        <th style="width:120px;">类型</th>
        <th style="width:180px;">规则名称</th>
        <th style="width:130px;">匹配方式</th>
        <th>规则内容</th>
        <th>原始定义 / 说明</th>
      </tr>`);
      const items = data.rule_items || [];
      if (!data.enabled) {
        setSafeHTML(tbody, `<tr><td colspan="6" class="empty-state">BTN 协同网络未启用，请先在设置中启用 BTN</td></tr>`);
      } else if (items.length === 0) {
        setSafeHTML(tbody, `<tr><td colspan="6" class="empty-state">${q ? "未找到匹配的云端身份规则" : "当前暂无云端身份规则"}</td></tr>`);
      } else {
        setSafeHTML(tbody, items.map((it, i) => {
          const hostIP = it.category === "ip" ? singleHostIPFromCIDR(it.content) : "";
          const contentHTML = hostIP
            ? `<button class="link-btn" data-goto-ip="${esc(hostIP)}"><code>${esc(it.content)}</code></button>`
            : `<code>${esc(it.content || "-")}</code>`;
          const extra = it.comment || (it.raw && it.raw !== it.content ? it.raw : "");
          return `<tr>
            <td class="muted">${startIdx + i + 1}</td>
            <td>${peerIdentityCategoryBadge(it.category)}</td>
            <td><strong>${esc(it.name || "-")}</strong></td>
            <td><span class="pill">${esc(it.method || "-")}</span></td>
            <td>${contentHTML}</td>
            <td class="muted" style="word-break:break-all;">${extra ? `<code>${esc(extra)}</code>` : "-"}</td>
          </tr>`;
        }).join(""));
      }
    } else {
      setSafeHTML(thead, `<tr>
        <th style="width:64px;">#</th>
        <th style="width:260px;">IP / CIDR</th>
        <th>规则说明 / 注释</th>
        <th style="width:100px;">操作</th>
      </tr>`);
      const items = data.ip_items || [];
      if (!data.enabled) {
        setSafeHTML(tbody, `<tr><td colspan="4" class="empty-state">BTN 协同网络未启用，请先在设置中启用 BTN</td></tr>`);
      } else if (items.length === 0) {
        setSafeHTML(tbody, `<tr><td colspan="4" class="empty-state">${q ? "未找到匹配的 IP / CIDR 规则" : "当前列表为空"}</td></tr>`);
      } else {
        setSafeHTML(tbody, items.map((it, i) => {
          const hostIP = singleHostIPFromCIDR(it.cidr);
          const comment = (it.comment || "").trim();
          return `<tr>
            <td class="muted">${startIdx + i + 1}</td>
            <td><code>${esc(it.cidr)}</code></td>
            <td style="white-space:pre-wrap; word-break:break-word;">${comment ? esc(comment) : `<span class="muted">-</span>`}</td>
            <td>${hostIP ? `<button class="btn secondary sm" data-goto-ip="${esc(hostIP)}">IP 档案</button>` : `<span class="muted">-</span>`}</td>
          </tr>`;
        }).join(""));
      }
    }

    tbody.querySelectorAll("[data-goto-ip]").forEach((el) => {
      el.addEventListener("click", () => gotoIPLookup(el.dataset.gotoIp));
    });

    const totalPages = Math.max(1, Math.ceil(total / pageSize));
    $("btn-rules-page-info").textContent = `第 ${state.btnRulesPage} / ${totalPages} 页 (共 ${total} 条)`;
    $("btn-rules-page-prev").disabled = state.btnRulesPage <= 1;
    $("btn-rules-page-next").disabled = state.btnRulesPage >= totalPages;
  }

  // ==================== 8. Settings (Form + JSON) ====================
  function fillConfigForm(cfg) {
    $("f-root").value = cfg.Root || "";
    $("f-user").value = cfg.UserName || "";
    $("f-pass").value = cfg.PassWord || "";
    $("f-scan-interval").value = cfg.ScanIntervalSeconds ?? 10;
    $("f-ban-hours").value = cfg.BanDurationHours ?? 12;
    $("f-retention-days").value = cfg.BanHistoryRetentionDays ?? 90;
    $("f-ext-url").value = cfg.ExternalBanListURL || "";
    $("f-webui-token").value = (cfg.WebUI && cfg.WebUI.Token) || "";

    const rules = cfg.Rules || {};
    const pcb = rules.PCB || {};
    $("f-use-java").checked = !!rules.UseJavaDefaults;
    $("f-enable-builtin").checked = !!rules.EnableBuiltinRules;
    $("f-auto-range").checked = !!rules.AutoRangeBan;
    $("f-pcb-enabled").checked = !!pcb.Enabled;
    $("f-pcb-excessive").checked = !!pcb.BlockExcessiveClients;
    $("f-pcb-minsize").value = pcb.MinimumSize ?? 50000000;
    $("f-pcb-maxdiff").value = pcb.MaximumDifference ?? 0.1;
    $("f-pcb-rewind").value = pcb.RewindMaximumDifference ?? 0.07;
    $("f-pcb-excess-th").value = pcb.ExcessiveThreshold ?? 1.5;
    $("f-peerid-bl").value = (rules.PeerIDBlacklist || []).join("\n");
    $("f-client-bl").value = (rules.ClientNameBlacklist || []).join("\n");

    const btn = cfg.BTN || {};
    $("f-btn-enabled").checked = !!btn.Enabled;
    $("f-btn-submit").checked = !!btn.Submit;
    $("f-btn-swarm").checked = !!btn.SubmitSwarm;
    $("f-btn-private").checked = !!btn.SubmitPrivate;
    $("f-btn-url").value = btn.ConfigURL || "";
    $("f-btn-appid").value = btn.AppID || "";
    $("f-btn-secret").value = btn.AppSecret || "";
  }

  function readConfigFromForm() {
    const base = JSON.parse(JSON.stringify(state.cfgObject || {}));
    base.Root = $("f-root").value.trim();
    base.UserName = $("f-user").value;
    base.PassWord = $("f-pass").value;
    base.ScanIntervalSeconds = Number($("f-scan-interval").value) || 10;
    base.BanDurationHours = Number($("f-ban-hours").value) || 12;
    base.BanHistoryRetentionDays = Number($("f-retention-days").value) || 0;
    base.ExternalBanListURL = $("f-ext-url").value.trim();

    base.WebUI = Object.assign({}, base.WebUI || {}, {
      Token: $("f-webui-token").value.trim(),
    });

    const lines = (v) => v.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
    base.Rules = Object.assign({}, base.Rules || {}, {
      UseJavaDefaults: $("f-use-java").checked,
      EnableBuiltinRules: $("f-enable-builtin").checked,
      AutoRangeBan: $("f-auto-range").checked,
      PeerIDBlacklist: lines($("f-peerid-bl").value),
      ClientNameBlacklist: lines($("f-client-bl").value),
      PCB: Object.assign({}, (base.Rules && base.Rules.PCB) || {}, {
        Enabled: $("f-pcb-enabled").checked,
        BlockExcessiveClients: $("f-pcb-excessive").checked,
        MinimumSize: Number($("f-pcb-minsize").value) || 0,
        MaximumDifference: Number($("f-pcb-maxdiff").value) || 0.1,
        RewindMaximumDifference: Number($("f-pcb-rewind").value) || 0.07,
        ExcessiveThreshold: Number($("f-pcb-excess-th").value) || 1.5,
      }),
    });

    base.BTN = Object.assign({}, base.BTN || {}, {
      Enabled: $("f-btn-enabled").checked,
      Submit: $("f-btn-submit").checked,
      SubmitSwarm: $("f-btn-swarm").checked,
      SubmitPrivate: $("f-btn-private").checked,
      ConfigURL: $("f-btn-url").value.trim(),
      AppID: $("f-btn-appid").value.trim(),
      AppSecret: $("f-btn-secret").value.trim(),
    });

    return base;
  }

  function setConfigMode(mode) {
    if (mode === state.cfgMode) return;
    if (mode === "json") {
      try {
        state.cfgObject = readConfigFromForm();
        $("cfg-editor").value = JSON.stringify(state.cfgObject, null, 4);
      } catch {}
    } else {
      try {
        state.cfgObject = JSON.parse($("cfg-editor").value);
        fillConfigForm(state.cfgObject);
      } catch (err) {
        alert("当前 JSON 格式无效，无法切回表单模式: " + err.message);
        return;
      }
    }
    state.cfgMode = mode;
    $("cfg-form-view").classList.toggle("hidden", mode !== "form");
    $("cfg-json-view").classList.toggle("hidden", mode !== "json");
    $("cfg-mode-form").className = mode === "form" ? "btn sm" : "btn secondary sm";
    $("cfg-mode-json").className = mode === "json" ? "btn sm" : "btn secondary sm";
  }

  async function loadConfig() {
    const cfg = await api("/api/config");
    state.cfgObject = cfg;
    fillConfigForm(cfg);
    $("cfg-editor").value = JSON.stringify(cfg, null, 4);
    $("cfg-msg").textContent = "已加载当前配置";
    $("cfg-msg").className = "muted";
  }

  async function saveConfig() {
    let payloadObj;
    try {
      if (state.cfgMode === "form") {
        payloadObj = readConfigFromForm();
        $("cfg-editor").value = JSON.stringify(payloadObj, null, 4);
      } else {
        payloadObj = JSON.parse($("cfg-editor").value);
        fillConfigForm(payloadObj);
      }
    } catch (err) {
      $("cfg-msg").textContent = "JSON 格式错误: " + err.message;
      $("cfg-msg").className = "err-text";
      return;
    }

    try {
      await api("/api/config", { method: "PUT", body: JSON.stringify(payloadObj) });
      state.cfgObject = payloadObj;
      if (payloadObj.WebUI && payloadObj.WebUI.Token) {
        state.token = payloadObj.WebUI.Token;
        localStorage.setItem(STORAGE_KEY, state.token);
      }
      $("cfg-msg").textContent = "配置已保存并热重载成功";
      $("cfg-msg").className = "ok-text";
      await loadOverview();
    } catch (err) {
      $("cfg-msg").textContent = "保存失败: " + err.message;
      $("cfg-msg").className = "err-text";
    }
  }

  // ==================== Manual Ban Modal ====================
  function openManualBanModal(prefillIP = "") {
    $("mb-ip").value = prefillIP;
    $("mb-hours").value = "";
    $("mb-reason").value = "";
    $("mb-msg").textContent = "";
    $("manual-ban-modal").classList.remove("hidden");
    $("mb-ip").focus();
  }

  // ==================== Navigation (Hash Router) & Auto Refresh ====================
  const VALID_TABS = new Set([
    "overview",
    "active-bans",
    "ban-logs",
    "torrents",
    "ip-lookup",
    "metrics",
    "rules",
    "btn-rules",
    "config",
  ]);
  let lastAppliedHash = "";

  function buildRouteHash(tab, params = {}) {
    const safeTab = VALID_TABS.has(tab) ? tab : "overview";
    const qs = new URLSearchParams();
    if (safeTab === "ip-lookup") {
      const ip = (params.ip !== undefined ? params.ip : state.lookupIP || "").trim();
      if (ip) qs.set("ip", ip);
    } else if (safeTab === "ban-logs") {
      const torrent = (params.torrent !== undefined ? params.torrent : state.logTorrentFilter || "").trim();
      const label = (params.label !== undefined ? params.label : state.logTorrentLabel || "").trim();
      if (torrent) {
        qs.set("torrent", torrent);
        if (label) qs.set("label", label);
      }
    } else if (safeTab === "btn-rules") {
      const cat = (params.cat !== undefined ? params.cat : state.btnRulesCategory || "deny").trim();
      if (BTN_RULE_CATEGORIES.has(cat) && cat !== "deny") {
        qs.set("cat", cat);
      }
    }
    const query = qs.toString();
    return `#/${safeTab}${query ? "?" + query : ""}`;
  }

  function parseRouteHash(rawHash) {
    const cleaned = String(rawHash || "").replace(/^#\/?/, "");
    const qIdx = cleaned.indexOf("?");
    const rawTab = (qIdx >= 0 ? cleaned.slice(0, qIdx) : cleaned).trim();
    const qs = new URLSearchParams(qIdx >= 0 ? cleaned.slice(qIdx + 1) : "");
    const tab = VALID_TABS.has(rawTab) ? rawTab : "overview";
    return {
      tab,
      ip: (qs.get("ip") || "").trim(),
      torrent: (qs.get("torrent") || "").trim(),
      label: (qs.get("label") || "").trim(),
      cat: (qs.get("cat") || "").trim(),
    };
  }

  function closeAllModals() {
    ["peers-modal", "detail-modal", "btn-records-modal", "manual-ban-modal"].forEach((id) => {
      const el = $(id);
      if (el) el.classList.add("hidden");
    });
  }

  function applyTabUI(tab) {
    state.tab = tab;
    document.querySelectorAll(".tab").forEach((b) => b.classList.toggle("active", b.dataset.tab === tab));
    document.querySelectorAll(".panel").forEach((p) => p.classList.toggle("active", p.id === "tab-" + tab));
  }

  function switchTab(tab, opts = {}) {
    const safeTab = VALID_TABS.has(tab) ? tab : "overview";
    const fromHistory = Boolean(opts.fromHistory);
    const replace = Boolean(opts.replace);

    if (opts.ip !== undefined) {
      state.lookupIP = String(opts.ip || "").trim();
      $("ip-lookup-input").value = state.lookupIP;
    }
    if (opts.torrent !== undefined) {
      state.logTorrentFilter = String(opts.torrent || "").trim();
      state.logTorrentLabel = String(opts.label || state.logTorrentFilter || "").trim();
      state.logPage = 1;
    }
    if (opts.cat !== undefined) {
      const cat = String(opts.cat || "").trim();
      state.btnRulesCategory = BTN_RULE_CATEGORIES.has(cat) ? cat : "deny";
      state.btnRulesPage = 1;
    }

    const targetHash = buildRouteHash(safeTab, opts);
    if (!fromHistory) {
      const baseURL = location.pathname + location.search + targetHash;
      if (location.hash !== targetHash) {
        if (replace) {
          history.replaceState({ tab: safeTab }, "", baseURL);
        } else {
          history.pushState({ tab: safeTab }, "", baseURL);
        }
      } else if (replace) {
        history.replaceState({ tab: safeTab }, "", baseURL);
      }
    }
    lastAppliedHash = targetHash;

    closeAllModals();
    applyTabUI(safeTab);
    if (!opts.skipLoad) {
      refreshCurrentTab();
    }
  }

  function syncFromLocationHash(force = false) {
    const route = parseRouteHash(location.hash);
    const canonicalHash = buildRouteHash(route.tab, route);
    if (!force && lastAppliedHash === canonicalHash && state.tab === route.tab) {
      return;
    }
    if (location.hash !== canonicalHash) {
      history.replaceState({ tab: route.tab }, "", location.pathname + location.search + canonicalHash);
    }
    lastAppliedHash = canonicalHash;
    state.lookupIP = route.tab === "ip-lookup" ? route.ip : state.lookupIP;
    if (route.tab === "ip-lookup") {
      $("ip-lookup-input").value = route.ip;
    }
    if (route.tab === "ban-logs") {
      state.logTorrentFilter = route.torrent;
      state.logTorrentLabel = route.label || route.torrent;
      state.logPage = 1;
    }
    if (route.tab === "btn-rules") {
      state.btnRulesCategory = BTN_RULE_CATEGORIES.has(route.cat) ? route.cat : "deny";
      state.btnRulesPage = 1;
    }
    closeAllModals();
    applyTabUI(route.tab);
    refreshCurrentTab();
  }

  window.addEventListener("popstate", () => syncFromLocationHash(false));
  window.addEventListener("hashchange", () => syncFromLocationHash(false));

  async function refreshCurrentTab() {
    if (!state.token) {
      showTokenModal();
      return;
    }
    try {
      switch (state.tab) {
        case "overview":
          await loadOverview();
          break;
        case "active-bans":
          await loadActiveBans();
          break;
        case "ban-logs":
          await loadBanLogs();
          break;
        case "torrents":
          await loadTorrentStats();
          break;
        case "ip-lookup":
          if (state.lookupIP) await loadIPLookup(state.lookupIP);
          break;
        case "metrics":
          await loadMetrics();
          break;
        case "rules":
          await loadRules();
          break;
        case "btn-rules":
          await loadBTNRules();
          break;
        case "config":
          await loadConfig();
          break;
      }
    } catch (err) {
      console.error(err);
    }
  }

  function setupAutoRefresh() {
    if (state.autoRefreshTimer) {
      clearInterval(state.autoRefreshTimer);
      state.autoRefreshTimer = null;
    }
    const ms = Number($("auto-refresh").value || 0);
    if (ms > 0) {
      state.autoRefreshTimer = setInterval(() => {
        if (!state.token || document.hidden) return;
        if (state.tab === "overview" || state.tab === "active-bans") {
          refreshCurrentTab();
        }
      }, ms);
    }
  }

  // ==================== Event Bindings ====================
  document.querySelectorAll(".tab").forEach((btn) => {
    btn.addEventListener("click", () => switchTab(btn.dataset.tab));
  });

  $("auto-refresh").addEventListener("change", setupAutoRefresh);
  $("btn-refresh").addEventListener("click", refreshCurrentTab);
  $("btn-token").addEventListener("click", showTokenModal);

  $("token-save").addEventListener("click", () => {
    state.token = $("token-input").value.trim();
    localStorage.setItem(STORAGE_KEY, state.token);
    hideTokenModal();
    refreshCurrentTab();
  });
  $("token-input").addEventListener("keydown", (e) => {
    if (e.key === "Enter") $("token-save").click();
  });

  // Active Bans
  $("active-ban-search-btn").addEventListener("click", () => { state.activeBanPage = 1; loadActiveBans(); });
  $("active-ban-search").addEventListener("keydown", (e) => { if (e.key === "Enter") { state.activeBanPage = 1; loadActiveBans(); } });
  $("active-ban-module").addEventListener("change", () => { state.activeBanPage = 1; loadActiveBans(); });
  $("active-ban-sort").addEventListener("change", () => { state.activeBanPage = 1; loadActiveBans(); });
  $("active-page-prev").addEventListener("click", () => { if (state.activeBanPage > 1) { state.activeBanPage--; loadActiveBans(); } });
  $("active-page-next").addEventListener("click", () => { state.activeBanPage++; loadActiveBans(); });
  $("btn-open-manual-ban").addEventListener("click", () => openManualBanModal(""));
  $("btn-clear-bans").addEventListener("click", async () => {
    if (!confirm("确定清空当前全部生效中的封禁记录并同步到 qBittorrent 吗？")) return;
    try {
      const res = await api("/api/bans/clear", { method: "POST" });
      alert(`已解封 ${res.cleared ?? 0} 条记录`);
      state.activeBanPage = 1;
      await loadActiveBans();
      await loadOverview();
    } catch (err) {
      alert("清空失败: " + err.message);
    }
  });

  // Ban Logs
  $("log-search-btn").addEventListener("click", () => { state.logPage = 1; loadBanLogs(); });
  $("log-search").addEventListener("keydown", (e) => { if (e.key === "Enter") { state.logPage = 1; loadBanLogs(); } });
  $("log-module").addEventListener("change", () => { state.logPage = 1; loadBanLogs(); });
  $("log-torrent-clear").addEventListener("click", () => {
    switchTab("ban-logs", { torrent: "", label: "" });
  });
  $("log-page-prev").addEventListener("click", () => { if (state.logPage > 1) { state.logPage--; loadBanLogs(); } });
  $("log-page-next").addEventListener("click", () => { state.logPage++; loadBanLogs(); });

  // Torrent Stats
  $("torrent-stat-btn").addEventListener("click", () => { state.torrentPage = 1; loadTorrentStats(); });
  $("torrent-stat-search").addEventListener("keydown", (e) => { if (e.key === "Enter") { state.torrentPage = 1; loadTorrentStats(); } });
  $("torrent-page-prev").addEventListener("click", () => { if (state.torrentPage > 1) { state.torrentPage--; loadTorrentStats(); } });
  $("torrent-page-next").addEventListener("click", () => { state.torrentPage++; loadTorrentStats(); });

  // IP Lookup & BTN Comments
  const triggerIPLookup = () => {
    const ip = $("ip-lookup-input").value.trim();
    switchTab("ip-lookup", { ip });
  };
  $("ip-lookup-btn").addEventListener("click", triggerIPLookup);
  $("ip-lookup-input").addEventListener("keydown", (e) => { if (e.key === "Enter") triggerIPLookup(); });
  $("comment-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (!state.lookupIP) return;
    const content = $("comment-text").value.trim();
    if (!content) return;
    const payload = { scope: state.lookupIP, content };
    const tag = $("comment-tag").value;
    if (tag) payload.tag = tag;
    try {
      await api("/api/btn/comments", { method: "POST", body: JSON.stringify(payload) });
      $("comment-text").value = "";
      await loadBTNComments(state.lookupIP);
    } catch (err) {
      alert("发表评论失败: " + err.message);
    }
  });

  // Metrics & Ranks
  $("chart-days-group").querySelectorAll("[data-days]").forEach((btn) => {
    btn.addEventListener("click", () => {
      state.chartDays = Number(btn.dataset.days);
      $("chart-days-group").querySelectorAll("[data-days]").forEach((b) => {
        b.className = b === btn ? "btn sm" : "btn secondary sm";
      });
      loadCharts();
    });
  });
  $("rank-search-btn").addEventListener("click", () => { state.rankPage = 1; loadRanks(); });
  $("rank-search").addEventListener("keydown", (e) => { if (e.key === "Enter") { state.rankPage = 1; loadRanks(); } });
  $("rank-page-prev").addEventListener("click", () => { if (state.rankPage > 1) { state.rankPage--; loadRanks(); } });
  $("rank-page-next").addEventListener("click", () => { state.rankPage++; loadRanks(); });

  // BTN Cloud Rules
  $("rules-goto-btn").addEventListener("click", () => switchTab("btn-rules", { cat: "deny" }));
  $("btn-rules-cats").querySelectorAll("[data-btn-cat]").forEach((btn) => {
    btn.addEventListener("click", () => {
      switchTab("btn-rules", { cat: btn.dataset.btnCat });
    });
  });
  $("btn-rules-search-btn").addEventListener("click", () => { state.btnRulesPage = 1; loadBTNRules(); });
  $("btn-rules-search").addEventListener("keydown", (e) => { if (e.key === "Enter") { state.btnRulesPage = 1; loadBTNRules(); } });
  $("btn-rules-clear-btn").addEventListener("click", () => {
    $("btn-rules-search").value = "";
    state.btnRulesPage = 1;
    loadBTNRules();
  });
  $("btn-rules-page-prev").addEventListener("click", () => { if (state.btnRulesPage > 1) { state.btnRulesPage--; loadBTNRules(); } });
  $("btn-rules-page-next").addEventListener("click", () => { state.btnRulesPage++; loadBTNRules(); });

  // Config
  $("cfg-mode-form").addEventListener("click", () => setConfigMode("form"));
  $("cfg-mode-json").addEventListener("click", () => setConfigMode("json"));
  $("cfg-reload").addEventListener("click", loadConfig);
  $("cfg-save").addEventListener("click", saveConfig);

  // Modals close
  $("peers-modal-close").addEventListener("click", () => $("peers-modal").classList.add("hidden"));
  $("detail-modal-close").addEventListener("click", () => $("detail-modal").classList.add("hidden"));
  $("btn-records-close").addEventListener("click", () => $("btn-records-modal").classList.add("hidden"));
  $("manual-ban-close").addEventListener("click", () => $("manual-ban-modal").classList.add("hidden"));
  $("manual-ban-cancel").addEventListener("click", () => $("manual-ban-modal").classList.add("hidden"));

  $("manual-ban-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const ip = $("mb-ip").value.trim();
    const hours = Number($("mb-hours").value || 0);
    const reason = $("mb-reason").value.trim();
    try {
      await api("/api/bans/manual", {
        method: "POST",
        body: JSON.stringify({ ip, hours, reason }),
      });
      $("manual-ban-modal").classList.add("hidden");
      if (state.tab === "active-bans") await loadActiveBans();
      await loadOverview();
    } catch (err) {
      $("mb-msg").textContent = "封禁失败: " + err.message;
      $("mb-msg").className = "err-text";
    }
  });

  // Boot
  setupAutoRefresh();
  const initialRoute = parseRouteHash(location.hash);
  const initialHash = buildRouteHash(initialRoute.tab, initialRoute);
  if (location.hash !== initialHash) {
    history.replaceState({ tab: initialRoute.tab }, "", location.pathname + location.search + initialHash);
  }
  lastAppliedHash = initialHash;
  if (initialRoute.tab === "ip-lookup") {
    state.lookupIP = initialRoute.ip;
    $("ip-lookup-input").value = initialRoute.ip;
  } else if (initialRoute.tab === "ban-logs") {
    state.logTorrentFilter = initialRoute.torrent;
    state.logTorrentLabel = initialRoute.label || initialRoute.torrent;
  }
  applyTabUI(initialRoute.tab);
  if (!state.token) {
    showTokenModal();
  } else {
    refreshCurrentTab();
  }
})();
