import { html, nothing } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api } from "../api.js";
import { fmtBytes } from "../format.js";

export class BxlRules extends LightElement {
  static properties = {
    refreshTick: { type: Number },
    data: { state: true },
    error: { state: true },
  };

  constructor() {
    super();
    this.refreshTick = 0;
    this.data = null;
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
    try {
      const r = await api("/api/rules");
      if (seq !== this._reqSeq) return;
      this.data = r;
      this.error = "";
    } catch (err) {
      if (seq !== this._reqSeq) return;
      this.error = err.message || "加载规则总览失败";
    }
  }

  render() {
    const r = this.data || {};
    const defPeer = r.default_peer_id_rules || [];
    const defClient = r.default_client_name_rules || [];
    const customPeer = r.custom_peer_id_rules || [];
    const customClient = r.custom_client_name_rules || [];
    const scripts = r.builtin_scripts || [];
    const pcb = r.pcb || {};

    return html`
      ${this.error ? html`<div class="card err-text">加载失败: ${this.error}</div>` : nothing}

      <div class="kpi-grid">
        <div class="kpi-card">
          <div class="kpi-label">内置默认规则</div>
          <div class="kpi-value accent">${defPeer.length + defClient.length}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">自定义黑名单</div>
          <div class="kpi-value">${customPeer.length + customClient.length}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">内置脚本规则</div>
          <div class="kpi-value ok">${scripts.length}</div>
        </div>
        <div class="kpi-card">
          <div class="kpi-label">连坐封禁 (AutoRange)</div>
          <div class="kpi-value">${r.auto_range_ban ? "已开启" : "已关闭"}</div>
        </div>
        <div
          class="kpi-card clickable"
          @click=${() => this.emit("navigate", { tab: "btn-rules", cat: "deny" })}
        >
          <div class="kpi-label">BTN 拒绝 / 允许 IP</div>
          <div class="kpi-value">
            ${r.btn_deny_count || 0} / ${r.btn_allow_count || 0}
          </div>
          <div class="kpi-sub">查看明细 →</div>
        </div>
        <div
          class="kpi-card clickable"
          @click=${() =>
            this.emit("navigate", { tab: "btn-rules", cat: "peer_identity" })}
        >
          <div class="kpi-label">BTN 云端身份规则</div>
          <div class="kpi-value">${r.btn_peer_identity_count || 0}</div>
          <div class="kpi-sub">查看明细 →</div>
        </div>
      </div>

      <div class="grid-2">
        <div class="card">
          <div class="card-head">
            <h3>进度作弊检测 (PCB) 参数</h3>
            <span class=${pcb.Enabled ? "pill ok" : "pill"}>
              ${pcb.Enabled ? "已启用" : "已关闭"}
            </span>
          </div>
          <div class="kv-list">
            <div>
              <span class="k">最小检测体积</span>
              <span class="v">${fmtBytes(pcb.MinimumSize)}</span>
            </div>
            <div>
              <span class="k">最大进度差</span>
              <span class="v">${((pcb.MaximumDifference || 0) * 100).toFixed(1)}%</span>
            </div>
            <div>
              <span class="k">进度回退阈值</span>
              <span class="v">
                ${((pcb.RewindMaximumDifference || 0) * 100).toFixed(1)}%
              </span>
            </div>
            <div>
              <span class="k">超量下载拦截</span>
              <span class="v">
                ${pcb.BlockExcessiveClients
                  ? `开启 (${pcb.ExcessiveThreshold}x)`
                  : "关闭"}
              </span>
            </div>
            <div>
              <span class="k">IPv4 / IPv6 聚合前缀</span>
              <span class="v">
                /${pcb.IPv4PrefixLength || 32} · /${pcb.IPv6PrefixLength || 56}
              </span>
            </div>
            <div>
              <span class="k">等待窗口 / 持久化</span>
              <span class="v">
                ${Math.round((pcb.MaxWaitDurationMs || 0) / 1000)}s /
                ${Math.round((pcb.PersistDurationMs || 0) / 86400000)}d
              </span>
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-head">
            <h3>内置脚本 &amp; 外部/BTN 规则统计</h3>
            <button
              type="button"
              class="btn secondary sm"
              @click=${() => this.emit("navigate", { tab: "btn-rules", cat: "deny" })}
            >
              查看 BTN 云端明细
            </button>
          </div>
          <div class="rule-list" style="margin-bottom:12px;">
            ${scripts.length > 0
              ? scripts.map((s) => html`<span class="rule-chip">${s}</span>`)
              : html`<span class="muted">已关闭内置脚本规则</span>`}
          </div>
          <div class="kv-list">
            <div>
              <span class="k">外部 IP 列表 URL</span>
              <span class="v">${r.external_ban_list_url || "未配置"}</span>
            </div>
            <div>
              <span class="k">外部 IP 规则数</span>
              <span class="v">${r.external_rule_count || 0}</span>
            </div>
            <div>
              <span class="k">BTN 状态</span>
              <span class="v">${r.btn_enabled ? "已启用" : "未启用"}</span>
            </div>
            <div>
              <span class="k">BTN 宽容白名单 IP</span>
              <span class="v">${r.btn_permissive_count || 0}</span>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h3>自定义黑名单规则</h3>
        </div>
        <div class="grid-2">
          <div>
            <div class="muted" style="margin-bottom:6px;">自定义 PeerID 黑名单</div>
            <div class="rule-list">
              ${customPeer.length > 0
                ? customPeer.map((x) => html`<span class="rule-chip">${x}</span>`)
                : html`<span class="muted">无自定义规则</span>`}
            </div>
          </div>
          <div>
            <div class="muted" style="margin-bottom:6px;">自定义 ClientName 黑名单</div>
            <div class="rule-list">
              ${customClient.length > 0
                ? customClient.map((x) => html`<span class="rule-chip">${x}</span>`)
                : html`<span class="muted">无自定义规则</span>`}
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <details>
          <summary>展开查看内置默认 PeerID 规则（${defPeer.length} 条）</summary>
          <div class="rule-list">
            ${defPeer.map((x) => html`<span class="rule-chip">${x}</span>`)}
          </div>
        </details>
        <details style="margin-top:12px;">
          <summary>展开查看内置默认 ClientName 规则（${defClient.length} 条）</summary>
          <div class="rule-list">
            ${defClient.map((x) => html`<span class="rule-chip">${x}</span>`)}
          </div>
        </details>
      </div>
    `;
  }
}

customElements.define("bxl-rules", BxlRules);
