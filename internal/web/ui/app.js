(() => {
  const state = {
    token: localStorage.getItem("banxunlei_token") || "",
    tab: "overview",
    page: 1,
    pageSize: 20,
    total: 0,
    drawerIP: "",
  };

  const $ = (id) => document.getElementById(id);

  function fmtTime(ms) {
    if (!ms) return "-";
    return new Date(ms).toLocaleString();
  }

  function fmtBytes(n) {
    if (!n) return "0 B";
    const units = ["B", "KB", "MB", "GB", "TB"];
    let i = 0;
    let v = n;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
  }

  function esc(s) {
    return String(s ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    if (state.token) {
      headers["Authorization"] = `Bearer ${state.token}`;
    }
    if (opts.body && !headers["Content-Type"]) {
      headers["Content-Type"] = "application/json";
    }
    const resp = await fetch(path, Object.assign({}, opts, { headers }));
    if (resp.status === 401) {
      openTokenModal();
      throw new Error("需要有效的 WebUI Token");
    }
    const text = await resp.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch { data = text; }
    if (!resp.ok) {
      throw new Error((data && data.error) || `HTTP ${resp.status}`);
    }
    return data;
  }

  function openTokenModal() {
    $("token-input").value = state.token;
    $("token-modal").classList.remove("hidden");
  }

  function closeTokenModal() {
    $("token-modal").classList.add("hidden");
  }

  async function loadOverview() {
    const d = await api("/api/overview");
    $("stat-active").textContent = d.active_ips;
    $("stat-today").textContent = d.today_bans;
    $("stat-total").textContent = d.total_bans;
    $("stat-ext").textContent = d.external_rules;

    $("qb-root").textContent = d.qb_root || "-";
    $("qb-status").textContent = d.qb_connected ? "已连接" : "未连接";
    $("qb-dot").className = "dot " + (d.qb_connected ? "ok" : "err");
    $("last-scan").textContent = d.last_scan_at ? `上次扫描: ${fmtTime(d.last_scan_at)}` : "尚未扫描";
    $("scan-err").textContent = d.last_scan_error || "无";

    const b = d.btn || {};
    $("btn-url").textContent = b.config_url || "-";
    $("btn-install-id").textContent = b.installation_id || "-";
    $("btn-submit").textContent = b.submit ? "已开启" : "已关闭";
    $("btn-result").textContent = b.config_result || "-";

    const badge = $("btn-summary");
    if (!b.enabled) {
      badge.textContent = "未启用";
      badge.className = "pill";
    } else if (b.config_success) {
      badge.textContent = "已连接";
      badge.className = "pill ok";
    } else {
      badge.textContent = "异常";
      badge.className = "pill err";
    }

    const grid = $("ability-grid");
    grid.innerHTML = "";
    (b.abilities || []).forEach((ab) => {
      const div = document.createElement("div");
      div.className = "ability-card";
      const cls = ab.last_success ? "ok" : (ab.last_update_at ? "err" : "warn");
      const statusTxt = ab.last_success ? "正常" : (ab.last_update_at ? "失败" : "等待中");
      div.innerHTML = `
        <div class="head">
          <span>${esc(ab.name)}</span>
          <span class="pill ${cls}">${statusTxt}</span>
        </div>
        <div class="muted">${esc(ab.last_message || "-")}</div>
        ${ab.rule_count ? `<div class="muted">规则数: ${ab.rule_count} ${ab.rule_version ? `(${esc(ab.rule_version)})` : ""}</div>` : ""}
        ${ab.external_ip ? `<div class="muted">公网 IP: ${esc(ab.external_ip)}</div>` : ""}
        <div class="muted">更新: ${fmtTime(ab.last_update_at)}</div>
      `;
      grid.appendChild(div);
    });
  }

  async function loadBans() {
    const active = $("ban-active-only").checked ? "true" : "false";
    const q = encodeURIComponent($("ban-search").value.trim());
    const d = await api(`/api/bans?active=${active}&q=${q}&page=${state.page}&pageSize=${state.pageSize}`);
    state.total = d.total || 0;
    const totalPages = Math.max(1, Math.ceil(state.total / state.pageSize));
    $("page-info").textContent = `第 ${state.page} / ${totalPages} 页（共 ${state.total} 条）`;
    $("page-prev").disabled = state.page <= 1;
    $("page-next").disabled = state.page >= totalPages;

    const tbody = $("bans-tbody");
    tbody.innerHTML = "";
    const now = Date.now();
    const uniqueIPs = new Set();

    (d.items || []).forEach((item) => {
      uniqueIPs.add(item.peer_ip);
      const isActive = !item.unbanned && item.expire_at > now;
      const tr = document.createElement("tr");
      tr.innerHTML = `
        <td class="mono">${esc(item.peer_ip)}:${item.peer_port || 0}</td>
        <td>
          <div>${esc(item.peer_client_name || "-")}</div>
          <div class="mono muted">${esc(item.peer_id || "-")}</div>
        </td>
        <td>
          <div>${esc(item.module)}</div>
          <div class="muted">${esc(item.description || item.rule)}</div>
        </td>
        <td>
          <div>${esc(item.torrent_name || item.torrent_hash)}</div>
          <div class="muted">上传 ${fmtBytes(item.to_peer_traffic)} / 进度 ${(item.peer_progress * 100).toFixed(1)}%</div>
        </td>
        <td>
          <span class="pill ${isActive ? "err" : ""}">${isActive ? "封禁中" : (item.unbanned ? "已解封" : "已过期")}</span>
          <div class="muted">${fmtTime(item.expire_at)}</div>
        </td>
        <td>
          <div class="btn-group">
            ${isActive ? `<button class="btn small danger" data-unban="${esc(item.peer_ip)}">解封</button>` : ""}
            <button class="btn small secondary" data-inspect="${esc(item.peer_ip)}">BTN档案 <span class="cnt" data-cnt-ip="${esc(item.peer_ip)}"></span></button>
          </div>
        </td>
      `;
      tbody.appendChild(tr);
    });

    tbody.querySelectorAll("[data-unban]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const ip = btn.getAttribute("data-unban");
        if (!confirm(`确认解封 ${ip} ?`)) return;
        await api("/api/bans/unban", { method: "POST", body: JSON.stringify({ ip }) });
        await loadBans();
      });
    });

    tbody.querySelectorAll("[data-inspect]").forEach((btn) => {
      btn.addEventListener("click", () => openDrawer(btn.getAttribute("data-inspect")));
    });

    // Best-effort batch fetch BTN comment counts
    if (uniqueIPs.size > 0) {
      const ips = Array.from(uniqueIPs).slice(0, 50);
      api("/api/btn/comment-counts", { method: "POST", body: JSON.stringify(ips) })
        .then((counts) => {
          Object.entries(counts || {}).forEach(([ip, cnt]) => {
            if (cnt > 0) {
              tbody.querySelectorAll(`[data-cnt-ip="${CSS.escape(ip)}"]`).forEach((el) => {
                el.textContent = `(${cnt})`;
              });
            }
          });
        })
        .catch(() => {});
    }
  }

  async function openDrawer(ip) {
    state.drawerIP = ip;
    $("drawer-ip").textContent = ip;
    $("drawer-ip-info").textContent = "查询 BTN IP 档案中...";
    $("drawer-comments").textContent = "加载社区评论中...";
    $("drawer").classList.remove("hidden");

    try {
      const info = await api(`/api/btn/ip?ip=${encodeURIComponent(ip)}`);
      $("drawer-ip-info").innerHTML = `<pre class="json-pre">${esc(JSON.stringify(info, null, 2))}</pre>`;
    } catch (e) {
      $("drawer-ip-info").innerHTML = `<div class="muted">查询失败: ${esc(e.message)}</div>`;
    }
    await loadDrawerComments(ip);
  }

  async function loadDrawerComments(ip) {
    try {
      const data = await api(`/api/btn/comments?scope=${encodeURIComponent(ip)}&page=1&size=10`);
      const items = (data && (data.results || data.items || data.data)) || [];
      if (!Array.isArray(items) || items.length === 0) {
        $("drawer-comments").innerHTML = `<div class="muted">暂无评论</div>`;
        return;
      }
      $("drawer-comments").innerHTML = items.map((c) => `
        <div class="comment-item">
          <div><strong>${esc(c.author || c.user || "匿名")}</strong> <span class="muted">${esc(c.tag || "")}</span></div>
          <div>${esc(c.comment || c.content || JSON.stringify(c))}</div>
        </div>
      `).join("");
    } catch (e) {
      $("drawer-comments").innerHTML = `<div class="muted">无法加载评论: ${esc(e.message)}</div>`;
    }
  }

  async function loadConfig() {
    const cfg = await api("/api/config");
    $("cfg-editor").value = JSON.stringify(cfg, null, 4);
    $("cfg-msg").textContent = "";
  }

  async function saveConfig() {
    try {
      const parsed = JSON.parse($("cfg-editor").value);
      await api("/api/config", { method: "PUT", body: JSON.stringify(parsed) });
      if (parsed.WebUI && parsed.WebUI.Token) {
        state.token = parsed.WebUI.Token;
        localStorage.setItem("banxunlei_token", state.token);
      }
      $("cfg-msg").textContent = "配置已保存并热重载成功。";
    } catch (e) {
      $("cfg-msg").textContent = `保存失败: ${e.message}`;
    }
  }

  function switchTab(tab) {
    state.tab = tab;
    document.querySelectorAll(".tab").forEach((el) => el.classList.toggle("active", el.dataset.tab === tab));
    document.querySelectorAll(".panel").forEach((el) => el.classList.toggle("active", el.id === `tab-${tab}`));
    refreshCurrent();
  }

  async function refreshCurrent() {
    try {
      if (state.tab === "overview") await loadOverview();
      else if (state.tab === "bans") await loadBans();
      else if (state.tab === "config") await loadConfig();
    } catch (e) {
      console.error(e);
    }
  }

  // Event bindings
  document.querySelectorAll(".tab").forEach((el) => el.addEventListener("click", () => switchTab(el.dataset.tab)));
  $("btn-refresh").addEventListener("click", refreshCurrent);
  $("btn-token").addEventListener("click", openTokenModal);
  $("token-save").addEventListener("click", () => {
    state.token = $("token-input").value.trim();
    localStorage.setItem("banxunlei_token", state.token);
    closeTokenModal();
    refreshCurrent();
  });
  $("ban-search-btn").addEventListener("click", () => { state.page = 1; loadBans(); });
  $("ban-active-only").addEventListener("change", () => { state.page = 1; loadBans(); });
  $("page-prev").addEventListener("click", () => { if (state.page > 1) { state.page--; loadBans(); } });
  $("page-next").addEventListener("click", () => { state.page++; loadBans(); });
  $("cfg-reload").addEventListener("click", loadConfig);
  $("cfg-save").addEventListener("click", saveConfig);
  $("drawer-close").addEventListener("click", () => $("drawer").classList.add("hidden"));
  $("drawer-close-bg").addEventListener("click", () => $("drawer").classList.add("hidden"));
  $("comment-form").addEventListener("submit", async (ev) => {
    ev.preventDefault();
    const text = $("comment-text").value.trim();
    if (!text || !state.drawerIP) return;
    try {
      await api("/api/btn/comments", {
        method: "POST",
        body: JSON.stringify({
          scope: state.drawerIP,
          comment: text,
          tag: $("comment-tag").value || undefined,
        }),
      });
      $("comment-text").value = "";
      await loadDrawerComments(state.drawerIP);
    } catch (e) {
      alert(`发表失败: ${e.message}`);
    }
  });

  refreshCurrent();
  setInterval(() => {
    if (state.tab === "overview") loadOverview().catch(() => {});
  }, 15000);
})();
