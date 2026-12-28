import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api } from "../api.js";
import { TaskController } from "../controllers.js";
import { fmtTime, singleHostIPFromCIDR } from "../format.js";
import {
  baseStyles,
  controlStyles,
  layoutStyles,
  tableStyles,
} from "../styles.js";
import "../components/pager.js";

const CAT_LIST = [
  { key: "deny", label: "拒绝 IP" },
  { key: "allow", label: "允许 IP" },
  { key: "permissive", label: "宽容白名单" },
  { key: "peer_identity", label: "云端身份规则" },
];

const IDENTITY_BADGES = {
  peer_id: { label: "PeerID", cls: "accent" },
  client_name: { label: "ClientName", cls: "warn" },
  ip: { label: "IP / CIDR", cls: "err" },
  port: { label: "Port", cls: "ok" },
};

export class BxlBtnRules extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    tableStyles,
    css`
      .search-input {
        width: 240px;
      }

      .err-banner {
        margin-top: 10px;
      }

      .rules-table {
        margin-top: 12px;
      }

      .col-idx {
        width: 60px;
      }

      .col-type {
        width: 110px;
      }

      .col-name {
        width: 180px;
      }

      .col-method {
        width: 120px;
      }

      .col-cidr {
        width: 240px;
      }

      .col-action {
        width: 96px;
      }

      .break-all {
        word-break: break-all;
      }

      .comment-cell {
        white-space: pre-wrap;
        word-break: break-word;
      }
    `,
  ];

  static properties = {
    category: { type: String },
    search: { state: true },
    page: { state: true },
    data: { state: true },
  };

  constructor() {
    super();
    this.category = "deny";
    this.search = "";
    this.page = 1;
    this.data = null;
    this._task = new TaskController(this);
  }

  willUpdate(changed) {
    if (!this.hasUpdated) {
      this.refresh();
      return;
    }
    if (changed.has("category")) {
      this.page = 1;
      this.refresh();
    }
  }

  refresh() {
    const params = new URLSearchParams({
      category: this.category || "deny",
      page: String(this.page),
      pageSize: "50",
    });
    if (this.search.trim()) params.set("q", this.search.trim());

    return this._task.run(
      (signal) => api(`/api/btn/rules?${params.toString()}`, { signal }),
      {
        defaultError: "加载 BTN 云端规则失败",
        onSuccess: (res) => {
          this.data = res;
        },
      }
    );
  }

  _doSearch() {
    this.page = 1;
    this.refresh();
  }

  _resetSearch() {
    this.search = "";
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
    const d = this.data || {};
    const counts = d.counts || {};
    const cat = d.category || this.category || "deny";
    const total = d.total || 0;
    const pageSize = d.pageSize || 50;
    const startIdx = (this.page - 1) * pageSize;

    const metaParts = [];
    if (this.data) {
      if (!d.enabled) {
        metaParts.push("BTN 未启用");
      } else {
        if (d.version) metaParts.push(`版本: ${d.version}`);
        if (d.last_update_at) metaParts.push(`更新: ${fmtTime(d.last_update_at)}`);
        metaParts.push(`当前匹配 ${total} 条`);
      }
    }

    return html`
      <div class="card">
        <div class="card-head">
          <h2>BTN 云端规则明细</h2>
          <span class="muted">${metaParts.join(" · ") || "-"}</span>
        </div>

        <div class="btn-subtabs">
          <div class="btn-subtab-group">
            ${CAT_LIST.map(
              (c) => html`
                <button
                  type="button"
                  class="btn-subtab ${cat === c.key ? "active" : ""}"
                  @click=${() => this.emit("navigate", { tab: "btn-rules", cat: c.key })}
                >
                  ${c.label} (${counts[c.key] ?? 0})
                </button>
              `
            )}
          </div>
          <div class="btn-group">
            <input
              type="search"
              class="search-input"
              .value=${this.search}
              placeholder="筛选 IP / CIDR / 规则名 / 注释..."
              @input=${this._onSearchInput}
              @keydown=${this._onSearchKeyDown}
            />
            <button type="button" class="btn sm" @click=${this._doSearch}>
              查询
            </button>
            <button
              type="button"
              class="btn secondary sm"
              @click=${this._resetSearch}
            >
              重置
            </button>
          </div>
        </div>

        ${this._task.error
          ? html`<div class="err-text err-banner">加载失败: ${this._task.error}</div>`
          : nothing}

        <div class="table-wrap flat rules-table">
          ${cat === "peer_identity"
            ? this._renderIdentityTable(d, startIdx)
            : this._renderIPTable(d, startIdx)}
        </div>

        <bxl-pager
          .page=${this.page}
          .total=${total}
          .pageSize=${pageSize}
          unit="条"
          @page-change=${this._onPageChange}
        ></bxl-pager>
      </div>
    `;
  }

  _renderIdentityTable(d, startIdx) {
    const items = d.rule_items || [];
    return html`
      <table>
        <thead>
          <tr>
            <th class="col-idx">#</th>
            <th class="col-type">类型</th>
            <th class="col-name">规则名称</th>
            <th class="col-method">匹配方式</th>
            <th>规则内容</th>
            <th>原始定义 / 说明</th>
          </tr>
        </thead>
        <tbody>
          ${this._task.loading && !this.data
            ? html`<tr><td colspan="6" class="empty-state">加载中...</td></tr>`
            : !d.enabled
              ? html`
                  <tr>
                    <td colspan="6" class="empty-state">
                      BTN 协同网络未启用，请先在设置中启用 BTN
                    </td>
                  </tr>
                `
              : items.length === 0
                ? html`
                    <tr>
                      <td colspan="6" class="empty-state">
                        ${this.search.trim()
                          ? "未找到匹配的云端身份规则"
                          : "当前暂无云端身份规则"}
                      </td>
                    </tr>
                  `
                : items.map((it, i) => {
                    const badge = IDENTITY_BADGES[it.category] || {
                      label: it.category || "-",
                      cls: "",
                    };
                    const hostIP =
                      it.category === "ip" ? singleHostIPFromCIDR(it.content) : "";
                    const extra =
                      it.comment || (it.raw && it.raw !== it.content ? it.raw : "");
                    return html`
                      <tr>
                        <td class="muted">${startIdx + i + 1}</td>
                        <td><span class="pill ${badge.cls}">${badge.label}</span></td>
                        <td><strong>${it.name || "-"}</strong></td>
                        <td><span class="pill">${it.method || "-"}</span></td>
                        <td>
                          ${hostIP
                            ? html`
                                <button
                                  type="button"
                                  class="ip-link"
                                  @click=${() =>
                                    this.emit("navigate", {
                                      tab: "ip-lookup",
                                      ip: hostIP,
                                    })}
                                >
                                  ${it.content}
                                </button>
                              `
                            : html`<code>${it.content || "-"}</code>`}
                        </td>
                        <td class="muted break-all">
                          ${extra ? html`<code>${extra}</code>` : "-"}
                        </td>
                      </tr>
                    `;
                  })}
        </tbody>
      </table>
    `;
  }

  _renderIPTable(d, startIdx) {
    const items = d.ip_items || [];
    return html`
      <table>
        <thead>
          <tr>
            <th class="col-idx">#</th>
            <th class="col-cidr">IP / CIDR</th>
            <th>规则说明 / 注释</th>
            <th class="col-action">操作</th>
          </tr>
        </thead>
        <tbody>
          ${this._task.loading && !this.data
            ? html`<tr><td colspan="4" class="empty-state">加载中...</td></tr>`
            : !d.enabled
              ? html`
                  <tr>
                    <td colspan="4" class="empty-state">
                      BTN 协同网络未启用，请先在设置中启用 BTN
                    </td>
                  </tr>
                `
              : items.length === 0
                ? html`
                    <tr>
                      <td colspan="4" class="empty-state">
                        ${this.search.trim()
                          ? "未找到匹配的 IP / CIDR 规则"
                          : "当前列表为空"}
                      </td>
                    </tr>
                  `
                : items.map((it, i) => {
                    const hostIP = singleHostIPFromCIDR(it.cidr);
                    const comment = (it.comment || "").trim();
                    return html`
                      <tr>
                        <td class="muted">${startIdx + i + 1}</td>
                        <td><code>${it.cidr}</code></td>
                        <td class="comment-cell">
                          ${comment || html`<span class="muted">-</span>`}
                        </td>
                        <td>
                          ${hostIP
                            ? html`
                                <button
                                  type="button"
                                  class="btn secondary sm"
                                  @click=${() =>
                                    this.emit("navigate", {
                                      tab: "ip-lookup",
                                      ip: hostIP,
                                    })}
                                >
                                  IP 档案
                                </button>
                              `
                            : html`<span class="muted">-</span>`}
                        </td>
                      </tr>
                    `;
                  })}
        </tbody>
      </table>
    `;
  }
}

customElements.define("bxl-btn-rules", BxlBtnRules);
