import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api, setCachedGeo } from "../api.js";
import { TaskController } from "../controllers.js";
import {
  censysURL,
  fmtBytes,
  fmtDurationMs,
  fmtPct,
  fmtTime,
  safeHexColor,
  threatbookURL,
} from "../format.js";
import {
  baseStyles,
  controlStyles,
  layoutStyles,
  tableStyles,
} from "../styles.js";
import "../components/modal.js";

const INLINE_RECORD_LIMIT = 8;

function extractBTNInfo(rawInfo) {
  if (!rawInfo || typeof rawInfo !== "object") return null;
  if (rawInfo.lookup && rawInfo.lookup.activity) return rawInfo.lookup.activity;
  if (
    rawInfo.data &&
    typeof rawInfo.data === "object" &&
    !Array.isArray(rawInfo.data)
  ) {
    return rawInfo.data;
  }
  return rawInfo;
}

export class BxlIpLookup extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    tableStyles,
    css`
      .section-gap {
        margin-top: 16px;
      }

      .nowrap {
        white-space: nowrap;
      }

      .btn-profile {
        display: flex;
        flex-direction: column;
        gap: 12px;
      }

      .btn-label-list {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
        align-items: center;
      }

      .btn-label-chip {
        display: inline-flex;
        align-items: center;
        gap: 6px;
        font-size: 12px;
        padding: 3px 10px;
        border-radius: 999px;
        background: var(--surface-subtle);
        border: 1px solid var(--border);
        color: var(--text);
      }

      .btn-label-dot {
        width: 8px;
        height: 8px;
        border-radius: 50%;
        flex-shrink: 0;
        background: #64748b;
      }

      .btn-label-meta {
        font-size: 11px;
        color: var(--muted);
      }

      .btn-summary-grid {
        display: grid;
        grid-template-columns: repeat(auto-fit, minmax(145px, 1fr));
        gap: 8px;
      }

      .btn-stat-card {
        background: var(--surface-subtle);
        border: 1px solid var(--border);
        border-radius: 8px;
        padding: 10px 12px;
      }

      .btn-stat-label {
        font-size: 12px;
        color: var(--muted);
      }

      .btn-stat-val {
        font-size: 18px;
        font-weight: 700;
        color: var(--text);
        margin-top: 2px;
      }

      .btn-stat-sub {
        font-size: 11px;
        color: var(--muted);
        margin-top: 2px;
      }

      .btn-records-wrap {
        overflow-x: auto;
        border: 1px solid var(--border);
        border-radius: 8px;
      }

      .btn-records-wrap table {
        font-size: 12px;
      }

      .btn-records-wrap th,
      .btn-records-wrap td {
        padding: 7px 9px;
      }

      .btn-raw-details {
        margin-top: 4px;
      }

      .btn-raw-details summary {
        cursor: pointer;
        font-size: 12px;
        color: var(--muted);
        user-select: none;
        margin-bottom: 6px;
      }

      .comment-item {
        border-top: 1px solid var(--border);
        padding: 10px 0;
      }

      .comment-item:first-child {
        border-top: none;
        padding-top: 0;
      }

      .comment-head {
        display: flex;
        justify-content: space-between;
        align-items: center;
        gap: 8px;
      }

      .comment-tag {
        margin-left: 6px;
      }

      .comment-time {
        margin-left: 8px;
      }

      .comment-body {
        margin-top: 4px;
      }

      .comment-form {
        display: flex;
        flex-direction: column;
        gap: 8px;
        margin-top: 12px;
      }
    `,
  ];

  static properties = {
    ip: { type: String },
    inputIP: { state: true },
    geoState: { state: true },
    localData: { state: true },
    btnData: { state: true },
    btnSubtab: { state: true },
    modalKind: { state: true }, // "" | "bans" | "swarms"
    comments: { state: true },
    commentTag: { state: true },
    commentText: { state: true },
    submittingComment: { state: true },
  };

  constructor() {
    super();
    this.ip = "";
    this.inputIP = "";
    this.geoState = { status: "idle", data: null, error: "" };
    this.localData = null;
    this.btnData = null;
    this.btnSubtab = "bans";
    this.modalKind = "";
    this.comments = [];
    this.commentTag = "";
    this.commentText = "";
    this.submittingComment = false;

    this._btnInfo = null;
    this._btnRawJSON = "";
    this._geoTask = new TaskController(this);
    this._localTask = new TaskController(this);
    this._btnTask = new TaskController(this);
    this._commentsTask = new TaskController(this);
  }

  willUpdate(changed) {
    if (changed.has("ip")) {
      this.inputIP = this.ip || "";
      this.modalKind = "";
      if (this.ip) {
        this.refresh();
      } else {
        this._clearResults();
      }
    } else if (!this.hasUpdated && this.ip) {
      this.inputIP = this.ip;
      this.refresh();
    }

    if (changed.has("btnData")) {
      this._btnInfo = extractBTNInfo(this.btnData);
      this._btnRawJSON = this.btnData
        ? JSON.stringify(this.btnData, null, 2)
        : "";
    }
  }

  _clearResults() {
    this._geoTask.reset();
    this._localTask.reset();
    this._btnTask.reset();
    this._commentsTask.reset();
    this.geoState = { status: "idle", data: null, error: "" };
    this.localData = null;
    this.btnData = null;
    this.comments = [];
    this.modalKind = "";
  }

  refresh() {
    const ip = String(this.ip || "").trim();
    if (!ip) return;

    this.geoState = { status: "loading", data: null, error: "" };
    this.localData = null;
    this.btnData = null;
    this.comments = [];

    // 1. GeoIP
    this._geoTask.run(
      (signal) => api(`/api/geoip?ip=${encodeURIComponent(ip)}`, { signal }),
      {
        onSuccess: (g) => {
          setCachedGeo(ip, g);
          if (g.error) {
            this.geoState = { status: "warn", data: null, error: g.error };
          } else {
            this.geoState = { status: "ok", data: g, error: "" };
          }
        },
        onError: (err) => {
          this.geoState = {
            status: "err",
            data: null,
            error: err?.message || "查询失败",
          };
        },
      }
    );

    // 2. Local history
    this._localTask.run(
      (signal) => api(`/api/ip/history?ip=${encodeURIComponent(ip)}`, { signal }),
      {
        defaultError: "查询本地记录失败",
        onSuccess: (local) => {
          this.localData = local;
        },
      }
    );

    // 3. BTN IP profile
    this._btnTask.run(
      (signal) => api(`/api/btn/ip?ip=${encodeURIComponent(ip)}`, { signal }),
      {
        defaultError: "查询 BTN 档案失败",
        onSuccess: (info) => {
          this.btnData = info;
          const parsed = extractBTNInfo(info);
          if (parsed?.bans) this.btnSubtab = "bans";
          else if (parsed?.swarms) this.btnSubtab = "swarms";
        },
      }
    );

    // 4. BTN Comments
    this._loadComments(ip);
  }

  _loadComments(ip = this.ip) {
    const target = String(ip || "").trim();
    if (!target) return;
    return this._commentsTask.run(
      (signal) =>
        api(
          `/api/btn/comments?scope=${encodeURIComponent(target)}&page=0&size=20`,
          { signal }
        ),
      {
        defaultError: "加载评论失败",
        onSuccess: (data) => {
          const list = Array.isArray(data)
            ? data
            : data.content || data.items || data.data || [];
          this.comments = Array.isArray(list) ? list : [];
        },
      }
    );
  }

  _triggerLookup() {
    const target = this.inputIP.trim();
    this.emit("navigate", { tab: "ip-lookup", ip: target });
  }

  _onInputIP(e) {
    this.inputIP = e.target.value;
  }

  _onInputKeyDown(e) {
    if (e.key === "Enter") this._triggerLookup();
  }

  _closeRecordsModal() {
    this.modalKind = "";
  }

  _onCommentTagChange(e) {
    this.commentTag = e.target.value;
  }

  _onCommentTextInput(e) {
    this.commentText = e.target.value;
  }

  async _submitComment(e) {
    e.preventDefault();
    const content = this.commentText.trim();
    if (!this.ip || !content || this.submittingComment) return;
    this.submittingComment = true;
    const payload = { scope: this.ip, content };
    if (this.commentTag) payload.tag = this.commentTag;
    try {
      await api("/api/btn/comments", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      this.commentText = "";
      await this._loadComments(this.ip);
    } catch (err) {
      alert("发表评论失败: " + err.message);
    } finally {
      this.submittingComment = false;
    }
  }

  async _deleteComment(id) {
    if (!confirm("确定删除该评论吗？")) return;
    try {
      await api(`/api/btn/comments/${encodeURIComponent(String(id))}`, {
        method: "DELETE",
      });
      await this._loadComments(this.ip);
    } catch (err) {
      alert("删除失败: " + err.message);
    }
  }

  _renderBTNBanTable(records, limit) {
    const list = Array.isArray(records) ? records : [];
    const shown = limit > 0 ? list.slice(0, limit) : list;
    if (shown.length === 0) {
      return html`<div class="empty-state">暂无社区封禁记录</div>`;
    }
    return html`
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
            ${shown.map(
              (r) => html`
                <tr>
                  <td class="nowrap">
                    ${fmtTime(r.populate_time || r.ban_time || r.time)}
                  </td>
                  <td>
                    <div>${r.peer_client_name || "-"}</div>
                    <div class="sub-line">
                      ${r.peer_port ? `端口 ${r.peer_port}` : ""}
                      ${r.peer_id ? html` · <code>${r.peer_id}</code>` : nothing}
                    </div>
                  </td>
                  <td>
                    ${r.rule
                      ? html`<code>${r.rule}</code>`
                      : html`<span class="muted">-</span>`}
                    ${r.description
                      ? html`<div class="sub-line">${r.description}</div>`
                      : nothing}
                  </td>
                  <td>
                    <div>
                      ${r.torrent
                        ? html`<code>${r.torrent}</code>`
                        : html`<span class="muted">-</span>`}
                    </div>
                    <div class="sub-line">
                      ↑ ${fmtBytes(r.to_peer_traffic)} / ↓ ${fmtBytes(r.from_peer_traffic)} (${fmtPct(r.peer_progress)})
                    </div>
                  </td>
                </tr>
              `
            )}
          </tbody>
        </table>
      </div>
    `;
  }

  _renderBTNSwarmTable(records, limit) {
    const list = Array.isArray(records) ? records : [];
    const shown = limit > 0 ? list.slice(0, limit) : list;
    if (shown.length === 0) {
      return html`<div class="empty-state">暂无社区 Swarm 观测记录</div>`;
    }
    return html`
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
            ${shown.map(
              (r) => html`
                <tr>
                  <td class="nowrap">
                    <div>${fmtTime(r.first_time_seen)}</div>
                    <div class="sub-line">${fmtTime(r.last_time_seen)}</div>
                  </td>
                  <td>
                    <div>${r.peer_client_name || "-"}</div>
                    <div class="sub-line">
                      ${r.peer_port ? `端口 ${r.peer_port}` : "-"}
                    </div>
                  </td>
                  <td>
                    <div>
                      ${r.torrent
                        ? html`<code>${r.torrent}</code>`
                        : html`<span class="muted">-</span>`}
                    </div>
                    <div class="sub-line">
                      ↑ ${fmtBytes(r.to_peer_traffic)} / ↓ ${fmtBytes(r.from_peer_traffic)} (${fmtPct(r.peer_progress)})
                    </div>
                  </td>
                </tr>
              `
            )}
          </tbody>
        </table>
      </div>
    `;
  }

  _renderBTNProfile() {
    if (this._btnTask.loading) return html`<div class="muted">查询中...</div>`;
    if (this._btnTask.error) return html`<div class="muted">${this._btnTask.error}</div>`;
    const info = this._btnInfo;
    if (!info) return html`<div class="muted">BTN 社区暂无该 IP 的档案数据</div>`;

    const baseColor = safeHexColor(info.color);
    const labelDetails = Array.isArray(info.label_details) ? info.label_details : [];
    const labels = Array.isArray(info.labels) ? info.labels : [];
    const bans = info.bans && typeof info.bans === "object" ? info.bans : null;
    const swarms = info.swarms && typeof info.swarms === "object" ? info.swarms : null;
    const traffic = info.traffic && typeof info.traffic === "object" ? info.traffic : null;
    const torrents = info.torrents && typeof info.torrents === "object" ? info.torrents : null;

    const banRecords = bans && Array.isArray(bans.records) ? bans.records : [];
    const swarmRecords = swarms && Array.isArray(swarms.records) ? swarms.records : [];
    const activeTab =
      this.btnSubtab === "swarms" && swarms
        ? "swarms"
        : bans
          ? "bans"
          : swarms
            ? "swarms"
            : "";

    return html`
      <div class="btn-profile">
        <div class="btn-label-list">
          ${labelDetails.length > 0
            ? labelDetails.map((d) => {
                const c = safeHexColor(d && d.color) || baseColor;
                const metaParts = [];
                if (d && d.created_by) metaParts.push(d.created_by);
                if (d && d.created_at) metaParts.push(fmtTime(d.created_at));
                return html`
                  <span class="btn-label-chip">
                    <span
                      class="btn-label-dot"
                      style=${c ? `background:${c};` : ""}
                    ></span>
                    <span>${(d && d.name) || "-"}</span>
                    ${metaParts.length
                      ? html`<span class="btn-label-meta">(${metaParts.join(" / ")})</span>`
                      : nothing}
                  </span>
                `;
              })
            : labels.length > 0
              ? labels.map(
                  (l) => html`
                    <span class="btn-label-chip">
                      <span
                        class="btn-label-dot"
                        style=${baseColor ? `background:${baseColor};` : ""}
                      ></span>
                      <span>${l}</span>
                    </span>
                  `
                )
              : html`<span class="pill">暂无社区标签</span>`}
        </div>

        ${bans || swarms || traffic || torrents
          ? html`
              <div class="btn-summary-grid">
                ${bans
                  ? html`
                      <div class="btn-stat-card">
                        <div class="btn-stat-label">社区封禁次数</div>
                        <div class="btn-stat-val">
                          ${Number(bans.total || 0).toLocaleString()}
                        </div>
                        <div class="btn-stat-sub">
                          窗口：${fmtDurationMs(bans.duration)}
                        </div>
                      </div>
                    `
                  : nothing}
                ${swarms
                  ? html`
                      <div class="btn-stat-card">
                        <div class="btn-stat-label">Swarm 观测数</div>
                        <div class="btn-stat-val">
                          ${Number(swarms.total || 0).toLocaleString()}
                        </div>
                        <div class="btn-stat-sub">
                          下载 ${Number(swarms.concurrent_download_torrents_count || 0)} / 做种
                          ${Number(swarms.concurrent_seeding_torrents_count || 0)}
                        </div>
                      </div>
                    `
                  : nothing}
                ${traffic
                  ? html`
                      <div class="btn-stat-card">
                        <div class="btn-stat-label">社区分享率</div>
                        <div class="btn-stat-val">
                          ${Number(traffic.share_ratio || 0).toFixed(2)}
                        </div>
                        <div class="btn-stat-sub">
                          ↑ ${fmtBytes(traffic.to_peer_traffic)} / ↓ ${fmtBytes(traffic.from_peer_traffic)}
                        </div>
                      </div>
                    `
                  : nothing}
                ${torrents
                  ? html`
                      <div class="btn-stat-card">
                        <div class="btn-stat-label">关联种子数</div>
                        <div class="btn-stat-val">
                          ${Number(torrents.count || 0).toLocaleString()}
                        </div>
                        <div class="btn-stat-sub">
                          窗口：${fmtDurationMs(torrents.duration)}
                        </div>
                      </div>
                    `
                  : nothing}
              </div>
            `
          : nothing}

        ${activeTab
          ? html`
              <div class="btn-subtabs">
                <div class="btn-subtab-group">
                  ${bans
                    ? html`
                        <button
                          type="button"
                          class="btn-subtab ${activeTab === "bans" ? "active" : ""}"
                          @click=${() => {
                            this.btnSubtab = "bans";
                          }}
                        >
                          封禁记录 (${banRecords.length})
                        </button>
                      `
                    : nothing}
                  ${swarms
                    ? html`
                        <button
                          type="button"
                          class="btn-subtab ${activeTab === "swarms" ? "active" : ""}"
                          @click=${() => {
                            this.btnSubtab = "swarms";
                          }}
                        >
                          Swarm 记录 (${swarmRecords.length})
                        </button>
                      `
                    : nothing}
                </div>
                ${activeTab === "bans" && banRecords.length > INLINE_RECORD_LIMIT
                  ? html`
                      <button
                        type="button"
                        class="btn secondary sm"
                        @click=${() => {
                          this.modalKind = "bans";
                        }}
                      >
                        查看全部 ${banRecords.length} 条封禁记录
                      </button>
                    `
                  : activeTab === "swarms" && swarmRecords.length > INLINE_RECORD_LIMIT
                    ? html`
                        <button
                          type="button"
                          class="btn secondary sm"
                          @click=${() => {
                            this.modalKind = "swarms";
                          }}
                        >
                          查看全部 ${swarmRecords.length} 条 Swarm 记录
                        </button>
                      `
                    : nothing}
              </div>
              <div>
                ${activeTab === "bans"
                  ? this._renderBTNBanTable(banRecords, INLINE_RECORD_LIMIT)
                  : this._renderBTNSwarmTable(swarmRecords, INLINE_RECORD_LIMIT)}
              </div>
            `
          : nothing}

        <details class="btn-raw-details">
          <summary>查看原始 JSON 数据</summary>
          <pre class="json-view">${this._btnRawJSON}</pre>
        </details>
      </div>
    `;
  }

  _renderRecordsModal() {
    const info = this._btnInfo;
    const banRecords = info?.bans?.records || [];
    const swarmRecords = info?.swarms?.records || [];
    const isBans = this.modalKind === "bans";
    const heading = isBans
      ? `BTN 社区封禁记录（共 ${banRecords.length} 条）`
      : `BTN 社区 Swarm 记录（共 ${swarmRecords.length} 条）`;

    return html`
      <bxl-modal
        ?open=${Boolean(this.modalKind)}
        wide
        .heading=${heading}
        @close=${this._closeRecordsModal}
      >
        ${this.modalKind
          ? isBans
            ? this._renderBTNBanTable(banRecords, 0)
            : this._renderBTNSwarmTable(swarmRecords, 0)
          : nothing}
      </bxl-modal>
    `;
  }

  render() {
    const g = this.geoState;
    const local = this.localData || {};
    const localBans = local.bans || [];
    const localSwarm = local.swarm || [];
    const localPcb = local.pcb || [];

    let geoBadgeText = "查询中";
    let geoBadgeCls = "pill";
    if (g.status === "ok" && g.data) {
      geoBadgeText = g.data.private ? "私有/保留 IP" : g.data.country || "已解析";
      geoBadgeCls = "pill ok";
    } else if (g.status === "warn") {
      geoBadgeText = "查询失败";
      geoBadgeCls = "pill warn";
    } else if (g.status === "err") {
      geoBadgeText = "不可用";
    }

    const btnBadgeText = this._btnTask.loading
      ? "查询中"
      : this._btnTask.error
        ? "不可用"
        : "已获取";
    const btnBadgeCls = this._btnTask.loading
      ? "pill"
      : this._btnTask.error
        ? "pill"
        : "pill ok";

    return html`
      <div class="toolbar">
        <input
          type="text"
          .value=${this.inputIP}
          placeholder="输入 IPv4 / IPv6 地址查询本地记录与 BTN 社区档案..."
          @input=${this._onInputIP}
          @keydown=${this._onInputKeyDown}
        />
        <button type="button" class="btn" @click=${this._triggerLookup}>
          查询 IP
        </button>
        ${this.ip
          ? html`
              <a
                class="btn secondary sm"
                href=${threatbookURL(this.ip)}
                target="_blank"
                rel="noopener noreferrer"
                >微步威胁情报</a
              >
              <a
                class="btn secondary sm"
                href=${censysURL(this.ip)}
                target="_blank"
                rel="noopener noreferrer"
                >Censys</a
              >
            `
          : nothing}
      </div>

      ${!this.ip
        ? html`
            <div class="card empty-state">
              输入 IP 地址，或在封禁名单、日志、排行榜、在线 Peer、BTN 规则中点击任意 IP 查看完整档案。
            </div>
          `
        : html`
            <div class="card">
              <div class="card-head">
                <h3>IP 归属地与运营商</h3>
                <span class=${geoBadgeCls}>${geoBadgeText}</span>
              </div>
              <div class="kv-list">
                ${g.status === "loading"
                  ? html`<div class="muted">查询中...</div>`
                  : g.status === "ok" && g.data
                    ? html`
                        <div>
                          <span class="k">国家 / 地区</span>
                          <span class="v">${g.data.country || "-"}</span>
                        </div>
                        <div>
                          <span class="k">省 / 州</span>
                          <span class="v">${g.data.region || "-"}</span>
                        </div>
                        <div>
                          <span class="k">城市</span>
                          <span class="v">${g.data.city || "-"}</span>
                        </div>
                        <div>
                          <span class="k">运营商 (ISP)</span>
                          <span class="v">${g.data.isp || "-"}</span>
                        </div>
                        <div>
                          <span class="k">经纬度</span>
                          <span class="v">
                            ${g.data.latitude && g.data.longitude
                              ? `${g.data.latitude}, ${g.data.longitude}`
                              : "-"}
                          </span>
                        </div>
                      `
                    : html`<div class="muted">${g.error || "-"}</div>`}
              </div>
            </div>

            <div class="grid-2">
              <div class="card">
                <div class="card-head">
                  <h3>本地历史封禁记录</h3>
                  <span class="pill">${localBans.length} 条</span>
                </div>
                ${this._localTask.loading
                  ? html`<div class="muted">加载中...</div>`
                  : this._localTask.error
                    ? html`<div class="err-text">查询本地记录失败: ${this._localTask.error}</div>`
                    : localBans.length === 0
                      ? html`<div class="muted">本地暂无该 IP 的封禁记录</div>`
                      : html`
                          <div class="table-wrap flat">
                            <table>
                              <thead>
                                <tr>
                                  <th>时间</th>
                                  <th>模块 / 规则</th>
                                  <th>客户端</th>
                                  <th>种子 / 上传</th>
                                </tr>
                              </thead>
                              <tbody>
                                ${localBans.slice(0, 15).map(
                                  (b) => html`
                                    <tr>
                                      <td class="nowrap">${fmtTime(b.ban_at)}</td>
                                      <td>
                                        <span class="pill accent">${b.module}</span>
                                        <div class="sub-line"><code>${b.rule}</code></div>
                                      </td>
                                      <td>
                                        <div>${b.peer_client_name || "-"}</div>
                                        <div class="sub-line"><code>${b.peer_id || "-"}</code></div>
                                      </td>
                                      <td>
                                        <div>${b.torrent_name || "-"}</div>
                                        <div class="sub-line">
                                          ↑ ${fmtBytes(b.to_peer_traffic)} (${fmtPct(b.peer_progress)})
                                        </div>
                                      </td>
                                    </tr>
                                  `
                                )}
                              </tbody>
                            </table>
                          </div>
                        `}
              </div>

              <div class="card">
                <div class="card-head">
                  <h3>BTN 社区 IP 档案</h3>
                  <span class=${btnBadgeCls}>${btnBadgeText}</span>
                </div>
                ${this._renderBTNProfile()}
              </div>
            </div>

            <div class="grid-2 section-gap">
              <div class="card">
                <div class="card-head">
                  <h3>本地 Swarm 观测记录</h3>
                  <span class="pill">${localSwarm.length} 条</span>
                </div>
                ${this._localTask.loading
                  ? html`<div class="muted">加载中...</div>`
                  : localSwarm.length === 0
                    ? html`
                        <div class="muted">
                          本地暂无 Swarm 观测记录（仅启用 BTN Swarm 上报时采集）
                        </div>
                      `
                    : html`
                        <div class="table-wrap flat">
                          <table>
                            <thead>
                              <tr>
                                <th>客户端 / PeerID</th>
                                <th>进度</th>
                                <th>累计上传 / 下载</th>
                                <th>最后观测</th>
                              </tr>
                            </thead>
                            <tbody>
                              ${localSwarm.slice(0, 15).map(
                                (s) => html`
                                  <tr>
                                    <td>
                                      <div>${s.peer_client_name || "-"}</div>
                                      <div class="sub-line"><code>${s.peer_id || "-"}</code></div>
                                    </td>
                                    <td>${fmtPct(s.peer_progress)}</td>
                                    <td class="nowrap">
                                      ↑ ${fmtBytes(s.to_peer_traffic)} / ↓ ${fmtBytes(s.from_peer_traffic)}
                                    </td>
                                    <td class="nowrap">
                                      ${fmtTime(s.last_time_seen)}
                                    </td>
                                  </tr>
                                `
                              )}
                            </tbody>
                          </table>
                        </div>
                      `}
              </div>

              <div class="card">
                <div class="card-head">
                  <h3>本地 PCB 进度追踪状态</h3>
                  <span class="pill">${localPcb.length} 条</span>
                </div>
                ${this._localTask.loading
                  ? html`<div class="muted">加载中...</div>`
                  : localPcb.length === 0
                    ? html`<div class="muted">本地暂无该 IP 的 PCB 追踪记录</div>`
                    : html`
                        <div class="table-wrap flat">
                          <table>
                            <thead>
                              <tr>
                                <th>Key</th>
                                <th>累计追踪上传</th>
                                <th>上次进度</th>
                                <th>最后活跃</th>
                              </tr>
                            </thead>
                            <tbody>
                              ${localPcb.slice(0, 15).map(
                                (p) => html`
                                  <tr>
                                    <td><code>${p.key}</code></td>
                                    <td>${fmtBytes(p.tracking_uploaded)}</td>
                                    <td>${fmtPct(p.last_report_progress)}</td>
                                    <td class="nowrap">
                                      ${fmtTime(p.last_time_seen)}
                                    </td>
                                  </tr>
                                `
                              )}
                            </tbody>
                          </table>
                        </div>
                      `}
              </div>
            </div>

            <div class="card section-gap">
              <div class="card-head">
                <h3>BTN 社区评论</h3>
              </div>
              <div>
                ${this._commentsTask.loading
                  ? html`<div class="muted">加载中...</div>`
                  : this._commentsTask.error
                    ? html`<div class="muted">无法加载 BTN 评论: ${this._commentsTask.error}</div>`
                    : this.comments.length === 0
                      ? html`<div class="muted">暂无社区评论</div>`
                      : this.comments.map(
                          (c) => html`
                            <div class="comment-item">
                              <div class="comment-head">
                                <div>
                                  <strong>${c.author || c.user || "匿名"}</strong>
                                  ${c.tag
                                    ? html`<span class="pill accent comment-tag">${c.tag}</span>`
                                    : nothing}
                                  <span class="muted comment-time">
                                    ${c.createdAt || c.created_at || ""}
                                  </span>
                                </div>
                                ${c.id
                                  ? html`
                                      <button
                                        type="button"
                                        class="btn danger sm"
                                        @click=${() => this._deleteComment(c.id)}
                                      >
                                        删除
                                      </button>
                                    `
                                  : nothing}
                              </div>
                              <div class="comment-body">${c.content || c.comment || ""}</div>
                            </div>
                          `
                        )}
              </div>
              <form class="comment-form" @submit=${this._submitComment}>
                <div class="btn-group">
                  <select
                    .value=${this.commentTag}
                    @change=${this._onCommentTagChange}
                  >
                    <option value="" ?selected=${this.commentTag === ""}>标签（可选）</option>
                    <option value="vampire" ?selected=${this.commentTag === "vampire"}>
                      吸血 (vampire)
                    </option>
                    <option value="proxy" ?selected=${this.commentTag === "proxy"}>
                      代理 (proxy)
                    </option>
                    <option value="normal" ?selected=${this.commentTag === "normal"}>
                      正常 (normal)
                    </option>
                  </select>
                </div>
                <textarea
                  rows="2"
                  .value=${this.commentText}
                  placeholder="输入对该 IP 的社区评论（需开启 BTN 并支持 ip_query）..."
                  @input=${this._onCommentTextInput}
                ></textarea>
                <div>
                  <button
                    type="submit"
                    class="btn sm"
                    ?disabled=${this.submittingComment}
                  >
                    发表评论
                  </button>
                </div>
              </form>
            </div>
          `}

      ${this._renderRecordsModal()}
    `;
  }
}

customElements.define("bxl-ip-lookup", BxlIpLookup);
