import { html, nothing } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api } from "../api.js";
import { fmtTime, singleHostIPFromCIDR } from "../format.js";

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

export class BxlBtnRules extends LightElement {
  static properties = {
    category: { type: String },
    refreshTick: { type: Number },
    search: { state: true },
    page: { state: true },
    data: { state: true },
    loading: { state: true },
    error: { state: true },
  };

  constructor() {
    super();
    this.category = "deny";
    this.refreshTick = 0;
    this.search = "";
    this.page = 1;
    this.data = null;
    this.loading = false;
    this.error = "";
    this._reqSeq = 0;
  }

  updated(changed) {
    if (changed.has("category")) {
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
    const params = new URLSearchParams({
      category: this.category || "deny",
      page: String(this.page),
      pageSize: "50",
    });
    if (this.search.trim()) params.set("q", this.search.trim());
    try {
      const res = await api(`/api/btn/rules?${params.toString()}`);
      if (seq !== this._reqSeq) return;
      this.data = res;
      this.loading = false;
      this.error = "";
    } catch (err) {
      if (seq !== this._reqSeq) return;
      this.loading = false;
      this.error = err.message || "加载 BTN 云端规则失败";
    }
  }

  _doSearch() {
    this.page = 1;
    this.load();
  }

  _resetSearch() {
    this.search = "";
    this.page = 1;
    this.load();
  }

  render() {
    const d = this.data || {};
    const counts = d.counts || {};
    const cat = d.category || this.category || "deny";
    const total = d.total || 0;
    const pageSize = d.pageSize || 50;
    const totalPages = Math.max(1, Math.ceil(total / pageSize));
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
              style="width:240px;"
              .value=${this.search}
              placeholder="筛选 IP / CIDR / 规则名 / 注释..."
              @input=${(e) => {
                this.search = e.target.value;
              }}
              @keydown=${(e) => {
                if (e.key === "Enter") this._doSearch();
              }}
            />
            <button type="button" class="btn sm" @click=${() => this._doSearch()}>
              查询
            </button>
            <button
              type="button"
              class="btn secondary sm"
              @click=${() => this._resetSearch()}
            >
              重置
            </button>
          </div>
        </div>

        ${this.error ? html`<div class="err-text" style="margin-top:10px;">加载失败: ${this.error}</div>` : nothing}

        <div class="table-wrap" style="box-shadow:none; margin-top:12px;">
          ${cat === "peer_identity"
            ? this._renderIdentityTable(d, startIdx)
            : this._renderIPTable(d, startIdx)}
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
            第 ${this.page} / ${totalPages} 页 (共 ${total} 条)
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
      </div>
    `;
  }

  _renderIdentityTable(d, startIdx) {
    const items = d.rule_items || [];
    return html`
      <table>
        <thead>
          <tr>
            <th style="width:60px;">#</th>
            <th style="width:110px;">类型</th>
            <th style="width:180px;">规则名称</th>
            <th style="width:120px;">匹配方式</th>
            <th>规则内容</th>
            <th>原始定义 / 说明</th>
          </tr>
        </thead>
        <tbody>
          ${this.loading && !this.data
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
                        <td class="muted" style="word-break:break-all;">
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
            <th style="width:60px;">#</th>
            <th style="width:240px;">IP / CIDR</th>
            <th>规则说明 / 注释</th>
            <th style="width:96px;">操作</th>
          </tr>
        </thead>
        <tbody>
          ${this.loading && !this.data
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
                        <td style="white-space:pre-wrap; word-break:break-word;">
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
