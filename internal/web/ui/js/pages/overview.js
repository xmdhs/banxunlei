import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api } from "../api.js";
import { GeoController, TaskController } from "../controllers.js";
import {
  fmtBytes,
  fmtSpeed,
  fmtTime,
  renderProgressBar,
} from "../format.js";
import {
  baseStyles,
  controlStyles,
  layoutStyles,
  tableStyles,
} from "../styles.js";
import "../components/modal.js";

export class BxlOverview extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    tableStyles,
    css`
      .ability-grid {
        display: grid;
        grid-template-columns: repeat(auto-fill, minmax(210px, 1fr));
        gap: 10px;
        margin-top: 12px;
      }

      .ability {
        background: var(--surface-subtle);
        border: 1px solid var(--border);
        border-radius: 8px;
        padding: 10px 12px;
        font-size: 12px;
      }

      .ability-head {
        display: flex;
        justify-content: space-between;
        align-items: center;
        gap: 6px;
        margin-bottom: 4px;
      }

      .ability .name {
        font-weight: 600;
        color: var(--text);
      }

      .ability .meta {
        color: var(--muted);
        margin-top: 3px;
        word-break: break-word;
      }

      .private-pill {
        margin-left: 6px;
      }
    `,
  ];

  static properties = {
    overview: { state: true },
    activeSnap: { state: true },
    modalTorrent: { state: true },
  };

  constructor() {
    super();
    this.overview = null;
    this.activeSnap = null;
    this.modalTorrent = null;
    this._sortedAbilities = [];
    this._task = new TaskController(this, { initialLoading: true });
    this._geo = new GeoController(this);
  }

  willUpdate(changed) {
    if (!this.hasUpdated) {
      this.refresh();
    }
    if (changed.has("overview")) {
      const abilities = this.overview?.btn?.abilities || [];
      this._sortedAbilities = [...abilities].sort((a, b) =>
        String(a.name || "").localeCompare(String(b.name || ""))
      );
    }
  }

  refresh() {
    return this._task.run(
      (signal) =>
        Promise.all([
          api("/api/overview", { signal }),
          api("/api/torrents/active", { signal }),
        ]),
      {
        defaultError: "加载总览失败",
        silentLoading: Boolean(this.overview),
        onSuccess: ([d, snap]) => {
          this.overview = d;
          this.activeSnap = snap;
          this.emit("overview-updated", {
            qbConnected: !!d.qb_connected,
            modules: Array.isArray(d.modules) ? d.modules : [],
          });
          if (this.modalTorrent) {
            const updated = (snap?.torrents || []).find(
              (t) => t.hash === this.modalTorrent.hash
            );
            if (updated) {
              this.modalTorrent = updated;
              this._loadPeersGeo(updated);
            }
          }
        },
      }
    );
  }

  _openPeers(torrent) {
    this.modalTorrent = torrent;
    this._loadPeersGeo(torrent);
  }

  _closePeers() {
    this.modalTorrent = null;
  }

  _loadPeersGeo(torrent) {
    const ips = (torrent?.peers || []).map((p) => p.ip);
    this._geo.ensure(ips);
  }

  _renderAbility(ab) {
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
    return html`
      <div class="ability">
        <div class="ability-head">
          <span class="name">${ab.name}</span>
          <span class="pill ${pillClass}">${pillText}</span>
        </div>
        <div class="meta">${msg || "-"}</div>
        <div class="meta">更新: ${fmtTime(updatedAt)}</div>
      </div>
    `;
  }

  _renderPeersModal() {
    const t = this.modalTorrent;
    const peers = t?.peers || [];
    const heading = t
      ? `在线 Peer · ${t.name || t.hash} (${t.peer_count || 0})`
      : "";

    return html`
      <bxl-modal
        ?open=${Boolean(t)}
        wide
        .heading=${heading}
        @close=${this._closePeers}
      >
        ${t
          ? html`
              <div class="table-wrap flat">
                <table>
                  <thead>
                    <tr>
                      <th>IP:端口</th>
                      <th>客户端 / PeerID</th>
                      <th>进度</th>
                      <th>上传 / 下载</th>
                      <th>Flags</th>
                      <th>状态</th>
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    ${peers.length === 0
                      ? html`
                          <tr>
                            <td colspan="7" class="empty-state">
                              该种子当前无在线 Peer
                            </td>
                          </tr>
                        `
                      : peers.map((p) => {
                          const geo = this._geo.short(p.ip);
                          return html`
                            <tr>
                              <td>
                                <button
                                  type="button"
                                  class="ip-link"
                                  @click=${() => {
                                    this._closePeers();
                                    this.emit("navigate", {
                                      tab: "ip-lookup",
                                      ip: p.ip,
                                    });
                                  }}
                                >
                                  ${p.ip}:${p.port || 0}
                                </button>
                                ${geo ? html`<div class="sub-line">${geo}</div>` : nothing}
                              </td>
                              <td>
                                <div>${p.client || "-"}</div>
                                <div class="sub-line"><code>${p.peer_id || "-"}</code></div>
                              </td>
                              <td>${renderProgressBar(p.progress)}</td>
                              <td>
                                <div>↑ ${fmtBytes(p.uploaded)}</div>
                                <div class="sub-line">↓ ${fmtBytes(p.downloaded)}</div>
                              </td>
                              <td><code>${p.flags || "-"}</code></td>
                              <td>
                                ${p.banned
                                  ? html`<span class="pill err">已封禁</span>`
                                  : html`<span class="pill ok">正常</span>`}
                              </td>
                              <td>
                                <div class="btn-group">
                                  <button
                                    type="button"
                                    class="btn secondary sm"
                                    @click=${() => {
                                      this._closePeers();
                                      this.emit("navigate", {
                                        tab: "ip-lookup",
                                        ip: p.ip,
                                      });
                                    }}
                                  >
                                    档案
                                  </button>
                                  ${p.banned
                                    ? nothing
                                    : html`
                                        <button
                                          type="button"
                                          class="btn danger sm"
                                          @click=${() =>
                                            this.emit("open-manual-ban", { ip: p.ip })}
                                        >
                                          封禁
                                        </button>
                                      `}
                                </div>
                              </td>
                            </tr>
                          `;
                        })}
                  </tbody>
                </table>
              </div>
            `
          : nothing}
      </bxl-modal>
    `;
  }

  render() {
    const d = this.overview || {};
    const b = d.btn || {};
    const abilities = this._sortedAbilities;
    const snap = this.activeSnap;
    const torrents = (snap && snap.torrents) || [];

    let btnSummaryText = "未启用";
    let btnSummaryCls = "pill";
    if (b.enabled) {
      if (b.config_success) {
        btnSummaryText = "已连接";
        btnSummaryCls = "pill ok";
      } else {
        btnSummaryText = "连接异常";
        btnSummaryCls = "pill warn";
      }
    }

    return html`
      ${this._task.error
        ? html`<div class="card err-text">加载失败: ${this._task.error}</div>`
        : nothing}

      <div class="kpi-grid">
        <div class="kpi-card">
          <div class="kpi-label">当前生效封禁 IP</div>
          <div class="kpi-value accent">${d.active_ips ?? "-"}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">今日新增封禁</div>
          <div class="kpi-value warn">${d.today_bans ?? "-"}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">累计封禁记录</div>
          <div class="kpi-value">${d.total_bans ?? "-"}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">活跃种子</div>
          <div class="kpi-value ok">${d.active_torrents ?? "-"}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">在线 Peer</div>
          <div class="kpi-value">${d.active_peers ?? "-"}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">外部 IP 规则</div>
          <div class="kpi-value">${d.external_rules ?? "-"}</div>
        </div>
      </div>

      <div class="grid-2">
        <div class="card">
          <div class="card-head">
            <h2>下载器与扫描状态</h2>
            <span class="muted">
              ${d.last_scan_at ? "最近扫描: " + fmtTime(d.last_scan_at) : "尚未完成扫描"}
            </span>
          </div>
          <div class="kv-list">
            <div>
              <span class="k">qBittorrent 地址</span>
              <span class="v">${d.qb_root || "-"}</span>
            </div>
            <div>
              <span class="k">连接状态</span>
              <span class="v">
                ${d.qb_connected
                  ? html`<span class="pill ok">已连接</span>`
                  : html`<span class="pill err">未连接</span>`}
              </span>
            </div>
            <div>
              <span class="k">最近扫描错误</span>
              <span class=${d.last_scan_error ? "v err-text" : "v muted"}>
                ${d.last_scan_error || "无"}
              </span>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-head">
            <h2>BTN 协同网络状态</h2>
            <span class=${btnSummaryCls}>${btnSummaryText}</span>
          </div>
          <div class="kv-list">
            <div>
              <span class="k">配置地址</span>
              <span class="v">${b.config_url || "-"}</span>
            </div>
            <div>
              <span class="k">安装 ID</span>
              <span class="v"><code>${b.installation_id || "-"}</code></span>
            </div>
            <div>
              <span class="k">上报开关 (submit_bans)</span>
              <span class="v">${b.submit ? "已开启" : "已关闭"}</span>
            </div>
            <div>
              <span class="k">网络协议</span>
              <span class="v">${b.force_ipv4 ? "仅 IPv4" : "默认（双栈/优先 IPv6）"}</span>
            </div>
            <div>
              <span class="k">协商结果</span>
              <span class="v">${b.config_result || "-"}</span>
            </div>
          </div>
          ${abilities.length > 0
            ? html`<div class="ability-grid">
                ${abilities.map((ab) => this._renderAbility(ab))}
              </div>`
            : nothing}
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>实时活跃种子与在线 Peer</h2>
          <span class="muted">
            ${snap && snap.updated_at
              ? `快照时间: ${fmtTime(snap.updated_at)} · 共 ${snap.total_torrents || 0} 个活跃种子 / ${snap.total_peers || 0} 个在线 Peer`
              : "尚未捕获活跃种子快照"}
          </span>
        </div>
        <div class="table-wrap flat">
          <table>
            <thead>
              <tr>
                <th>种子名称</th>
                <th>大小</th>
                <th>进度</th>
                <th>上传速率</th>
                <th>在线 Peer</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              ${this._task.loading && !snap
                ? html`<tr><td colspan="6" class="empty-state">加载中...</td></tr>`
                : torrents.length === 0
                  ? html`
                      <tr>
                        <td colspan="6" class="empty-state">当前无活跃上传/下载种子</td>
                      </tr>
                    `
                  : torrents.map(
                      (t) => html`
                        <tr>
                          <td>
                            <strong>${t.name || t.hash}</strong>
                            ${t.is_private
                              ? html`<span class="pill warn private-pill">私种</span>`
                              : nothing}
                            <div class="sub-line"><code>${t.hash}</code></div>
                          </td>
                          <td>${fmtBytes(t.size)}</td>
                          <td>${renderProgressBar(t.progress, true)}</td>
                          <td>${fmtSpeed(t.up_speed)}</td>
                          <td>
                            <span class="pill ${t.peer_count > 0 ? "accent" : ""}">
                              ${t.peer_count}
                            </span>
                          </td>
                          <td>
                            <button
                              type="button"
                              class="btn secondary sm"
                              ?disabled=${(t.peer_count || 0) === 0}
                              @click=${() => this._openPeers(t)}
                            >
                              查看 Peers (${t.peer_count || 0})
                            </button>
                          </td>
                        </tr>
                      `
                    )}
            </tbody>
          </table>
        </div>
      </div>

      ${this._renderPeersModal()}
    `;
  }
}

customElements.define("bxl-overview", BxlOverview);
