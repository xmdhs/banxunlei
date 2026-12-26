import { html, nothing } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api } from "../api.js";
import { fmtBytes, fmtDurationMs, fmtPct, fmtTime } from "../format.js";

const PAGE_SIZE = 20;

const TYPE_FILTERS = [
  { key: "all", label: "全部类型" },
  { key: "submit_bans", label: "封禁上报" },
  { key: "submit_swarm", label: "Swarm 上报" },
];

const STATUS_FILTERS = [
  { key: "all", label: "全部结果" },
  { key: "ok", label: "仅成功" },
  { key: "err", label: "仅失败" },
];

export class BxlBtnReport extends LightElement {
  static properties = {
    refreshTick: { type: Number },
    data: { state: true },
    loading: { state: true },
    error: { state: true },
    typeFilter: { state: true },
    statusFilter: { state: true },
    page: { state: true },
    detailRecord: { state: true },
  };

  constructor() {
    super();
    this.refreshTick = 0;
    this.data = null;
    this.loading = true;
    this.error = "";
    this.typeFilter = "all";
    this.statusFilter = "all";
    this.page = 1;
    this.detailRecord = null;
    this._reqSeq = 0;
    this._onKeyDown = (e) => {
      if (e.key === "Escape" && this.detailRecord) {
        this.detailRecord = null;
      }
    };
  }

  connectedCallback() {
    super.connectedCallback();
    window.addEventListener("keydown", this._onKeyDown);
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    window.removeEventListener("keydown", this._onKeyDown);
  }

  updated(changed) {
    if (changed.has("refreshTick")) {
      this.load();
    }
  }

  async load() {
    const seq = ++this._reqSeq;
    try {
      const res = await api("/api/btn/report-status");
      if (seq !== this._reqSeq) return;
      this.data = res;
      this.loading = false;
      this.error = "";
    } catch (err) {
      if (seq !== this._reqSeq) return;
      this.loading = false;
      this.error = err.message || "加载上报状态失败";
    }
  }

  _channelPill(d, ch) {
    if (!d.btn_enabled || !ch.configured) {
      return html`<span class="pill">已关闭</span>`;
    }
    if (!d.config_success) {
      return html`<span class="pill warn">等待协商</span>`;
    }
    if (!ch.negotiated) {
      return html`<span class="pill warn">服务端未下发</span>`;
    }
    if (ch.last_update_at > 0 && !ch.last_success) {
      return html`<span class="pill err">上报异常</span>`;
    }
    if (!ch.last_update_at && ch.last_message === "Standby") {
      return html`<span class="pill warn">待上报</span>`;
    }
    return html`<span class="pill ok">运行中</span>`;
  }

  _renderChannelCard(title, d, ch, isBans) {
    const intervalText = ch.negotiated && ch.interval_ms > 0 ? fmtDurationMs(ch.interval_ms) : "-";
    const powText = ch.negotiated ? (ch.pow_captcha ? "需要" : "不需要") : "-";
    return html`
      <div class="card">
        <div class="card-head">
          <h2>${title}</h2>
          ${this._channelPill(d, ch)}
        </div>
        <div class="kv-list">
          <div>
            <span class="k">配置开关</span>
            <span class="v">
              ${ch.configured
                ? html`<span class="pill ok">已开启</span>`
                : html`<span class="pill">已关闭</span>`}
            </span>
          </div>
          <div>
            <span class="k">服务端协商 / 周期</span>
            <span class="v">
              ${ch.negotiated ? `已下发 · 每 ${intervalText}` : "未下发"}
            </span>
          </div>
          <div>
            <span class="k">PoW 校验</span>
            <span class="v">${powText}</span>
          </div>
          <div>
            <span class="k">${isBans ? "待上报 / 游标" : "待上报记录"}</span>
            <span class="v">
              ${isBans
                ? `${ch.pending_count ?? 0} 条 · cursor ${ch.cursor ?? 0}`
                : `${ch.pending_count ?? 0} 条`}
            </span>
          </div>
          <div>
            <span class="k">本次运行统计</span>
            <span class="v">
              已报 ${ch.session_sent ?? 0} 条 · ${ch.session_batches ?? 0} 批 · 失败
              ${ch.session_failures ?? 0}
            </span>
          </div>
          <div>
            <span class="k">最近一次检查</span>
            <span class="v">
              <div>${fmtTime(ch.last_update_at)}</div>
              <div class="sub-line ${ch.last_update_at > 0 && !ch.last_success ? "err-text" : ""}">
                ${ch.last_message || "-"}
              </div>
            </span>
          </div>
        </div>
      </div>
    `;
  }

  _renderTypeBadge(type) {
    if (type === "submit_bans") {
      return html`<span class="pill accent">封禁上报</span>`;
    }
    if (type === "submit_swarm") {
      return html`<span class="pill ok">Swarm 上报</span>`;
    }
    return html`<span class="pill">${type || "-"}</span>`;
  }

  _renderDetailModal() {
    const r = this.detailRecord;
    if (!r) return nothing;
    const items = r.items || [];
    const isBans = r.type === "submit_bans";
    const truncated = r.count > items.length;

    return html`
      <div
        class="modal"
        @click=${(e) => {
          if (e.target === e.currentTarget) this.detailRecord = null;
        }}
      >
        <div class="modal-card wide">
          <div class="modal-head">
            <h3>
              上报批次明细 #${r.id} · ${isBans ? "封禁上报" : "Swarm 上报"}
            </h3>
            <button
              type="button"
              class="btn secondary sm"
              @click=${() => {
                this.detailRecord = null;
              }}
            >
              关闭
            </button>
          </div>

          <div class="kv-list" style="margin-bottom:12px;">
            <div>
              <span class="k">上报时间</span>
              <span class="v">${fmtTime(r.time)}</span>
            </div>
            <div>
              <span class="k">结果 / 耗时</span>
              <span class="v">
                ${r.success
                  ? html`<span class="pill ok">成功</span>`
                  : html`<span class="pill err">失败</span>`}
                <span class="muted" style="margin-left:6px;">${r.duration_ms ?? 0} ms</span>
              </span>
            </div>
            <div>
              <span class="k">本批条数${isBans && r.cursor ? " / 游标" : ""}</span>
              <span class="v">
                ${r.count ?? 0} 条${isBans && r.cursor ? ` · cursor ${r.cursor}` : ""}
              </span>
            </div>
            <div>
              <span class="k">摘要 / 错误信息</span>
              <span class="v ${r.success ? "" : "err-text"}">${r.message || "-"}</span>
            </div>
          </div>

          ${truncated
            ? html`<p class="muted" style="margin:0 0 8px;">
                内存中仅保留该批次前 ${items.length} 条明细（本批共 ${r.count} 条）。
              </p>`
            : nothing}

          <div class="table-wrap" style="box-shadow:none;">
            <table>
              <thead>
                <tr>
                  <th>IP:端口</th>
                  <th>客户端 / PeerID</th>
                  ${isBans ? html`<th>模块 / 规则</th>` : nothing}
                  <th>进度</th>
                  <th>${isBans ? "流量 (↑ / ↓)" : "增量流量 (↑ / ↓)"}</th>
                  <th>种子属性</th>
                </tr>
              </thead>
              <tbody>
                ${items.length === 0
                  ? html`
                      <tr>
                        <td colspan=${isBans ? 6 : 5} class="empty-state">
                          该次记录未附带条目明细
                        </td>
                      </tr>
                    `
                  : items.map(
                      (it) => html`
                        <tr>
                          <td>
                            <button
                              type="button"
                              class="ip-link"
                              @click=${() => {
                                this.detailRecord = null;
                                this.emit("navigate", { tab: "ip-lookup", ip: it.peer_ip });
                              }}
                            >
                              ${it.peer_ip}:${it.peer_port || 0}
                            </button>
                          </td>
                          <td>
                            <div>${it.peer_client_name || "-"}</div>
                            <div class="sub-line"><code>${it.peer_id || "-"}</code></div>
                          </td>
                          ${isBans
                            ? html`
                                <td>
                                  <div>${it.module || "-"}</div>
                                  <div class="sub-line"><code>${it.rule || "-"}</code></div>
                                </td>
                              `
                            : nothing}
                          <td>${fmtPct(it.peer_progress)}</td>
                          <td>
                            <div>↑ ${fmtBytes(it.to_peer_traffic)}</div>
                            <div class="sub-line">↓ ${fmtBytes(it.from_peer_traffic)}</div>
                          </td>
                          <td>
                            ${it.torrent_is_private
                              ? html`<span class="pill warn">私种</span>`
                              : html`<span class="pill">公开</span>`}
                          </td>
                        </tr>
                      `
                    )}
              </tbody>
            </table>
          </div>
        </div>
      </div>
    `;
  }

  render() {
    const d = this.data || {};
    const bans = d.bans || {};
    const swarm = d.swarm || {};
    const allRecords = Array.isArray(d.records) ? d.records : [];

    const countByType = {
      all: allRecords.length,
      submit_bans: 0,
      submit_swarm: 0,
    };
    for (const r of allRecords) {
      if (r.type === "submit_bans") countByType.submit_bans++;
      else if (r.type === "submit_swarm") countByType.submit_swarm++;
    }

    const filtered = allRecords.filter((r) => {
      if (this.typeFilter !== "all" && r.type !== this.typeFilter) return false;
      if (this.statusFilter === "ok" && !r.success) return false;
      if (this.statusFilter === "err" && r.success) return false;
      return true;
    });

    const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
    const currentPage = Math.min(this.page, totalPages);
    const startIdx = (currentPage - 1) * PAGE_SIZE;
    const pageRecords = filtered.slice(startIdx, startIdx + PAGE_SIZE);

    return html`
      ${this.error
        ? html`<div class="card err-text">加载失败: ${this.error}</div>`
        : nothing}

      <div class="kpi-grid">
        <div class="kpi-card">
          <div class="kpi-label">待上报封禁</div>
          <div class="kpi-value ${bans.pending_count > 0 ? "warn" : ""}">
            ${this.data ? bans.pending_count ?? 0 : "-"}
          </div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">待上报 Swarm</div>
          <div class="kpi-value ${swarm.pending_count > 0 ? "warn" : ""}">
            ${this.data ? swarm.pending_count ?? 0 : "-"}
          </div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">本次已上报封禁</div>
          <div class="kpi-value accent">
            ${this.data ? bans.session_sent ?? 0 : "-"}
          </div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">本次已上报 Swarm</div>
          <div class="kpi-value ok">
            ${this.data ? swarm.session_sent ?? 0 : "-"}
          </div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">内存保留记录</div>
          <div class="kpi-value">
            ${this.data ? `${d.total_stored ?? 0} / ${d.capacity ?? 200}` : "-"}
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>BTN 上报策略与连接状态</h2>
          <button
            type="button"
            class="btn secondary sm"
            @click=${() => this.emit("navigate", { tab: "config" })}
          >
            前往设置
          </button>
        </div>
        <div class="kv-list">
          <div>
            <span class="k">BTN 协同网络</span>
            <span class="v">
              ${d.btn_enabled
                ? d.config_success
                  ? html`<span class="pill ok">已启用 · 已协商</span>`
                  : html`<span class="pill warn">已启用 · 未协商</span>`
                : html`<span class="pill">未启用</span>`}
            </span>
          </div>
          <div>
            <span class="k">认证方式</span>
            <span class="v">
              ${d.authenticated ? "AppID + AppSecret" : "InstallationID（匿名）"}
            </span>
          </div>
          <div>
            <span class="k">上报范围</span>
            <span class="v">
              ${d.submit_bans_enabled || d.submit_swarm_enabled
                ? html`<span class="pill ok">全量上报（含私种不可逆哈希）</span>`
                : html`<span class="pill">未开启上报</span>`}
            </span>
          </div>
          <div>
            <span class="k">协商结果</span>
            <span class="v">${d.config_result || "-"}</span>
          </div>
        </div>
      </div>

      <div class="grid-2">
        ${this._renderChannelCard("封禁上报 (submit_bans)", d, bans, true)}
        ${this._renderChannelCard("Swarm 上报 (submit_swarm)", d, swarm, false)}
      </div>

      <div class="card">
        <div class="card-head">
          <h2>最近上报记录（内存）</h2>
          <span class="muted">
            仅保存在内存中，最多保留 ${d.capacity || 200} 条，重启后清空
          </span>
        </div>

        <div class="btn-subtabs">
          <div class="btn-subtab-group">
            ${TYPE_FILTERS.map(
              (f) => html`
                <button
                  type="button"
                  class="btn-subtab ${this.typeFilter === f.key ? "active" : ""}"
                  @click=${() => {
                    this.typeFilter = f.key;
                    this.page = 1;
                  }}
                >
                  ${f.label} (${countByType[f.key] ?? 0})
                </button>
              `
            )}
          </div>
          <div class="btn-subtab-group">
            ${STATUS_FILTERS.map(
              (f) => html`
                <button
                  type="button"
                  class="btn-subtab ${this.statusFilter === f.key ? "active" : ""}"
                  @click=${() => {
                    this.statusFilter = f.key;
                    this.page = 1;
                  }}
                >
                  ${f.label}
                </button>
              `
            )}
          </div>
        </div>

        <div class="table-wrap" style="box-shadow:none; margin-top:12px;">
          <table>
            <thead>
              <tr>
                <th style="width:64px;">#</th>
                <th style="width:170px;">时间</th>
                <th style="width:120px;">类型</th>
                <th style="width:88px;">结果</th>
                <th style="width:80px;">条数</th>
                <th style="width:90px;">耗时</th>
                <th>摘要 / 错误信息</th>
                <th style="width:88px;">操作</th>
              </tr>
            </thead>
            <tbody>
              ${this.loading && !this.data
                ? html`<tr><td colspan="8" class="empty-state">加载中...</td></tr>`
                : pageRecords.length === 0
                  ? html`
                      <tr>
                        <td colspan="8" class="empty-state">
                          ${allRecords.length === 0
                            ? "本次运行尚无上报记录"
                            : "当前筛选条件下暂无上报记录"}
                        </td>
                      </tr>
                    `
                  : pageRecords.map(
                      (rec) => html`
                        <tr>
                          <td class="muted">#${rec.id}</td>
                          <td>${fmtTime(rec.time)}</td>
                          <td>${this._renderTypeBadge(rec.type)}</td>
                          <td>
                            ${rec.success
                              ? html`<span class="pill ok">成功</span>`
                              : html`<span class="pill err">失败</span>`}
                          </td>
                          <td><strong>${rec.count ?? 0}</strong></td>
                          <td class="muted">${rec.duration_ms ?? 0} ms</td>
                          <td
                            class=${rec.success ? "" : "err-text"}
                            style="word-break:break-word;"
                          >
                            ${rec.message || "-"}
                          </td>
                          <td>
                            ${(rec.items || []).length > 0
                              ? html`
                                  <button
                                    type="button"
                                    class="btn secondary sm"
                                    @click=${() => {
                                      this.detailRecord = rec;
                                    }}
                                  >
                                    明细
                                  </button>
                                `
                              : html`<span class="muted">-</span>`}
                          </td>
                        </tr>
                      `
                    )}
            </tbody>
          </table>
        </div>

        <div class="pager">
          <button
            type="button"
            class="btn secondary sm"
            ?disabled=${currentPage <= 1}
            @click=${() => {
              if (currentPage > 1) this.page = currentPage - 1;
            }}
          >
            上一页
          </button>
          <span class="muted">
            第 ${currentPage} / ${totalPages} 页 (共 ${filtered.length} 条)
          </span>
          <button
            type="button"
            class="btn secondary sm"
            ?disabled=${currentPage >= totalPages}
            @click=${() => {
              if (currentPage < totalPages) this.page = currentPage + 1;
            }}
          >
            下一页
          </button>
        </div>
      </div>

      ${this._renderDetailModal()}
    `;
  }
}

customElements.define("bxl-btn-report", BxlBtnReport);
