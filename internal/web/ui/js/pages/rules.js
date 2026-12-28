import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api } from "../api.js";
import { TaskController } from "../controllers.js";
import { fmtBytes, fmtDurationMs } from "../format.js";
import { baseStyles, controlStyles, layoutStyles } from "../styles.js";

export class BxlRules extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    css`
      .rule-list {
        display: flex;
        flex-wrap: wrap;
        gap: 6px;
      }

      .rule-chip {
        font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
        font-size: 12px;
        background: var(--surface-subtle);
        border: 1px solid var(--border);
        border-radius: 6px;
        padding: 3px 8px;
        color: var(--text);
      }

      .scripts-list {
        margin-bottom: 12px;
      }

      .sub-title {
        margin-bottom: 6px;
      }

      .details-gap {
        margin-top: 12px;
      }
    `,
  ];

  static properties = {
    data: { state: true },
  };

  constructor() {
    super();
    this.data = null;
    this._task = new TaskController(this);
  }

  willUpdate() {
    if (!this.hasUpdated) {
      this.refresh();
    }
  }

  refresh() {
    return this._task.run((signal) => api("/api/rules", { signal }), {
      defaultError: "加载规则总览失败",
      silentLoading: Boolean(this.data),
      onSuccess: (r) => {
        this.data = r;
      },
    });
  }

  _openBtnDenyRules() {
    this.emit("navigate", { tab: "btn-rules", cat: "deny" });
  }

  _openBtnIdentityRules() {
    this.emit("navigate", { tab: "btn-rules", cat: "peer_identity" });
  }

  render() {
    const r = this.data || {};
    const defPeer = r.default_peer_id_rules || [];
    const defClient = r.default_client_name_rules || [];
    const customPeer = r.custom_peer_id_rules || [];
    const customClient = r.custom_client_name_rules || [];
    const scripts = r.builtin_scripts || [];
    const pcb = r.pcb || {};
    const ar = r.auto_range_ban_config || {
      Enabled: !!r.auto_range_ban,
      IPv4Prefix: 30,
      IPv6Prefix: 48,
    };
    const av = r.anti_vampire || {};
    const md = r.multi_dialing || {};
    const idle = r.idle_connection || {};

    return html`
      ${this._task.error
        ? html`<div class="card err-text">加载失败: ${this._task.error}</div>`
        : nothing}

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
          <div class="kpi-value">${ar.Enabled ? "已开启" : "已关闭"}</div>
          <div class="kpi-sub">/${ar.IPv4Prefix || 30} · /${ar.IPv6Prefix || 48}</div>
        </div>
        <div class="kpi-card clickable" @click=${this._openBtnDenyRules}>
          <div class="kpi-label">BTN 拒绝 / 允许 IP</div>
          <div class="kpi-value">
            ${r.btn_deny_count || 0} / ${r.btn_allow_count || 0}
          </div>
          <div class="kpi-sub">查看明细 →</div>
        </div>
        <div class="kpi-card clickable" @click=${this._openBtnIdentityRules}>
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
              <span class="k">封禁时长 / 最小检测体积</span>
              <span class="v">
                ${fmtDurationMs(pcb.BanDurationMs, "默认")} · ${fmtBytes(pcb.MinimumSize)}
              </span>
            </div>
            <div>
              <span class="k">最大进度差 / 进度回退阈值</span>
              <span class="v">
                ${((pcb.MaximumDifference || 0) * 100).toFixed(1)}% /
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
              <span class="k">大种异常冷启动 / 快速断连测试</span>
              <span class="v">
                ${pcb.BlockAbnormalColdStart ? "开启" : "关闭"} /
                ${pcb.FastPcbTestPercentage > 0
                  ? `${(pcb.FastPcbTestPercentage * 100).toFixed(0)}%`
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
            <h3>反吸血 / 多拨 / 空闲连接防护</h3>
          </div>
          <div class="kv-list">
            <div>
              <span class="k">AntiVampire（迅雷预设）</span>
              <span class="v">
                ${av.Enabled
                  ? `已启用 (${av.XunleiPreset ? "迅雷预设开" : "预设关"} · ${fmtDurationMs(av.BanDurationMs, "默认")})`
                  : "已关闭"}
              </span>
            </div>
            <div>
              <span class="k">MultiDialingBlocker（多拨）</span>
              <span class="v">
                ${md.Enabled
                  ? `已启用 (v4/${md.SubnetMaskV4 || 24}≤${md.TolerateNumIPv4 || 2} · v6/${md.SubnetMaskV6 || 56}≤${md.TolerateNumIPv6 || 5} · ${fmtDurationMs(md.BanDurationMs, "默认")})`
                  : "已关闭"}
              </span>
            </div>
            <div>
              <span class="k">多拨持续追猎 (KeepHunting)</span>
              <span class="v">${md.KeepHunting ? "已启用" : "已关闭"}</span>
            </div>
            <div>
              <span class="k">IdleConnectionDosProtection</span>
              <span class="v">
                ${idle.Enabled
                  ? `已启用 (模式 ${idle.ProtectMode ?? 0} · >${Math.round((idle.MaxAllowedIdleTimeMs || 0) / 1000)}s · ≤${idle.IdleSpeedThreshold ?? 64}B/s · ${fmtDurationMs(idle.BanDurationMs, "默认")})`
                  : "已关闭"}
              </span>
            </div>
            <div>
              <span class="k">AutoRangeBan（连坐封禁）</span>
              <span class="v">
                ${ar.Enabled
                  ? `已启用 (/${ar.IPv4Prefix || 30} · /${ar.IPv6Prefix || 48} · ${fmtDurationMs(ar.BanDurationMs, "默认")})`
                  : "已关闭"}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-head">
          <h3>内置脚本 &amp; 外部/BTN 规则统计</h3>
          <button
            type="button"
            class="btn secondary sm"
            @click=${this._openBtnDenyRules}
          >
            查看 BTN 云端明细
          </button>
        </div>
        <div class="rule-list scripts-list">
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

      <div class="card">
        <div class="card-head">
          <h3>自定义黑名单规则</h3>
        </div>
        <div class="grid-2">
          <div>
            <div class="muted sub-title">自定义 PeerID 黑名单</div>
            <div class="rule-list">
              ${customPeer.length > 0
                ? customPeer.map((x) => html`<span class="rule-chip">${x}</span>`)
                : html`<span class="muted">无自定义规则</span>`}
            </div>
          </div>
          <div>
            <div class="muted sub-title">自定义 ClientName 黑名单</div>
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
        <details class="details-gap">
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
