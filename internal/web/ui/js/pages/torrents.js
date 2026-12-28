import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api } from "../api.js";
import { TaskController } from "../controllers.js";
import { fmtBytes, fmtTime } from "../format.js";
import {
  baseStyles,
  controlStyles,
  layoutStyles,
  tableStyles,
} from "../styles.js";
import "../components/pager.js";

export class BxlTorrents extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    tableStyles,
    css`
      .private-pill {
        margin-left: 6px;
      }
    `,
  ];

  static properties = {
    search: { state: true },
    page: { state: true },
    total: { state: true },
    pageSize: { state: true },
    items: { state: true },
  };

  constructor() {
    super();
    this.search = "";
    this.page = 1;
    this.total = 0;
    this.pageSize = 20;
    this.items = [];
    this._task = new TaskController(this);
  }

  willUpdate() {
    if (!this.hasUpdated) {
      this.refresh();
    }
  }

  refresh() {
    const q = encodeURIComponent(this.search.trim());
    return this._task.run(
      (signal) =>
        api(`/api/stats/torrents?q=${q}&page=${this.page}&pageSize=20`, {
          signal,
        }),
      {
        defaultError: "加载种子统计失败",
        onSuccess: (data) => {
          this.items = data.items || [];
          this.total = data.total || 0;
          this.pageSize = data.pageSize || 20;
        },
      }
    );
  }

  _doSearch() {
    this.page = 1;
    this.refresh();
  }

  _onSearchInput(e) {
    this.search = e.target.value;
  }

  _onSearchKeyDown(e) {
    if (e.key === "Enter") this._doSearch();
  }

  _onPageChange(e) {
    this.page = e.detail.page;
    this.refresh();
  }

  render() {
    return html`
      <div class="toolbar">
        <input
          type="search"
          .value=${this.search}
          placeholder="搜索种子名称或 InfoHash..."
          @input=${this._onSearchInput}
          @keydown=${this._onSearchKeyDown}
        />
        <button type="button" class="btn" @click=${this._doSearch}>查询</button>
      </div>

      ${this._task.error
        ? html`<div class="card err-text">加载失败: ${this._task.error}</div>`
        : nothing}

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
            ${this._task.loading && this.items.length === 0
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
                            ? html`<span class="pill warn private-pill">私种</span>`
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

      <bxl-pager
        .page=${this.page}
        .total=${this.total}
        .pageSize=${this.pageSize}
        unit="个种子"
        @page-change=${this._onPageChange}
      ></bxl-pager>
    `;
  }
}

customElements.define("bxl-torrents", BxlTorrents);
