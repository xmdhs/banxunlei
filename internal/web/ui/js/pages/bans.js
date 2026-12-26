import { html, nothing } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api, fetchMissingGeo, getCachedGeo } from "../api.js";
import {
  censysURL,
  fmtBytes,
  fmtGeoShort,
  fmtRemaining,
  fmtTime,
  renderProgressBar,
  threatbookURL,
} from "../format.js";

export class BxlBans extends LightElement {
  static properties = {
    mode: { type: String }, // "active" | "logs"
    modules: { type: Array },
    torrentFilter: { type: String },
    torrentLabel: { type: String },
    refreshTick: { type: Number },
    search: { state: true },
    moduleFilter: { state: true },
    sort: { state: true },
    page: { state: true },
    total: { state: true },
    pageSize: { state: true },
    items: { state: true },
    loading: { state: true },
    error: { state: true },
  };

  constructor() {
    super();
    this.mode = "active";
    this.modules = [];
    this.torrentFilter = "";
    this.torrentLabel = "";
    this.refreshTick = 0;
    this.search = "";
    this.moduleFilter = "";
    this.sort = "ban_at:desc";
    this.page = 1;
    this.total = 0;
    this.pageSize = 20;
    this.items = [];
    this.loading = false;
    this.error = "";
    this._reqSeq = 0;
  }

  updated(changed) {
    if (changed.has("mode")) {
      this.search = "";
      this.moduleFilter = "";
      this.sort = "ban_at:desc";
      this.page = 1;
      this.load();
      return;
    }
    if (changed.has("torrentFilter")) {
      this.page = 1;
      this.load();
      return;
    }
    if (changed.has("refreshTick")) {
      this.load();
    }
  }

  async load() {
    const seq = ++this._reqSeq;
    this.loading = true;
    const isActive = this.mode === "active";
    const params = new URLSearchParams({
      active: isActive ? "1" : "0",
      page: String(this.page),
      pageSize: "20",
    });
    if (this.search.trim()) params.set("q", this.search.trim());
    if (this.moduleFilter) params.set("module", this.moduleFilter);
    if (isActive) {
      const [sortBy, order] = (this.sort || "ban_at:desc").split(":");
      params.set("sort", sortBy);
      params.set("order", order || "desc");
    } else if (this.torrentFilter) {
      params.set("torrent", this.torrentFilter);
    }

    try {
      const data = await api(`/api/bans?${params.toString()}`);
      if (seq !== this._reqSeq) return;
      this.items = data.items || [];
      this.total = data.total || 0;
      this.pageSize = data.pageSize || 20;
      this.loading = false;
      this.error = "";
      const ips = this.items.map((r) => r.peer_ip);
      fetchMissingGeo(ips).then((updated) => {
        if (updated && seq === this._reqSeq) this.requestUpdate();
      });
    } catch (err) {
      if (seq !== this._reqSeq) return;
      this.loading = false;
      this.error = err.message || "加载封禁列表失败";
    }
  }

  _doSearch() {
    this.page = 1;
    this.load();
  }

  async _unban(ip) {
    if (!confirm(`确定解封 IP ${ip} 吗？`)) return;
    try {
      await api("/api/bans/unban", {
        method: "POST",
        body: JSON.stringify({ ip }),
      });
      await this.load();
      this.emit("data-mutated");
    } catch (err) {
      alert("解封失败: " + err.message);
    }
  }

  async _clearAll() {
    if (!confirm("确定清空当前全部生效中的封禁记录并同步到 qBittorrent 吗？")) {
      return;
    }
    try {
      const res = await api("/api/bans/clear", { method: "POST" });
      alert(`已解封 ${res.cleared ?? 0} 条记录`);
      this.page = 1;
      await this.load();
      this.emit("data-mutated");
    } catch (err) {
      alert("清空失败: " + err.message);
    }
  }

  render() {
    const isActive = this.mode === "active";
    const now = Date.now();
    const totalPages = Math.max(1, Math.ceil(this.total / (this.pageSize || 20)));
    const mods = Array.isArray(this.modules) ? this.modules : [];

    return html`
      <div class="toolbar">
        <input
          type="search"
          .value=${this.search}
          placeholder=${isActive
            ? "搜索 IP / 客户端 / PeerID / 规则 / 种子..."
            : "搜索历史封禁 IP / 客户端 / PeerID / 规则 / 种子..."}
          @input=${(e) => {
            this.search = e.target.value;
          }}
          @keydown=${(e) => {
            if (e.key === "Enter") this._doSearch();
          }}
        />
        <select
          .value=${this.moduleFilter}
          @change=${(e) => {
            this.moduleFilter = e.target.value;
            this._doSearch();
          }}
        >
          <option value="">全部模块</option>
          ${mods.map(
            (m) => html`<option value=${m} ?selected=${m === this.moduleFilter}>${m}</option>`
          )}
        </select>

        ${isActive
          ? html`
              <select
                .value=${this.sort}
                @change=${(e) => {
                  this.sort = e.target.value;
                  this._doSearch();
                }}
              >
                <option value="ban_at:desc" ?selected=${this.sort === "ban_at:desc"}>最新封禁优先</option>
                <option value="expire_at:asc" ?selected=${this.sort === "expire_at:asc"}>即将过期优先</option>
                <option value="to_peer_traffic:desc" ?selected=${this.sort === "to_peer_traffic:desc"}>上传流量从高到低</option>
                <option value="peer_progress:asc" ?selected=${this.sort === "peer_progress:asc"}>进度从低到高</option>
              </select>
            `
          : this.torrentFilter
            ? html`
                <span class="filter-badge">
                  <span>种子: ${this.torrentLabel || this.torrentFilter}</span>
                  <button
                    type="button"
                    title="清除种子筛选"
                    @click=${() =>
                      this.emit("navigate", { tab: "ban-logs", torrent: "", label: "" })}
                  >
                    ×
                  </button>
                </span>
              `
            : nothing}

        <button type="button" class="btn" @click=${() => this._doSearch()}>查询</button>
        ${isActive
          ? html`
              <button
                type="button"
                class="btn secondary"
                @click=${() => this.emit("open-manual-ban", { ip: "" })}
              >
                手动封禁 IP
              </button>
              <button type="button" class="btn danger" @click=${() => this._clearAll()}>
                清空当前封禁
              </button>
            `
          : nothing}
      </div>

      ${this.error ? html`<div class="card err-text">加载失败: ${this.error}</div>` : nothing}

      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>IP:端口</th>
              <th>客户端 / PeerID</th>
              <th>命中模块与规则</th>
              <th>种子 / 流量 / 进度</th>
              <th>${isActive ? "封禁与剩余时间" : "状态与时间"}</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            ${this.loading && this.items.length === 0
              ? html`<tr><td colspan="6" class="empty-state">加载中...</td></tr>`
              : this.items.length === 0
                ? html`<tr><td colspan="6" class="empty-state">暂无匹配的封禁记录</td></tr>`
                : this.items.map((r) => {
                    const rowActive = !r.unbanned && r.expire_at > now;
                    const geo = fmtGeoShort(getCachedGeo(r.peer_ip));
                    return html`
                      <tr>
                        <td>
                          <button
                            type="button"
                            class="ip-link"
                            @click=${() =>
                              this.emit("navigate", { tab: "ip-lookup", ip: r.peer_ip })}
                          >
                            ${r.peer_ip}${r.peer_port ? `:${r.peer_port}` : ""}
                          </button>
                          ${geo ? html`<div class="sub-line">${geo}</div>` : nothing}
                          <div class="sub-line">
                            <a
                              href=${threatbookURL(r.peer_ip)}
                              target="_blank"
                              rel="noopener noreferrer"
                              >微步</a
                            >
                            ·
                            <a
                              href=${censysURL(r.peer_ip)}
                              target="_blank"
                              rel="noopener noreferrer"
                              >Censys</a
                            >
                          </div>
                        </td>
                        <td>
                          <div>${r.peer_client_name || "-"}</div>
                          <div class="sub-line"><code>${r.peer_id || "-"}</code></div>
                        </td>
                        <td>
                          <span class="pill accent">${r.module || "-"}</span>
                          <div class="sub-line"><code>${r.rule || "-"}</code></div>
                          ${r.description
                            ? html`<div class="sub-line">${r.description}</div>`
                            : nothing}
                        </td>
                        <td>
                          <div>
                            ${r.torrent_name || "-"}
                            ${r.torrent_is_private
                              ? html`<span class="pill warn" style="margin-left:4px;">私种</span>`
                              : nothing}
                          </div>
                          <div class="sub-line">
                            ↑ ${fmtBytes(r.to_peer_traffic)} / ↓ ${fmtBytes(r.from_peer_traffic)}
                            ${r.peer_flag
                              ? html` · <code>${r.peer_flag}</code>`
                              : nothing}
                          </div>
                          ${renderProgressBar(r.peer_progress)}
                        </td>
                        <td>
                          ${r.unbanned
                            ? html`<span class="pill">已解封</span>`
                            : rowActive
                              ? html`<span class="pill err"
                                  >生效中 · ${fmtRemaining(r.expire_at)}</span
                                >`
                              : html`<span class="pill">已过期</span>`}
                          <div class="sub-line">封禁: ${fmtTime(r.ban_at)}</div>
                          <div class="sub-line">到期: ${fmtTime(r.expire_at)}</div>
                        </td>
                        <td>
                          <div class="btn-group">
                            <button
                              type="button"
                              class="btn secondary sm"
                              @click=${() => this.emit("open-ban-detail", { record: r })}
                            >
                              详情
                            </button>
                            <button
                              type="button"
                              class="btn secondary sm"
                              @click=${() =>
                                this.emit("navigate", { tab: "ip-lookup", ip: r.peer_ip })}
                            >
                              档案
                            </button>
                            ${rowActive
                              ? html`
                                  <button
                                    type="button"
                                    class="btn danger sm"
                                    @click=${() => this._unban(r.peer_ip)}
                                  >
                                    解封
                                  </button>
                                `
                              : nothing}
                          </div>
                        </td>
                      </tr>
                    `;
                  })}
          </tbody>
        </table>
      </div>

      <div class="pager">
        <button
          type="button"
          class="btn secondary sm"
          ?disabled=${this.page <= 1}
          @click=${() => {
            if (this.page > 1) {
              this.page--;
              this.load();
            }
          }}
        >
          上一页
        </button>
        <span class="muted">
          第 ${this.page} / ${totalPages} 页（共 ${this.total} 条${isActive ? "生效记录" : "历史记录"}）
        </span>
        <button
          type="button"
          class="btn secondary sm"
          ?disabled=${this.page >= totalPages}
          @click=${() => {
            if (this.page < totalPages) {
              this.page++;
              this.load();
            }
          }}
        >
          下一页
        </button>
      </div>
    `;
  }
}

customElements.define("bxl-bans", BxlBans);
