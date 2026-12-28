import { css, html, nothing } from "../vendor/lit.min.js";
import { BxlElement } from "./base.js";
import {
  api,
  getToken,
  setAuthRequiredHandler,
  setToken,
} from "./api.js";
import { fmtPct } from "./format.js";
import { baseStyles, controlStyles, layoutStyles } from "./styles.js";

import "./components/modal.js";
import "./components/pager.js";
import "./pages/overview.js";
import "./pages/bans.js";
import "./pages/torrents.js";
import "./pages/ip-lookup.js";
import "./pages/metrics.js";
import "./pages/rules.js";
import "./pages/btn-rules.js";
import "./pages/btn-report.js";
import "./pages/config.js";

const TABS = [
  { id: "overview", label: "总览" },
  { id: "active-bans", label: "封禁名单" },
  { id: "ban-logs", label: "封禁日志" },
  { id: "torrents", label: "种子统计" },
  { id: "ip-lookup", label: "IP 档案" },
  { id: "metrics", label: "统计与排行" },
  { id: "rules", label: "规则总览" },
  { id: "btn-rules", label: "BTN 规则" },
  { id: "btn-report", label: "上报状态" },
  { id: "config", label: "设置" },
];

const VALID_TABS = new Set(TABS.map((t) => t.id));
const VALID_BTN_CATS = new Set(["deny", "allow", "permissive", "peer_identity"]);
const AUTO_REFRESH_TABS = new Set(["overview", "active-bans", "btn-report"]);

function buildRouteHash(tab, params = {}) {
  const safeTab = VALID_TABS.has(tab) ? tab : "overview";
  const qs = new URLSearchParams();
  if (safeTab === "ip-lookup") {
    const ip = String(params.ip || "").trim();
    if (ip) qs.set("ip", ip);
  } else if (safeTab === "ban-logs") {
    const torrent = String(params.torrent || "").trim();
    const label = String(params.label || "").trim();
    if (torrent) {
      qs.set("torrent", torrent);
      if (label) qs.set("label", label);
    }
  } else if (safeTab === "btn-rules") {
    const cat = String(params.cat || "deny").trim();
    if (VALID_BTN_CATS.has(cat) && cat !== "deny") {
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
  const rawCat = (qs.get("cat") || "").trim();
  return {
    tab,
    ip: (qs.get("ip") || "").trim(),
    torrent: (qs.get("torrent") || "").trim(),
    label: (qs.get("label") || "").trim(),
    cat: VALID_BTN_CATS.has(rawCat) ? rawCat : "deny",
  };
}

export class BxlApp extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    css`
      .topbar {
        background: var(--surface);
        border-bottom: 1px solid var(--border);
        position: sticky;
        top: 0;
        z-index: 20;
        box-shadow: var(--shadow-sm);
      }

      .topbar-inner {
        max-width: 1380px;
        margin: 0 auto;
        padding: 10px 20px;
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: 10px 14px;
        flex-wrap: wrap;
      }

      .brand {
        display: flex;
        align-items: center;
        gap: 8px;
      }

      .brand h1 {
        margin: 0;
        font-size: 17px;
        font-weight: 700;
        letter-spacing: -0.01em;
      }

      .dot {
        width: 10px;
        height: 10px;
        border-radius: 50%;
        background: #94a3b8;
        flex-shrink: 0;
      }
      .dot.ok {
        background: var(--ok);
        box-shadow: 0 0 0 3px rgba(22, 163, 74, 0.15);
      }
      .dot.err {
        background: var(--err);
        box-shadow: 0 0 0 3px rgba(220, 38, 38, 0.15);
      }

      .tabs {
        display: flex;
        gap: 3px;
        flex-wrap: wrap;
        align-items: center;
      }

      .tab {
        background: transparent;
        border: 1px solid transparent;
        color: var(--text-secondary);
        padding: 5px 10px;
        border-radius: 7px;
        cursor: pointer;
        font-size: 13px;
        font-weight: 500;
        font-family: inherit;
        transition: background 0.15s, color 0.15s;
      }
      .tab:hover {
        background: var(--surface-subtle);
        color: var(--text);
      }
      .tab.active {
        background: var(--accent-soft);
        color: var(--accent);
        border-color: #bfdbfe;
        font-weight: 600;
      }

      .actions {
        display: flex;
        align-items: center;
        gap: 8px;
      }

      .container {
        max-width: 1380px;
        margin: 20px auto 40px;
        padding: 0 20px;
      }

      .modal-form {
        display: flex;
        flex-direction: column;
        gap: 8px;
      }

      .detail-kv {
        margin-bottom: 12px;
      }

      .detail-label {
        margin-bottom: 6px;
      }

      .token-hint {
        margin-top: 0;
      }

      .token-input {
        width: 100%;
      }
    `,
  ];

  static properties = {
    tab: { state: true },
    lookupIP: { state: true },
    logTorrentFilter: { state: true },
    logTorrentLabel: { state: true },
    btnRulesCat: { state: true },
    qbConnected: { state: true },
    modules: { state: true },
    autoRefreshMs: { state: true },
    hasToken: { state: true },
    showTokenModal: { state: true },
    tokenInput: { state: true },
    detailRecord: { state: true },
    manualBanOpen: { state: true },
    mbIP: { state: true },
    mbHours: { state: true },
    mbReason: { state: true },
    mbMsg: { state: true },
    mbSubmitting: { state: true },
  };

  constructor() {
    super();
    const initial = parseRouteHash(location.hash);
    this.tab = initial.tab;
    this.lookupIP = initial.ip;
    this.logTorrentFilter = initial.torrent;
    this.logTorrentLabel = initial.label || initial.torrent;
    this.btnRulesCat = initial.cat;
    this.qbConnected = null;
    this.modules = [];
    this.autoRefreshMs = 10000;
    this.hasToken = !!getToken();
    this.showTokenModal = !this.hasToken;
    this.tokenInput = getToken();
    this.detailRecord = null;
    this.manualBanOpen = false;
    this.mbIP = "";
    this.mbHours = "";
    this.mbReason = "";
    this.mbMsg = "";
    this.mbSubmitting = false;

    this._detailStructuredText = "{}";
    this._lastHash = "";
    this._timer = null;
    this._onRouteChange = () => this._syncFromHash();
  }

  connectedCallback() {
    super.connectedCallback();
    setAuthRequiredHandler(() => this._openTokenModal());
    window.addEventListener("hashchange", this._onRouteChange);
    window.addEventListener("popstate", this._onRouteChange);

    const canonical = buildRouteHash(this.tab, {
      ip: this.lookupIP,
      torrent: this.logTorrentFilter,
      label: this.logTorrentLabel,
      cat: this.btnRulesCat,
    });
    if (location.hash !== canonical) {
      history.replaceState(
        { tab: this.tab },
        "",
        location.pathname + location.search + canonical
      );
    }
    this._lastHash = canonical;
    this._setupAutoRefresh();

    if (this.hasToken && this.tab !== "overview") {
      this._prefetchOverviewMeta();
    }
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    setAuthRequiredHandler(null);
    window.removeEventListener("hashchange", this._onRouteChange);
    window.removeEventListener("popstate", this._onRouteChange);
    if (this._timer) {
      clearInterval(this._timer);
      this._timer = null;
    }
  }

  willUpdate(changed) {
    if (changed.has("detailRecord")) {
      const r = this.detailRecord;
      if (!r) {
        this._detailStructuredText = "{}";
      } else {
        let sdText = r.structured_data || "{}";
        try {
          sdText = JSON.stringify(JSON.parse(sdText), null, 2);
        } catch {}
        this._detailStructuredText = sdText;
      }
    }
  }

  _refreshActivePage() {
    const page = this.renderRoot?.querySelector("main > *");
    if (page && typeof page.refresh === "function") {
      page.refresh();
    }
  }

  async _prefetchOverviewMeta() {
    try {
      const d = await api("/api/overview");
      if (!this.isConnected) return;
      this.qbConnected = !!d.qb_connected;
      if (Array.isArray(d.modules)) this.modules = d.modules;
    } catch {}
  }

  _setupAutoRefresh() {
    if (this._timer) {
      clearInterval(this._timer);
      this._timer = null;
    }
    if (this.autoRefreshMs > 0) {
      this._timer = setInterval(() => {
        if (!this.hasToken || document.hidden) return;
        if (AUTO_REFRESH_TABS.has(this.tab)) {
          this._refreshActivePage();
        }
      }, this.autoRefreshMs);
    }
  }

  _closeModals() {
    this.detailRecord = null;
    this.manualBanOpen = false;
    if (this.hasToken) {
      this.showTokenModal = false;
    }
  }

  _closeDetailModal() {
    this.detailRecord = null;
  }

  _closeManualBanModal() {
    this.manualBanOpen = false;
  }

  _closeTokenModal() {
    if (this.hasToken) {
      this.showTokenModal = false;
    }
  }

  _openTokenModal() {
    this.tokenInput = getToken();
    this.showTokenModal = true;
  }

  _saveToken(e) {
    if (e) e.preventDefault();
    const tok = this.tokenInput.trim();
    if (!tok) return;
    const wasAuthenticated = this.hasToken;
    setToken(tok);
    this.hasToken = true;
    this.showTokenModal = false;
    if (wasAuthenticated) {
      this._refreshActivePage();
    }
    if (this.tab !== "overview") {
      this._prefetchOverviewMeta();
    }
  }

  _navigate(opts = {}) {
    const safeTab = VALID_TABS.has(opts.tab) ? opts.tab : "overview";
    const nextIP =
      opts.ip !== undefined ? String(opts.ip || "").trim() : this.lookupIP;
    const nextTorrent =
      opts.torrent !== undefined
        ? String(opts.torrent || "").trim()
        : this.logTorrentFilter;
    const nextLabel =
      opts.torrent !== undefined
        ? String(opts.label || opts.torrent || "").trim()
        : this.logTorrentLabel;
    const nextCat =
      opts.cat !== undefined
        ? VALID_BTN_CATS.has(String(opts.cat).trim())
          ? String(opts.cat).trim()
          : "deny"
        : this.btnRulesCat;

    const hash = buildRouteHash(safeTab, {
      ip: nextIP,
      torrent: nextTorrent,
      label: nextLabel,
      cat: nextCat,
    });
    const isSameDestination =
      this.tab === safeTab &&
      this.lookupIP === nextIP &&
      this.logTorrentFilter === nextTorrent &&
      this.btnRulesCat === nextCat;

    this.tab = safeTab;
    this.lookupIP = nextIP;
    this.logTorrentFilter = nextTorrent;
    this.logTorrentLabel = nextLabel;
    this.btnRulesCat = nextCat;

    if (location.hash !== hash) {
      history.pushState(
        { tab: safeTab },
        "",
        location.pathname + location.search + hash
      );
    }
    this._lastHash = hash;
    this._closeModals();
    if (isSameDestination) {
      this._refreshActivePage();
    }
  }

  _syncFromHash() {
    const route = parseRouteHash(location.hash);
    const canonical = buildRouteHash(route.tab, route);
    if (this._lastHash === canonical && this.tab === route.tab) {
      return;
    }
    this._lastHash = canonical;
    this.tab = route.tab;
    if (route.tab === "ip-lookup") this.lookupIP = route.ip;
    if (route.tab === "ban-logs") {
      this.logTorrentFilter = route.torrent;
      this.logTorrentLabel = route.label || route.torrent;
    }
    if (route.tab === "btn-rules") this.btnRulesCat = route.cat;
    this._closeModals();
  }

  _openManualBan(ip = "") {
    this.mbIP = String(ip || "").trim();
    this.mbHours = "";
    this.mbReason = "";
    this.mbMsg = "";
    this.manualBanOpen = true;
  }

  async _submitManualBan(e) {
    e.preventDefault();
    if (this.mbSubmitting) return;
    const ip = this.mbIP.trim();
    if (!ip) return;
    this.mbSubmitting = true;
    this.mbMsg = "";
    try {
      await api("/api/bans/manual", {
        method: "POST",
        body: JSON.stringify({
          ip,
          hours: Number(this.mbHours || 0),
          reason: this.mbReason.trim(),
        }),
      });
      this.manualBanOpen = false;
      this._refreshActivePage();
      this._prefetchOverviewMeta();
    } catch (err) {
      this.mbMsg = "封禁失败: " + err.message;
    } finally {
      this.mbSubmitting = false;
    }
  }

  _onAutoRefreshChange(e) {
    this.autoRefreshMs = Number(e.target.value || 0);
    this._setupAutoRefresh();
  }

  _onNavigateEvent(e) {
    this._navigate(e.detail || {});
  }

  _onOverviewUpdated(e) {
    const detail = e.detail || {};
    this.qbConnected = !!detail.qbConnected;
    if (Array.isArray(detail.modules)) this.modules = detail.modules;
  }

  _onOpenManualBan(e) {
    this._openManualBan(e.detail?.ip || "");
  }

  _onOpenBanDetail(e) {
    this.detailRecord = e.detail?.record || null;
  }

  _renderPage() {
    if (!this.hasToken) {
      return html`
        <div class="card empty-state">
          请先输入 WebUI 访问 Token 以加载控制台数据。
        </div>
      `;
    }
    switch (this.tab) {
      case "overview":
        return html`<bxl-overview></bxl-overview>`;
      case "active-bans":
      case "ban-logs":
        return html`
          <bxl-bans
            .mode=${this.tab === "active-bans" ? "active" : "logs"}
            .modules=${this.modules}
            .torrentFilter=${this.tab === "ban-logs" ? this.logTorrentFilter : ""}
            .torrentLabel=${this.tab === "ban-logs" ? this.logTorrentLabel : ""}
          ></bxl-bans>
        `;
      case "torrents":
        return html`<bxl-torrents></bxl-torrents>`;
      case "ip-lookup":
        return html`<bxl-ip-lookup .ip=${this.lookupIP}></bxl-ip-lookup>`;
      case "metrics":
        return html`<bxl-metrics></bxl-metrics>`;
      case "rules":
        return html`<bxl-rules></bxl-rules>`;
      case "btn-rules":
        return html`
          <bxl-btn-rules .category=${this.btnRulesCat}></bxl-btn-rules>
        `;
      case "btn-report":
        return html`<bxl-btn-report></bxl-btn-report>`;
      case "config":
        return html`<bxl-config></bxl-config>`;
      default:
        return html`<bxl-overview></bxl-overview>`;
    }
  }

  _renderDetailModal() {
    const r = this.detailRecord;
    return html`
      <bxl-modal
        ?open=${Boolean(r)}
        heading="封禁记录详情"
        @close=${this._closeDetailModal}
      >
        ${r
          ? html`
              <div class="kv-list detail-kv">
                <div>
                  <span class="k">IP:端口</span>
                  <span class="v"><code>${r.peer_ip}:${r.peer_port || 0}</code></span>
                </div>
                <div>
                  <span class="k">模块 / 规则</span>
                  <span class="v">${r.module} / <code>${r.rule}</code></span>
                </div>
                <div>
                  <span class="k">客户端</span>
                  <span class="v">${r.peer_client_name || "-"}</span>
                </div>
                <div>
                  <span class="k">PeerID</span>
                  <span class="v"><code>${r.peer_id || "-"}</code></span>
                </div>
                <div>
                  <span class="k">种子名称</span>
                  <span class="v">${r.torrent_name || "-"}</span>
                </div>
                <div>
                  <span class="k">InfoHash</span>
                  <span class="v"><code>${r.torrent_hash || "-"}</code></span>
                </div>
                <div>
                  <span class="k">Peer 进度 / 本地进度</span>
                  <span class="v">
                    ${fmtPct(r.peer_progress)} / ${fmtPct(r.downloader_progress)}
                  </span>
                </div>
                <div>
                  <span class="k">可上报 BTN</span>
                  <span class="v">${r.reportable ? "是" : "否"}</span>
                </div>
              </div>
              <div class="muted detail-label">
                规则命中上下文 (structured_data)
              </div>
              <pre class="json-view">${this._detailStructuredText}</pre>
            `
          : nothing}
      </bxl-modal>
    `;
  }

  _renderManualBanModal() {
    return html`
      <bxl-modal
        ?open=${this.manualBanOpen}
        heading="手动封禁 IP"
        @close=${this._closeManualBanModal}
      >
        ${this.manualBanOpen
          ? html`
              <form class="modal-form" @submit=${this._submitManualBan}>
                <div class="field">
                  <label>IP 地址（支持 IPv4 / IPv6）</label>
                  <input
                    type="text"
                    required
                    placeholder="例如 1.2.3.4"
                    .value=${this.mbIP}
                    @input=${(e) => {
                      this.mbIP = e.target.value;
                    }}
                  />
                </div>
                <div class="field">
                  <label>封禁时长（小时，留空使用默认配置）</label>
                  <input
                    type="number"
                    step="0.5"
                    min="0.1"
                    placeholder="例如 12"
                    .value=${this.mbHours}
                    @input=${(e) => {
                      this.mbHours = e.target.value;
                    }}
                  />
                </div>
                <div class="field">
                  <label>封禁原因</label>
                  <input
                    type="text"
                    placeholder="WebUI 手动封禁"
                    .value=${this.mbReason}
                    @input=${(e) => {
                      this.mbReason = e.target.value;
                    }}
                  />
                </div>
                ${this.mbMsg ? html`<div class="err-text">${this.mbMsg}</div>` : nothing}
                <div class="modal-actions">
                  <button
                    type="button"
                    class="btn secondary"
                    @click=${this._closeManualBanModal}
                  >
                    取消
                  </button>
                  <button type="submit" class="btn" ?disabled=${this.mbSubmitting}>
                    ${this.mbSubmitting ? "提交中..." : "确认封禁"}
                  </button>
                </div>
              </form>
            `
          : nothing}
      </bxl-modal>
    `;
  }

  _renderTokenModal() {
    return html`
      <bxl-modal
        ?open=${this.showTokenModal}
        heading="输入 WebUI 访问 Token"
        .dismissible=${this.hasToken}
        @close=${this._closeTokenModal}
      >
        ${this.showTokenModal
          ? html`
              <p class="muted token-hint">
                Token 保存在 <code>config.json</code> 的 <code>WebUI.Token</code>
                字段中，不会写入日志。
              </p>
              <form @submit=${this._saveToken}>
                <input
                  type="password"
                  class="token-input"
                  placeholder="粘贴 WebUI Token"
                  .value=${this.tokenInput}
                  @input=${(e) => {
                    this.tokenInput = e.target.value;
                  }}
                />
                <div class="modal-actions">
                  ${this.hasToken
                    ? html`
                        <button
                          type="button"
                          class="btn secondary"
                          @click=${this._closeTokenModal}
                        >
                          取消
                        </button>
                      `
                    : nothing}
                  <button type="submit" class="btn">确定</button>
                </div>
              </form>
            `
          : nothing}
      </bxl-modal>
    `;
  }

  render() {
    const dotCls =
      this.qbConnected === true
        ? "dot ok"
        : this.qbConnected === false
          ? "dot err"
          : "dot";

    return html`
      <header class="topbar">
        <div class="topbar-inner">
          <div class="brand">
            <span class=${dotCls}></span>
            <h1>banxunlei</h1>
            <span class="pill accent">反吸血控制台</span>
          </div>
          <nav class="tabs">
            ${TABS.map(
              (t) => html`
                <button
                  type="button"
                  class="tab ${this.tab === t.id ? "active" : ""}"
                  @click=${() => this._navigate({ tab: t.id })}
                >
                  ${t.label}
                </button>
              `
            )}
          </nav>
          <div class="actions">
            <select
              title="自动刷新间隔"
              .value=${String(this.autoRefreshMs)}
              @change=${this._onAutoRefreshChange}
            >
              <option value="0" ?selected=${this.autoRefreshMs === 0}>自动刷新: 关</option>
              <option value="5000" ?selected=${this.autoRefreshMs === 5000}>每 5 秒</option>
              <option value="10000" ?selected=${this.autoRefreshMs === 10000}>每 10 秒</option>
              <option value="30000" ?selected=${this.autoRefreshMs === 30000}>每 30 秒</option>
            </select>
            <button
              type="button"
              class="btn secondary sm"
              @click=${this._refreshActivePage}
            >
              刷新
            </button>
            <button
              type="button"
              class="btn secondary sm"
              @click=${this._openTokenModal}
            >
              Token
            </button>
          </div>
        </div>
      </header>

      <main
        class="container"
        @navigate=${this._onNavigateEvent}
        @overview-updated=${this._onOverviewUpdated}
        @open-manual-ban=${this._onOpenManualBan}
        @open-ban-detail=${this._onOpenBanDetail}
        @data-mutated=${this._prefetchOverviewMeta}
      >
        ${this._renderPage()}
      </main>

      ${this._renderDetailModal()}
      ${this._renderManualBanModal()}
      ${this._renderTokenModal()}
    `;
  }
}

customElements.define("bxl-app", BxlApp);
