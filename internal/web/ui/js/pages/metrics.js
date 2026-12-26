import { html, svg, nothing } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api, fetchMissingGeo, getCachedGeo } from "../api.js";
import { CHART_COLORS, fmtBytes, fmtGeoShort, fmtTime } from "../format.js";

export class BxlMetrics extends LightElement {
  static properties = {
    refreshTick: { type: Number },
    days: { state: true },
    chartData: { state: true },
    rankSearch: { state: true },
    rankPage: { state: true },
    rankTotal: { state: true },
    rankPageSize: { state: true },
    ranks: { state: true },
    loadingRanks: { state: true },
    error: { state: true },
  };

  constructor() {
    super();
    this.refreshTick = 0;
    this.days = 7;
    this.chartData = null;
    this.rankSearch = "";
    this.rankPage = 1;
    this.rankTotal = 0;
    this.rankPageSize = 20;
    this.ranks = [];
    this.loadingRanks = false;
    this.error = "";
    this._chartSeq = 0;
    this._rankSeq = 0;
  }

  updated(changed) {
    if (changed.has("refreshTick")) {
      this.loadAll();
    }
  }

  async loadAll() {
    await Promise.all([this.loadCharts(), this.loadRanks()]);
  }

  async loadCharts() {
    const seq = ++this._chartSeq;
    try {
      const data = await api(`/api/stats/charts?days=${this.days}`);
      if (seq !== this._chartSeq) return;
      this.chartData = data;
      this.error = "";
    } catch (err) {
      if (seq !== this._chartSeq) return;
      this.error = err.message || "加载统计图表失败";
    }
  }

  async loadRanks() {
    const seq = ++this._rankSeq;
    this.loadingRanks = true;
    const q = encodeURIComponent(this.rankSearch.trim());
    try {
      const data = await api(
        `/api/stats/ranks?q=${q}&page=${this.rankPage}&pageSize=20`
      );
      if (seq !== this._rankSeq) return;
      this.ranks = data.items || [];
      this.rankTotal = data.total || 0;
      this.rankPageSize = data.pageSize || 20;
      this.loadingRanks = false;
      const ips = this.ranks.map((r) => r.ip);
      fetchMissingGeo(ips).then((updated) => {
        if (updated && seq === this._rankSeq) this.requestUpdate();
      });
    } catch (err) {
      if (seq !== this._rankSeq) return;
      this.loadingRanks = false;
      this.error = err.message || "加载封禁排行失败";
    }
  }

  _setDays(d) {
    this.days = d;
    this.loadCharts();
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
      <svg viewBox="0 0 180 180" style="max-width:190px;">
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

    const totalPages = Math.max(1, Math.ceil(this.rankTotal / (this.rankPageSize || 20)));
    const baseRank = (this.rankPage - 1) * (this.rankPageSize || 20);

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

      ${this.error ? html`<div class="card err-text">加载失败: ${this.error}</div>` : nothing}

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
              style="width:220px;"
              .value=${this.rankSearch}
              placeholder="筛选 IP / 客户端 / 模块..."
              @input=${(e) => {
                this.rankSearch = e.target.value;
              }}
              @keydown=${(e) => {
                if (e.key === "Enter") {
                  this.rankPage = 1;
                  this.loadRanks();
                }
              }}
            />
            <button
              type="button"
              class="btn sm"
              @click=${() => {
                this.rankPage = 1;
                this.loadRanks();
              }}
            >
              查询
            </button>
          </div>
        </div>
        <div class="table-wrap" style="box-shadow:none;">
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
              ${this.loadingRanks && this.ranks.length === 0
                ? html`<tr><td colspan="7" class="empty-state">加载中...</td></tr>`
                : this.ranks.length === 0
                  ? html`<tr><td colspan="7" class="empty-state">暂无封禁排行数据</td></tr>`
                  : this.ranks.map((r, i) => {
                      const geo = fmtGeoShort(getCachedGeo(r.ip));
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
        <div class="pager">
          <button
            type="button"
            class="btn secondary sm"
            ?disabled=${this.rankPage <= 1}
            @click=${() => {
              if (this.rankPage > 1) {
                this.rankPage--;
                this.loadRanks();
              }
            }}
          >
            上一页
          </button>
          <span class="muted">
            第 ${this.rankPage} / ${totalPages} 页（共 ${this.rankTotal} 个 IP）
          </span>
          <button
            type="button"
            class="btn secondary sm"
            ?disabled=${this.rankPage >= totalPages}
            @click=${() => {
              if (this.rankPage < totalPages) {
                this.rankPage++;
                this.loadRanks();
              }
            }}
          >
            下一页
          </button>
        </div>
      </div>
    `;
  }
}

customElements.define("bxl-metrics", BxlMetrics);
