import { html, nothing } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api } from "../api.js";
import { fmtBytes, fmtTime } from "../format.js";

export class BxlTorrents extends LightElement {
  static properties = {
    refreshTick: { type: Number },
    search: { state: true },
    page: { state: true },
    total: { state: true },
    pageSize: { state: true },
    items: { state: true },
    loading: { state: true },
    error: { state: true },
  };

  constructor() {
    super();
    this.refreshTick = 0;
    this.search = "";
    this.page = 1;
    this.total = 0;
    this.pageSize = 20;
    this.items = [];
    this.loading = false;
    this.error = "";
    this._reqSeq = 0;
  }

  updated(changed) {
    if (changed.has("refreshTick")) {
      this.load();
    }
  }

  async load() {
    const seq = ++this._reqSeq;
    this.loading = true;
    const q = encodeURIComponent(this.search.trim());
    try {
      const data = await api(
        `/api/stats/torrents?q=${q}&page=${this.page}&pageSize=20`
      );
      if (seq !== this._reqSeq) return;
      this.items = data.items || [];
      this.total = data.total || 0;
      this.pageSize = data.pageSize || 20;
      this.loading = false;
      this.error = "";
    } catch (err) {
      if (seq !== this._reqSeq) return;
      this.loading = false;
      this.error = err.message || "加载种子统计失败";
    }
  }

  _doSearch() {
    this.page = 1;
    this.load();
  }

  render() {
    const totalPages = Math.max(1, Math.ceil(this.total / (this.pageSize || 20)));
    return html`
      <div class="toolbar">
        <input
          type="search"
          .value=${this.search}
          placeholder="搜索种子名称或 InfoHash..."
          @input=${(e) => {
            this.search = e.target.value;
          }}
          @keydown=${(e) => {
            if (e.key === "Enter") this._doSearch();
          }}
        />
        <button type="button" class="btn" @click=${() => this._doSearch()}>查询</button>
      </div>

      ${this.error ? html`<div class="card err-text">加载失败: ${this.error}</div>` : nothing}

      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>种子名称 / InfoHash</th>
              <th>大小</th>
              <th>累计封禁次数</th>
              <th>涉及独立 IP</th>
              <th>累计消耗上传</th>
              <th>最近封禁时间</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            ${this.loading && this.items.length === 0
              ? html`<tr><td colspan="7" class="empty-state">加载中...</td></tr>`
              : this.items.length === 0
                ? html`
                    <tr>
                      <td colspan="7" class="empty-state">暂无种子封禁统计数据</td>
                    </tr>
                  `
                : this.items.map((t) => {
                    const key = t.torrent_hash || t.torrent_name;
                    const label = t.torrent_name || key;
                    return html`
                      <tr>
                        <td>
                          <strong>${t.torrent_name || t.torrent_hash}</strong>
                          ${t.torrent_is_private
                            ? html`<span class="pill warn" style="margin-left:6px;">私种</span>`
                            : nothing}
                          ${t.torrent_hash
                            ? html`<div class="sub-line"><code>${t.torrent_hash}</code></div>`
                            : nothing}
                        </td>
                        <td>${fmtBytes(t.torrent_size)}</td>
                        <td><span class="pill err">${t.ban_count}</span></td>
                        <td>${t.unique_ips}</td>
                        <td>${fmtBytes(t.total_uploaded)}</td>
                        <td>${fmtTime(t.last_ban_at)}</td>
                        <td>
                          <button
                            type="button"
                            class="btn secondary sm"
                            @click=${() =>
                              this.emit("navigate", {
                                tab: "ban-logs",
                                torrent: key,
                                label,
                              })}
                          >
                            查看日志
                          </button>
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
          第 ${this.page} / ${totalPages} 页（共 ${this.total} 个种子）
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

customElements.define("bxl-torrents", BxlTorrents);
