import { css, html, nothing, svg } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api } from "../api.js";
import { GeoController, TaskController } from "../controllers.js";
import { CHART_COLORS, fmtBytes, fmtTime } from "../format.js";
import {
  baseStyles,
  controlStyles,
  layoutStyles,
  tableStyles,
} from "../styles.js";
import "../components/pager.js";

export class BxlMetrics extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    tableStyles,
    css`
      .chart-box {
        width: 100%;
        min-height: 220px;
        display: flex;
        align-items: center;
        justify-content: center;
      }

      .chart-box svg {
        width: 100%;
        height: auto;
        display: block;
      }

      .donut-svg {
        max-width: 190px;
      }

      .legend-list {
        display: flex;
        flex-direction: column;
        gap: 6px;
        margin-top: 10px;
        font-size: 12px;
      }

      .legend-item {
        display: flex;
        align-items: center;
        justify-content: space-between;
        gap: 8px;
      }

      .legend-left {
        display: flex;
        align-items: center;
        gap: 6px;
        min-width: 0;
      }

      .legend-swatch {
        width: 10px;
        height: 10px;
        border-radius: 2px;
        flex-shrink: 0;
      }

      .bar-list {
        display: flex;
        flex-direction: column;
        gap: 8px;
      }

      .bar-row {
        display: grid;
        grid-template-columns: minmax(110px, 160px) 1fr 48px;
        align-items: center;
        gap: 10px;
        font-size: 12px;
      }

      .bar-label {
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
        color: var(--text);
      }

      .bar-track {
        height: 10px;
        background: #f1f5f9;
        border-radius: 999px;
        overflow: hidden;
      }

      .bar-fill {
        height: 100%;
        background: var(--accent);
        border-radius: 999px;
      }

      .bar-val {
        text-align: right;
        font-weight: 600;
        color: var(--text-secondary);
      }

      .rank-search {
        width: 220px;
      }
    `,
  ];

  static properties = {
    days: { state: true },
    chartData: { state: true },
    rankSearch: { state: true },
    rankPage: { state: true },
    rankTotal: { state: true },
    rankPageSize: { state: true },
    ranks: { state: true },
  };

  constructor() {
    super();
    this.days = 7;
    this.chartData = null;
    this.rankSearch = "";
    this.rankPage = 1;
    this.rankTotal = 0;
    this.rankPageSize = 20;
    this.ranks = [];
    this._chartTask = new TaskController(this);
    this._rankTask = new TaskController(this);
    this._geo = new GeoController(this);
  }

  willUpdate() {
    if (!this.hasUpdated) {
      this.refresh();
    }
  }

  refresh() {
    return Promise.all([this.loadCharts(), this.loadRanks()]);
  }

  loadCharts() {
    return this._chartTask.run(
      (signal) => api(`/api/stats/charts?days=${this.days}`, { signal }),
      {
        defaultError: "加载统计图表失败",
        silentLoading: Boolean(this.chartData),
        onSuccess: (data) => {
          this.chartData = data;
        },
      }
    );
  }

  loadRanks() {
    const q = encodeURIComponent(this.rankSearch.trim());
    return this._rankTask.run(
      (signal) =>
        api(`/api/stats/ranks?q=${q}&page=${this.rankPage}&pageSize=20`, {
          signal,
        }),
      {
        defaultError: "加载封禁排行失败",
        onSuccess: (data) => {
          this.ranks = data.items || [];
          this.rankTotal = data.total || 0;
          this.rankPageSize = data.pageSize || 20;
          this._geo.ensure(this.ranks.map((r) => r.ip));
        },
      }
    );
  }

  _setDays(d) {
    this.days = d;
    this.loadCharts();
  }

  _doRankSearch() {
    this.rankPage = 1;
    this.loadRanks();
  }

  _onRankSearchInput(e) {
    this.rankSearch = e.target.value;
  }

  _onRankSearchKeyDown(e) {
    if (e.key === "Enter") this._doRankSearch();
  }

  _onRankPageChange(e) {
    this.rankPage = e.detail.page;
    this.loadRanks();
  }

  _renderDailyChart(daily) {
    const total = daily.reduce((s, d) => s + (d.count || 0), 0);
    if (daily.length === 0 || total === 0) {
      return html`<div class="empty-state">该时间范围内暂无封禁记录</div>`;
    }
    const W = 540;
    const H = 210;
    const padL = 34;
    const padR = 14;
    const padT = 18;
    const padB = 34;
    const plotW = W - padL - padR;
    const plotH = H - padT - padB;
    const maxVal = Math.max(1, ...daily.map((d) => d.count));
    const step = plotW / daily.length;
    const barW = Math.max(4, Math.min(28, step * 0.62));
    const labelEvery = daily.length <= 10 ? 1 : daily.length <= 16 ? 2 : 5;

    return html`
      <svg viewBox="0 0 ${W} ${H}" preserveAspectRatio="xMidYMid meet">
        ${svg`
          <line x1=${padL} y1=${padT} x2=${padL} y2=${padT + plotH} stroke="#e2e8f0" />
          <line x1=${padL} y1=${padT + plotH} x2=${W - padR} y2=${padT + plotH} stroke="#cbd5e1" />
          <text x=${padL - 6} y=${padT + 4} text-anchor="end" font-size="10" fill="#64748b">${maxVal}</text>
          <text x=${padL - 6} y=${padT + plotH} text-anchor="end" font-size="10" fill="#64748b">0</text>
          ${daily.map((d, i) => {
            const h = (d.count / maxVal) * plotH;
            const x = padL + i * step + (step - barW) / 2;
            const y = padT + plotH - h;
            return svg`
              <rect
                x=${x.toFixed(1)}
                y=${y.toFixed(1)}
                width=${barW.toFixed(1)}
                height=${Math.max(1, h).toFixed(1)}
                rx="3"
                fill="#2563eb"
              >
                <title>${d.date}: ${d.count}</title>
              </rect>
              ${d.count > 0 && daily.length <= 14
                ? svg`
                    <text
                      x=${(x + barW / 2).toFixed(1)}
                      y=${(y - 4).toFixed(1)}
                      text-anchor="middle"
                      font-size="10"
                      fill="#475569"
                    >${d.count}</text>
                  `
                : nothing}
              ${i % labelEvery === 0 || i === daily.length - 1
                ? svg`
                    <text
                      x=${(x + barW / 2).toFixed(1)}
                      y=${H - 10}
                      text-anchor="middle"
                      font-size="10"
                      fill="#64748b"
                    >${String(d.date || "").slice(5)}</text>
                  `
                : nothing}
            `;
          })}
        `}
      </svg>
    `;
  }

  _renderModuleDonut(modules) {
    const total = modules.reduce((s, m) => s + (m.count || 0), 0);
    if (modules.length === 0 || total === 0) {
      return html`<div class="empty-state">暂无模块分布数据</div>`;
    }
    const r = 64;
    const cx = 90;
    const cy = 90;
    const circ = 2 * Math.PI * r;
    let offset = 0;
    const segments = modules.map((m, i) => {
      const frac = m.count / total;
      const len = frac * circ;
      const color = CHART_COLORS[i % CHART_COLORS.length];
      const curOffset = offset;
      offset += len;
      return { m, len, curOffset, color };
    });

    return html`
      <svg class="donut-svg" viewBox="0 0 180 180">
        ${svg`
          ${segments.map(
            (s) => svg`
              <circle
                cx=${cx}
                cy=${cy}
                r=${r}
                fill="none"
                stroke=${s.color}
                stroke-width="22"
                stroke-dasharray="${s.len.toFixed(2)} ${(circ - s.len).toFixed(2)}"
                stroke-dashoffset=${(-s.curOffset).toFixed(2)}
                transform="rotate(-90 ${cx} ${cy})"
              >
                <title>${s.m.name}: ${s.m.count}</title>
              </circle>
            `
          )}
          <text x=${cx} y=${cy - 4} text-anchor="middle" font-size="18" font-weight="700" fill="#1e293b">${total}</text>
          <text x=${cx} y=${cy + 14} text-anchor="middle" font-size="11" fill="#64748b">总命中</text>
        `}
      </svg>
    `;
  }

  render() {
    const daily = (this.chartData && this.chartData.daily) || [];
    const modules = (this.chartData && this.chartData.by_module) || [];
    const clients = (this.chartData && this.chartData.top_clients) || [];
    const dailyTotal = daily.reduce((s, d) => s + (d.count || 0), 0);
    const modTotal = modules.reduce((s, m) => s + (m.count || 0), 0);
    const maxClient = Math.max(1, ...clients.map((c) => c.count || 0));
    const baseRank = (this.rankPage - 1) * (this.rankPageSize || 20);
    const errorMsg = this._chartTask.error || this._rankTask.error;

    return html`
      <div class="toolbar">
        <span class="muted">统计时间范围：</span>
        <div class="btn-group">
          ${[7, 14, 30].map(
            (d) => html`
              <button
                type="button"
                class=${this.days === d ? "btn sm" : "btn secondary sm"}
                @click=${() => this._setDays(d)}
              >
                近 ${d} 天
              </button>
            `
          )}
        </div>
      </div>

      ${errorMsg
        ? html`<div class="card err-text">加载失败: ${errorMsg}</div>`
        : nothing}

      <div class="grid-2">
        <div class="card">
          <div class="card-head">
            <h3>每日封禁趋势</h3>
            <span class="muted">区间合计 ${dailyTotal} 次</span>
          </div>
          <div class="chart-box">${this._renderDailyChart(daily)}</div>
        </div>

        <div class="card">
          <div class="card-head">
            <h3>封禁模块占比</h3>
          </div>
          <div class="chart-box">${this._renderModuleDonut(modules)}</div>
          ${modTotal > 0
            ? html`
                <div class="legend-list">
                  ${modules.map((m, i) => {
                    const color = CHART_COLORS[i % CHART_COLORS.length];
                    const pct = ((m.count / modTotal) * 100).toFixed(1);
                    return html`
                      <div class="legend-item">
                        <div class="legend-left">
                          <span class="legend-swatch" style="background:${color}"></span>
                          <span>${m.name}</span>
                        </div>
                        <span class="muted">${m.count} (${pct}%)</span>
                      </div>
                    `;
                  })}
                </div>
              `
            : nothing}
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h3>被封客户端 Top 10</h3>
        </div>
        <div class="bar-list">
          ${clients.length === 0
            ? html`<div class="empty-state">暂无被封客户端统计</div>`
            : clients.map(
                (c) => html`
                  <div class="bar-row">
                    <div class="bar-label" title=${c.name}>${c.name}</div>
                    <div class="bar-track">
                      <div
                        class="bar-fill"
                        style="width:${((c.count / maxClient) * 100).toFixed(1)}%"
                      ></div>
                    </div>
                    <div class="bar-val">${c.count}</div>
                  </div>
                `
              )}
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h2>封禁频次排行 (Top IP)</h2>
          <div class="btn-group">
            <input
              type="search"
              class="rank-search"
              .value=${this.rankSearch}
              placeholder="筛选 IP / 客户端 / 模块..."
              @input=${this._onRankSearchInput}
              @keydown=${this._onRankSearchKeyDown}
            />
            <button type="button" class="btn sm" @click=${this._doRankSearch}>
              查询
            </button>
          </div>
        </div>
        <div class="table-wrap flat">
          <table>
            <thead>
              <tr>
                <th>排名</th>
                <th>IP 地址</th>
                <th>累计封禁次数</th>
                <th>涉及种子数</th>
                <th>累计消耗上传</th>
                <th>最近客户端 / 模块</th>
                <th>最近封禁时间</th>
              </tr>
            </thead>
            <tbody>
              ${this._rankTask.loading && this.ranks.length === 0
                ? html`<tr><td colspan="7" class="empty-state">加载中...</td></tr>`
                : this.ranks.length === 0
                  ? html`<tr><td colspan="7" class="empty-state">暂无封禁排行数据</td></tr>`
                  : this.ranks.map((r, i) => {
                      const geo = this._geo.short(r.ip);
                      return html`
                        <tr>
                          <td><strong>#${baseRank + i + 1}</strong></td>
                          <td>
                            <button
                              type="button"
                              class="ip-link"
                              @click=${() =>
                                this.emit("navigate", { tab: "ip-lookup", ip: r.ip })}
                            >
                              ${r.ip}
                            </button>
                            ${geo ? html`<div class="sub-line">${geo}</div>` : nothing}
                          </td>
                          <td><span class="pill err">${r.ban_count}</span></td>
                          <td>${r.unique_torrents}</td>
                          <td>${fmtBytes(r.total_uploaded)}</td>
                          <td>
                            <div>${r.last_client || "-"}</div>
                            <div class="sub-line">
                              <span class="pill accent">${r.last_module || "-"}</span>
                            </div>
                          </td>
                          <td>${fmtTime(r.last_ban_at)}</td>
                        </tr>
                      `;
                    })}
            </tbody>
          </table>
        </div>
        <bxl-pager
          .page=${this.rankPage}
          .total=${this.rankTotal}
          .pageSize=${this.rankPageSize}
          unit="个 IP"
          @page-change=${this._onRankPageChange}
        ></bxl-pager>
      </div>
    `;
  }
}

customElements.define("bxl-metrics", BxlMetrics);
