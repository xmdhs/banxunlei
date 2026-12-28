import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api, setToken } from "../api.js";
import { TaskController } from "../controllers.js";
import { baseStyles, controlStyles, layoutStyles } from "../styles.js";

const FIELD_DEFAULTS = {
  ScanIntervalSeconds: 10,
  BanDurationHours: 12,
  BanHistoryRetentionDays: 90,
  AutoRangeIPv4Prefix: 30,
  AutoRangeIPv6Prefix: 48,
  AutoRangeBanHours: 168,
  AntiVampireBanHours: 4,
  MultiDialMaskV4: 24,
  MultiDialMaskV6: 56,
  MultiDialTolerateV4: 2,
  MultiDialTolerateV6: 5,
  MultiDialBanHours: 360,
  IdleMaxSeconds: 300,
  IdleSpeedThreshold: 64,
  IdleBanMinutes: 15,
  PCBBanHours: 720,
  PCBMinSize: 50000000,
  PCBMaxDiff: 0.1,
  PCBRewind: 0.07,
  PCBExcessTh: 1.5,
  PCBFastTestPct: 0.1,
  BTNConfigURL: "https://sparkle.pbh-btn.com/ping/config",
};

const BOOL_DEFAULTS = {
  UseJavaDefaults: true,
  EnableBuiltinRules: true,
  AutoRangeEnabled: true,
  AntiVampireEnabled: true,
  AntiVampireXunlei: true,
  MultiDialEnabled: true,
  MultiDialKeepHunting: false,
  IdleEnabled: false,
  IdleResetOnChange: true,
  PCBEnabled: true,
  PCBExcessive: true,
  PCBAbnormalColdStart: true,
  BTNEnabled: false,
  BTNSubmit: false,
  BTNForceIPv4: false,
};

function splitLines(v) {
  return String(v || "")
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function msToHours(ms, fallback) {
  const n = Number(ms);
  return n > 0 ? Math.round((n / 3600000) * 100) / 100 : fallback;
}

function msToMinutes(ms, fallback) {
  const n = Number(ms);
  return n > 0 ? Math.round((n / 60000) * 100) / 100 : fallback;
}

function msToSeconds(ms, fallback) {
  const n = Number(ms);
  return n > 0 ? Math.round(n / 1000) : fallback;
}

function toFormNum(val, def) {
  if (val === undefined || val === null || val === "") return "";
  const n = Number(val);
  if (!Number.isFinite(n) || n === def) return "";
  return String(n);
}

function toFormStr(val, def) {
  const s = String(val ?? "").trim();
  return !s || s === def ? "" : s;
}

function resolveNum(raw, def) {
  const s = String(raw ?? "").trim();
  if (s === "") return def;
  const n = Number(s);
  return Number.isFinite(n) ? n : def;
}

function resolvePosNum(raw, def) {
  const n = resolveNum(raw, def);
  return n > 0 ? n : def;
}

function resolveNonNegNum(raw, def) {
  const n = resolveNum(raw, def);
  return n >= 0 ? n : def;
}

function resolveStr(raw, def) {
  const s = String(raw ?? "").trim();
  return s === "" ? def : s;
}

export class BxlConfig extends BxlElement {
  static styles = [
    baseStyles,
    layoutStyles,
    controlStyles,
    css`
      .hint {
        margin-top: 0;
      }

      .form-section {
        border: 1px solid var(--border);
        border-radius: 8px;
        padding: 14px 16px;
        margin-bottom: 14px;
        background: var(--surface-subtle);
      }

      .form-section h3 {
        margin: 0 0 12px;
        font-size: 14px;
        color: var(--text);
      }

      .check-row {
        margin-bottom: 12px;
      }

      .form-grid {
        display: grid;
        grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
        gap: 12px 16px;
      }

      .dual-inputs {
        display: flex;
        gap: 8px;
      }

      .dual-inputs input {
        flex: 1;
        min-width: 0;
      }

      .json-editor {
        width: 100%;
        min-height: 460px;
        font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
        font-size: 12px;
        background: var(--surface-subtle);
      }

      .status-msg {
        margin-top: 10px;
      }

      .toggle-item {
        padding: 4px 8px;
        border-radius: 6px;
        border: 1px solid transparent;
        transition: background 0.15s, border-color 0.15s, color 0.15s;
      }

      .toggle-item.is-default {
        color: var(--muted);
      }

      .toggle-item.is-default:hover {
        color: var(--text-secondary);
        background: var(--surface);
      }

      .toggle-item.modified {
        color: var(--text);
        font-weight: 500;
        background: var(--accent-soft);
        border-color: #bfdbfe;
      }

      .mod-tag {
        font-size: 11px;
        font-weight: 600;
        color: var(--accent);
        background: var(--surface);
        border: 1px solid #bfdbfe;
        border-radius: 999px;
        padding: 0 6px;
        line-height: 1.5;
      }

      .select-default {
        color: var(--muted);
      }

      .select-modified {
        border-color: #93c5fd;
        background: var(--accent-soft);
      }
    `,
  ];

  static properties = {
    mode: { state: true }, // "form" | "json"
    cfgObject: { state: true },
    form: { state: true },
    jsonText: { state: true },
    msg: { state: true },
    msgCls: { state: true },
    saving: { state: true },
  };

  constructor() {
    super();
    this.mode = "form";
    this.cfgObject = null;
    this.form = this._emptyForm();
    this.jsonText = "";
    this.msg = "";
    this.msgCls = "muted";
    this.saving = false;
    this._task = new TaskController(this);
  }

  willUpdate() {
    if (!this.hasUpdated) {
      this.refresh();
    }
  }

  _emptyForm() {
    return {
      Root: "",
      UserName: "",
      PassWord: "",
      ScanIntervalSeconds: "",
      BanDurationHours: "",
      BanHistoryRetentionDays: "",
      ExternalBanListURL: "",
      WebUIToken: "",
      UseJavaDefaults: BOOL_DEFAULTS.UseJavaDefaults,
      EnableBuiltinRules: BOOL_DEFAULTS.EnableBuiltinRules,
      AutoRangeEnabled: BOOL_DEFAULTS.AutoRangeEnabled,
      AutoRangeIPv4Prefix: "",
      AutoRangeIPv6Prefix: "",
      AutoRangeBanHours: "",
      AntiVampireEnabled: BOOL_DEFAULTS.AntiVampireEnabled,
      AntiVampireXunlei: BOOL_DEFAULTS.AntiVampireXunlei,
      AntiVampireBanHours: "",
      MultiDialEnabled: BOOL_DEFAULTS.MultiDialEnabled,
      MultiDialMaskV4: "",
      MultiDialMaskV6: "",
      MultiDialTolerateV4: "",
      MultiDialTolerateV6: "",
      MultiDialKeepHunting: BOOL_DEFAULTS.MultiDialKeepHunting,
      MultiDialBanHours: "",
      IdleEnabled: BOOL_DEFAULTS.IdleEnabled,
      IdleProtectMode: 0,
      IdleMaxSeconds: "",
      IdleSpeedThreshold: "",
      IdleResetOnChange: BOOL_DEFAULTS.IdleResetOnChange,
      IdleBanMinutes: "",
      PCBEnabled: BOOL_DEFAULTS.PCBEnabled,
      PCBExcessive: BOOL_DEFAULTS.PCBExcessive,
      PCBAbnormalColdStart: BOOL_DEFAULTS.PCBAbnormalColdStart,
      PCBFastTestPct: "",
      PCBBanHours: "",
      PCBMinSize: "",
      PCBMaxDiff: "",
      PCBRewind: "",
      PCBExcessTh: "",
      PeerIDBlacklist: "",
      ClientNameBlacklist: "",
      BTNEnabled: BOOL_DEFAULTS.BTNEnabled,
      BTNSubmit: BOOL_DEFAULTS.BTNSubmit,
      BTNForceIPv4: BOOL_DEFAULTS.BTNForceIPv4,
      BTNConfigURL: "",
      BTNAppID: "",
      BTNAppSecret: "",
    };
  }

  _cfgToForm(cfg) {
    const D = FIELD_DEFAULTS;
    const rules = cfg.Rules || {};
    const ar =
      typeof rules.AutoRangeBan === "boolean"
        ? { Enabled: rules.AutoRangeBan }
        : rules.AutoRangeBan || {};
    const av = rules.AntiVampire || {};
    const md = rules.MultiDialing || {};
    const idle = rules.IdleConnection || {};
    const pcb = rules.PCB || {};
    const btn = cfg.BTN || {};
    return {
      Root: cfg.Root || "",
      UserName: cfg.UserName || "",
      PassWord: cfg.PassWord || "",
      ScanIntervalSeconds: toFormNum(cfg.ScanIntervalSeconds, D.ScanIntervalSeconds),
      BanDurationHours: toFormNum(cfg.BanDurationHours, D.BanDurationHours),
      BanHistoryRetentionDays: toFormNum(
        cfg.BanHistoryRetentionDays,
        D.BanHistoryRetentionDays
      ),
      ExternalBanListURL: cfg.ExternalBanListURL || "",
      WebUIToken: (cfg.WebUI && cfg.WebUI.Token) || "",
      UseJavaDefaults: !!rules.UseJavaDefaults,
      EnableBuiltinRules: !!rules.EnableBuiltinRules,
      AutoRangeEnabled: ar.Enabled !== undefined ? !!ar.Enabled : true,
      AutoRangeIPv4Prefix: toFormNum(ar.IPv4Prefix, D.AutoRangeIPv4Prefix),
      AutoRangeIPv6Prefix: toFormNum(ar.IPv6Prefix, D.AutoRangeIPv6Prefix),
      AutoRangeBanHours: toFormNum(
        msToHours(ar.BanDurationMs, D.AutoRangeBanHours),
        D.AutoRangeBanHours
      ),
      AntiVampireEnabled: av.Enabled !== undefined ? !!av.Enabled : true,
      AntiVampireXunlei:
        av.XunleiPreset !== undefined ? !!av.XunleiPreset : true,
      AntiVampireBanHours: toFormNum(
        msToHours(av.BanDurationMs, D.AntiVampireBanHours),
        D.AntiVampireBanHours
      ),
      MultiDialEnabled: md.Enabled !== undefined ? !!md.Enabled : true,
      MultiDialMaskV4: toFormNum(md.SubnetMaskV4, D.MultiDialMaskV4),
      MultiDialMaskV6: toFormNum(md.SubnetMaskV6, D.MultiDialMaskV6),
      MultiDialTolerateV4: toFormNum(md.TolerateNumIPv4, D.MultiDialTolerateV4),
      MultiDialTolerateV6: toFormNum(md.TolerateNumIPv6, D.MultiDialTolerateV6),
      MultiDialKeepHunting: !!md.KeepHunting,
      MultiDialBanHours: toFormNum(
        msToHours(md.BanDurationMs, D.MultiDialBanHours),
        D.MultiDialBanHours
      ),
      IdleEnabled: !!idle.Enabled,
      IdleProtectMode: idle.ProtectMode ?? 0,
      IdleMaxSeconds: toFormNum(
        msToSeconds(idle.MaxAllowedIdleTimeMs, D.IdleMaxSeconds),
        D.IdleMaxSeconds
      ),
      IdleSpeedThreshold: toFormNum(
        idle.IdleSpeedThreshold,
        D.IdleSpeedThreshold
      ),
      IdleResetOnChange:
        idle.ResetOnStatusChange !== undefined ? !!idle.ResetOnStatusChange : true,
      IdleBanMinutes: toFormNum(
        msToMinutes(idle.BanDurationMs, D.IdleBanMinutes),
        D.IdleBanMinutes
      ),
      PCBEnabled: !!pcb.Enabled,
      PCBExcessive: !!pcb.BlockExcessiveClients,
      PCBAbnormalColdStart:
        pcb.BlockAbnormalColdStart !== undefined
          ? !!pcb.BlockAbnormalColdStart
          : true,
      PCBFastTestPct: toFormNum(pcb.FastPcbTestPercentage, D.PCBFastTestPct),
      PCBBanHours: toFormNum(
        msToHours(pcb.BanDurationMs, D.PCBBanHours),
        D.PCBBanHours
      ),
      PCBMinSize: toFormNum(pcb.MinimumSize, D.PCBMinSize),
      PCBMaxDiff: toFormNum(pcb.MaximumDifference, D.PCBMaxDiff),
      PCBRewind: toFormNum(pcb.RewindMaximumDifference, D.PCBRewind),
      PCBExcessTh: toFormNum(pcb.ExcessiveThreshold, D.PCBExcessTh),
      PeerIDBlacklist: (rules.PeerIDBlacklist || []).join("\n"),
      ClientNameBlacklist: (rules.ClientNameBlacklist || []).join("\n"),
      BTNEnabled: !!btn.Enabled,
      BTNSubmit: !!btn.Submit,
      BTNForceIPv4: !!btn.ForceIPv4,
      BTNConfigURL: toFormStr(btn.ConfigURL, D.BTNConfigURL),
      BTNAppID: btn.AppID || "",
      BTNAppSecret: btn.AppSecret || "",
    };
  }

  _formToCfg() {
    const D = FIELD_DEFAULTS;
    const f = this.form;
    const base = JSON.parse(JSON.stringify(this.cfgObject || {}));
    base.Root = String(f.Root || "").trim();
    base.UserName = f.UserName || "";
    base.PassWord = f.PassWord || "";
    base.ScanIntervalSeconds = resolvePosNum(
      f.ScanIntervalSeconds,
      D.ScanIntervalSeconds
    );
    base.BanDurationHours = resolvePosNum(
      f.BanDurationHours,
      D.BanDurationHours
    );
    base.BanHistoryRetentionDays = resolveNonNegNum(
      f.BanHistoryRetentionDays,
      D.BanHistoryRetentionDays
    );
    base.ExternalBanListURL = String(f.ExternalBanListURL || "").trim();

    base.WebUI = Object.assign({}, base.WebUI || {}, {
      Token: String(f.WebUIToken || "").trim(),
    });

    const prevAR =
      base.Rules && typeof base.Rules.AutoRangeBan === "object"
        ? base.Rules.AutoRangeBan
        : {};
    const prevAV = (base.Rules && base.Rules.AntiVampire) || {};
    const prevMD = (base.Rules && base.Rules.MultiDialing) || {};
    const prevIdle = (base.Rules && base.Rules.IdleConnection) || {};
    const prevPCB = (base.Rules && base.Rules.PCB) || {};

    base.Rules = Object.assign({}, base.Rules || {}, {
      UseJavaDefaults: !!f.UseJavaDefaults,
      EnableBuiltinRules: !!f.EnableBuiltinRules,
      AutoRangeBan: Object.assign({}, prevAR, {
        Enabled: !!f.AutoRangeEnabled,
        IPv4Prefix: resolvePosNum(f.AutoRangeIPv4Prefix, D.AutoRangeIPv4Prefix),
        IPv6Prefix: resolvePosNum(f.AutoRangeIPv6Prefix, D.AutoRangeIPv6Prefix),
        BanDurationMs: Math.round(
          resolvePosNum(f.AutoRangeBanHours, D.AutoRangeBanHours) * 3600000
        ),
      }),
      AntiVampire: Object.assign({}, prevAV, {
        Enabled: !!f.AntiVampireEnabled,
        XunleiPreset: !!f.AntiVampireXunlei,
        BanDurationMs: Math.round(
          resolvePosNum(f.AntiVampireBanHours, D.AntiVampireBanHours) * 3600000
        ),
      }),
      MultiDialing: Object.assign({}, prevMD, {
        Enabled: !!f.MultiDialEnabled,
        SubnetMaskV4: resolvePosNum(f.MultiDialMaskV4, D.MultiDialMaskV4),
        SubnetMaskV6: resolvePosNum(f.MultiDialMaskV6, D.MultiDialMaskV6),
        TolerateNumIPv4: resolvePosNum(
          f.MultiDialTolerateV4,
          D.MultiDialTolerateV4
        ),
        TolerateNumIPv6: resolvePosNum(
          f.MultiDialTolerateV6,
          D.MultiDialTolerateV6
        ),
        KeepHunting: !!f.MultiDialKeepHunting,
        BanDurationMs: Math.round(
          resolvePosNum(f.MultiDialBanHours, D.MultiDialBanHours) * 3600000
        ),
      }),
      IdleConnection: Object.assign({}, prevIdle, {
        Enabled: !!f.IdleEnabled,
        ProtectMode: Number(f.IdleProtectMode) || 0,
        MaxAllowedIdleTimeMs: Math.round(
          resolvePosNum(f.IdleMaxSeconds, D.IdleMaxSeconds) * 1000
        ),
        IdleSpeedThreshold: resolveNonNegNum(
          f.IdleSpeedThreshold,
          D.IdleSpeedThreshold
        ),
        ResetOnStatusChange: !!f.IdleResetOnChange,
        BanDurationMs: Math.round(
          resolvePosNum(f.IdleBanMinutes, D.IdleBanMinutes) * 60000
        ),
      }),
      PeerIDBlacklist: splitLines(f.PeerIDBlacklist),
      ClientNameBlacklist: splitLines(f.ClientNameBlacklist),
      PCB: Object.assign({}, prevPCB, {
        Enabled: !!f.PCBEnabled,
        BlockExcessiveClients: !!f.PCBExcessive,
        BlockAbnormalColdStart: !!f.PCBAbnormalColdStart,
        FastPcbTestPercentage: resolveNonNegNum(
          f.PCBFastTestPct,
          D.PCBFastTestPct
        ),
        BanDurationMs: Math.round(
          resolvePosNum(f.PCBBanHours, D.PCBBanHours) * 3600000
        ),
        MinimumSize: resolvePosNum(f.PCBMinSize, D.PCBMinSize),
        MaximumDifference: resolvePosNum(f.PCBMaxDiff, D.PCBMaxDiff),
        RewindMaximumDifference: resolveNum(f.PCBRewind, D.PCBRewind),
        ExcessiveThreshold: resolvePosNum(f.PCBExcessTh, D.PCBExcessTh),
      }),
    });

    base.BTN = Object.assign({}, base.BTN || {}, {
      Enabled: !!f.BTNEnabled,
      Submit: !!f.BTNSubmit,
      ForceIPv4: !!f.BTNForceIPv4,
      ConfigURL: resolveStr(f.BTNConfigURL, D.BTNConfigURL),
      AppID: String(f.BTNAppID || "").trim(),
      AppSecret: String(f.BTNAppSecret || "").trim(),
    });
    delete base.BTN.SubmitSwarm;
    delete base.BTN.SubmitPrivate;

    return base;
  }

  _setField(key, val) {
    this.form = Object.assign({}, this.form, { [key]: val });
  }

  _normalizeDefault(key) {
    if (!(key in FIELD_DEFAULTS)) return;
    const def = FIELD_DEFAULTS[key];
    const cur = this.form[key];
    const normalized =
      typeof def === "number" ? toFormNum(cur, def) : toFormStr(cur, def);
    if (normalized !== cur) {
      this._setField(key, normalized);
    }
  }

  _renderCheckbox(key, label) {
    const checked = !!this.form[key];
    const def = BOOL_DEFAULTS[key];
    const modified = def !== undefined && checked !== def;
    const defText = def ? "开启" : "关闭";
    return html`
      <label
        class="checkbox toggle-item ${modified ? "modified" : "is-default"}"
        title=${modified
          ? `已偏离默认值（默认：${defText}）`
          : `当前为默认值（默认：${defText}）`}
      >
        <input
          type="checkbox"
          .checked=${checked}
          @change=${(e) => this._setField(key, e.target.checked)}
        />
        <span>${label}</span>
        ${modified ? html`<span class="mod-tag">非默认</span>` : nothing}
      </label>
    `;
  }

  refresh() {
    return this._task.run((signal) => api("/api/config", { signal }), {
      defaultError: "加载失败",
      onSuccess: (cfg) => {
        this.cfgObject = cfg;
        this.form = this._cfgToForm(cfg);
        this.jsonText = JSON.stringify(cfg, null, 4);
        this.msg = "已加载当前配置";
        this.msgCls = "muted";
      },
      onError: (err) => {
        this.msg = "加载失败: " + (err?.message || "未知错误");
        this.msgCls = "err-text";
      },
    });
  }

  _setMode(mode) {
    if (mode === this.mode) return;
    if (mode === "json") {
      try {
        this.cfgObject = this._formToCfg();
        this.jsonText = JSON.stringify(this.cfgObject, null, 4);
      } catch {}
    } else {
      try {
        const parsed = JSON.parse(this.jsonText);
        this.cfgObject = parsed;
        this.form = this._cfgToForm(parsed);
      } catch (err) {
        alert("当前 JSON 格式无效，无法切回表单模式: " + err.message);
        return;
      }
    }
    this.mode = mode;
  }

  _onJsonInput(e) {
    this.jsonText = e.target.value;
  }

  async _save() {
    if (this.saving) return;
    let payloadObj;
    try {
      if (this.mode === "form") {
        payloadObj = this._formToCfg();
        this.jsonText = JSON.stringify(payloadObj, null, 4);
      } else {
        payloadObj = JSON.parse(this.jsonText);
      }
    } catch (err) {
      this.msg = "JSON 格式错误: " + err.message;
      this.msgCls = "err-text";
      return;
    }

    this.saving = true;
    try {
      await api("/api/config", {
        method: "PUT",
        body: JSON.stringify(payloadObj),
      });
      this.cfgObject = payloadObj;
      this.form = this._cfgToForm(payloadObj);
      if (payloadObj.WebUI && payloadObj.WebUI.Token) {
        setToken(payloadObj.WebUI.Token);
      }
      this.msg = "配置已保存并热重载成功";
      this.msgCls = "ok-text";
      this.emit("data-mutated");
    } catch (err) {
      this.msg = "保存失败: " + err.message;
      this.msgCls = "err-text";
    } finally {
      this.saving = false;
    }
  }

  render() {
    const D = FIELD_DEFAULTS;
    const f = this.form;
    return html`
      <div class="card">
        <div class="card-head">
          <h2>配置管理（保存后自动热重载规则与 BTN 客户端）</h2>
          <div class="btn-group">
            <button
              type="button"
              class=${this.mode === "form" ? "btn sm" : "btn secondary sm"}
              @click=${() => this._setMode("form")}
            >
              表单编辑
            </button>
            <button
              type="button"
              class=${this.mode === "json" ? "btn sm" : "btn secondary sm"}
              @click=${() => this._setMode("json")}
            >
              高级 JSON
            </button>
            <button
              type="button"
              class="btn secondary sm"
              @click=${this.refresh}
            >
              重新加载
            </button>
            <button
              type="button"
              class="btn sm"
              ?disabled=${this.saving}
              @click=${this._save}
            >
              ${this.saving ? "保存中..." : "保存并应用"}
            </button>
          </div>
        </div>
        <p class="muted hint">
          DataDir、WebUI.Enabled、WebUI.Listen 和 WebUI.BasePath
          需直接修改配置文件并重启。WebUI.Token 不能为空；留空的数值/地址项与浅色开关表示当前使用默认值，偏离默认值的开关会高亮显示。
        </p>

        ${this.mode === "form"
          ? html`
              <div class="form-section">
                <h3>qBittorrent 连接与扫描</h3>
                <div class="form-grid">
                  <div class="field">
                    <label>qBittorrent 地址 (Root)</label>
                    <input
                      type="text"
                      .value=${f.Root}
                      @input=${(e) => this._setField("Root", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>用户名 (UserName)</label>
                    <input
                      type="text"
                      .value=${f.UserName}
                      @input=${(e) => this._setField("UserName", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>密码 (PassWord)</label>
                    <input
                      type="password"
                      .value=${f.PassWord}
                      @input=${(e) => this._setField("PassWord", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>扫描间隔（秒）</label>
                    <input
                      type="number"
                      min="2"
                      placeholder="默认 ${D.ScanIntervalSeconds}"
                      .value=${f.ScanIntervalSeconds}
                      @input=${(e) =>
                        this._setField("ScanIntervalSeconds", e.target.value)}
                      @blur=${() => this._normalizeDefault("ScanIntervalSeconds")}
                    />
                  </div>
                  <div class="field">
                    <label>默认封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      placeholder="默认 ${D.BanDurationHours}"
                      .value=${f.BanDurationHours}
                      @input=${(e) => this._setField("BanDurationHours", e.target.value)}
                      @blur=${() => this._normalizeDefault("BanDurationHours")}
                    />
                  </div>
                  <div class="field">
                    <label>历史保留天数 (0=永久)</label>
                    <input
                      type="number"
                      min="0"
                      placeholder="默认 ${D.BanHistoryRetentionDays}"
                      .value=${f.BanHistoryRetentionDays}
                      @input=${(e) =>
                        this._setField("BanHistoryRetentionDays", e.target.value)}
                      @blur=${() => this._normalizeDefault("BanHistoryRetentionDays")}
                    />
                  </div>
                  <div class="field">
                    <label>外部 IP 黑名单 URL（可选）</label>
                    <input
                      type="text"
                      placeholder="留空则禁用"
                      .value=${f.ExternalBanListURL}
                      @input=${(e) =>
                        this._setField("ExternalBanListURL", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>WebUI 访问 Token</label>
                    <input
                      type="text"
                      .value=${f.WebUIToken}
                      @input=${(e) => this._setField("WebUIToken", e.target.value)}
                    />
                  </div>
                </div>
              </div>

              <div class="form-section">
                <h3>反吸血规则与 PCB 进度作弊检测</h3>
                <div class="btn-group check-row">
                  ${this._renderCheckbox("UseJavaDefaults", "启用 Java 默认规则库")}
                  ${this._renderCheckbox("EnableBuiltinRules", "启用内置脚本规则")}
                  ${this._renderCheckbox("AntiVampireEnabled", "启用 AntiVampire 反吸血")}
                  ${this._renderCheckbox("AntiVampireXunlei", "迅雷预设（0019/0020 仅做种封禁）")}
                  ${this._renderCheckbox("PCBEnabled", "启用 PCB 进度作弊检测")}
                  ${this._renderCheckbox("PCBExcessive", "拦截超量下载客户端")}
                  ${this._renderCheckbox("PCBAbnormalColdStart", "拦截大种异常冷启动")}
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label>AntiVampire 封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      placeholder="默认 ${D.AntiVampireBanHours}"
                      .value=${f.AntiVampireBanHours}
                      @input=${(e) =>
                        this._setField("AntiVampireBanHours", e.target.value)}
                      @blur=${() => this._normalizeDefault("AntiVampireBanHours")}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      placeholder="默认 ${D.PCBBanHours}"
                      .value=${f.PCBBanHours}
                      @input=${(e) => this._setField("PCBBanHours", e.target.value)}
                      @blur=${() => this._normalizeDefault("PCBBanHours")}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 最小种子体积（字节）</label>
                    <input
                      type="number"
                      min="0"
                      placeholder="默认 ${D.PCBMinSize}"
                      .value=${f.PCBMinSize}
                      @input=${(e) => this._setField("PCBMinSize", e.target.value)}
                      @blur=${() => this._normalizeDefault("PCBMinSize")}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 最大进度差</label>
                    <input
                      type="number"
                      step="0.01"
                      placeholder="默认 ${D.PCBMaxDiff}"
                      .value=${f.PCBMaxDiff}
                      @input=${(e) => this._setField("PCBMaxDiff", e.target.value)}
                      @blur=${() => this._normalizeDefault("PCBMaxDiff")}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 进度回退阈值</label>
                    <input
                      type="number"
                      step="0.01"
                      placeholder="默认 ${D.PCBRewind}"
                      .value=${f.PCBRewind}
                      @input=${(e) => this._setField("PCBRewind", e.target.value)}
                      @blur=${() => this._normalizeDefault("PCBRewind")}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 超量阈值倍数</label>
                    <input
                      type="number"
                      step="0.1"
                      placeholder="默认 ${D.PCBExcessTh}"
                      .value=${f.PCBExcessTh}
                      @input=${(e) => this._setField("PCBExcessTh", e.target.value)}
                      @blur=${() => this._normalizeDefault("PCBExcessTh")}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 快速测试断连比例 (0=关闭)</label>
                    <input
                      type="number"
                      step="0.05"
                      min="0"
                      placeholder="默认 ${D.PCBFastTestPct}"
                      .value=${f.PCBFastTestPct}
                      @input=${(e) => this._setField("PCBFastTestPct", e.target.value)}
                      @blur=${() => this._normalizeDefault("PCBFastTestPct")}
                    />
                  </div>
                  <div class="field">
                    <label>自定义 PeerID 黑名单（每行一条，支持 METHOD:内容 或 JSON）</label>
                    <textarea
                      placeholder="例如 STARTS_WITH:-XL"
                      .value=${f.PeerIDBlacklist}
                      @input=${(e) =>
                        this._setField("PeerIDBlacklist", e.target.value)}
                    ></textarea>
                  </div>
                  <div class="field">
                    <label>自定义 ClientName 黑名单（每行一条，支持 METHOD:内容 或 JSON）</label>
                    <textarea
                      placeholder="例如 CONTAINS:XunLei"
                      .value=${f.ClientNameBlacklist}
                      @input=${(e) =>
                        this._setField("ClientNameBlacklist", e.target.value)}
                    ></textarea>
                  </div>
                </div>
              </div>

              <div class="form-section">
                <h3>连坐封禁 / 多拨封禁 / 空闲连接防护</h3>
                <div class="btn-group check-row">
                  ${this._renderCheckbox("AutoRangeEnabled", "启用连坐封禁 (AutoRangeBan)")}
                  ${this._renderCheckbox("MultiDialEnabled", "启用多拨封禁 (MultiDialingBlocker)")}
                  ${this._renderCheckbox("MultiDialKeepHunting", "多拨持续追猎 (KeepHunting)")}
                  ${this._renderCheckbox("IdleEnabled", "启用空闲连接 DoS 防护")}
                  ${this._renderCheckbox("IdleResetOnChange", "进度变化时重置空闲计时")}
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label>连坐 IPv4 / IPv6 前缀</label>
                    <div class="dual-inputs">
                      <input
                        type="number"
                        min="1"
                        max="32"
                        placeholder="默认 ${D.AutoRangeIPv4Prefix}"
                        .value=${f.AutoRangeIPv4Prefix}
                        @input=${(e) =>
                          this._setField("AutoRangeIPv4Prefix", e.target.value)}
                        @blur=${() => this._normalizeDefault("AutoRangeIPv4Prefix")}
                      />
                      <input
                        type="number"
                        min="1"
                        max="128"
                        placeholder="默认 ${D.AutoRangeIPv6Prefix}"
                        .value=${f.AutoRangeIPv6Prefix}
                        @input=${(e) =>
                          this._setField("AutoRangeIPv6Prefix", e.target.value)}
                        @blur=${() => this._normalizeDefault("AutoRangeIPv6Prefix")}
                      />
                    </div>
                  </div>
                  <div class="field">
                    <label>连坐封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      placeholder="默认 ${D.AutoRangeBanHours}"
                      .value=${f.AutoRangeBanHours}
                      @input=${(e) =>
                        this._setField("AutoRangeBanHours", e.target.value)}
                      @blur=${() => this._normalizeDefault("AutoRangeBanHours")}
                    />
                  </div>
                  <div class="field">
                    <label>多拨 IPv4 / IPv6 子网掩码</label>
                    <div class="dual-inputs">
                      <input
                        type="number"
                        min="1"
                        max="32"
                        placeholder="默认 ${D.MultiDialMaskV4}"
                        .value=${f.MultiDialMaskV4}
                        @input=${(e) =>
                          this._setField("MultiDialMaskV4", e.target.value)}
                        @blur=${() => this._normalizeDefault("MultiDialMaskV4")}
                      />
                      <input
                        type="number"
                        min="1"
                        max="128"
                        placeholder="默认 ${D.MultiDialMaskV6}"
                        .value=${f.MultiDialMaskV6}
                        @input=${(e) =>
                          this._setField("MultiDialMaskV6", e.target.value)}
                        @blur=${() => this._normalizeDefault("MultiDialMaskV6")}
                      />
                    </div>
                  </div>
                  <div class="field">
                    <label>多拨 IPv4 / IPv6 容忍 IP 数</label>
                    <div class="dual-inputs">
                      <input
                        type="number"
                        min="1"
                        placeholder="默认 ${D.MultiDialTolerateV4}"
                        .value=${f.MultiDialTolerateV4}
                        @input=${(e) =>
                          this._setField("MultiDialTolerateV4", e.target.value)}
                        @blur=${() => this._normalizeDefault("MultiDialTolerateV4")}
                      />
                      <input
                        type="number"
                        min="1"
                        placeholder="默认 ${D.MultiDialTolerateV6}"
                        .value=${f.MultiDialTolerateV6}
                        @input=${(e) =>
                          this._setField("MultiDialTolerateV6", e.target.value)}
                        @blur=${() => this._normalizeDefault("MultiDialTolerateV6")}
                      />
                    </div>
                  </div>
                  <div class="field">
                    <label>多拨封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      placeholder="默认 ${D.MultiDialBanHours}"
                      .value=${f.MultiDialBanHours}
                      @input=${(e) =>
                        this._setField("MultiDialBanHours", e.target.value)}
                      @blur=${() => this._normalizeDefault("MultiDialBanHours")}
                    />
                  </div>
                  <div class="field">
                    <label>空闲连接保护模式</label>
                    <select
                      class=${Number(f.IdleProtectMode) === 0
                        ? "select-default"
                        : "select-modified"}
                      .value=${String(f.IdleProtectMode)}
                      @change=${(e) =>
                        this._setField("IdleProtectMode", Number(e.target.value))}
                    >
                      <option value="0" ?selected=${Number(f.IdleProtectMode) === 0}>
                        0 - 按 Peer Flags 自动判断（默认）
                      </option>
                      <option value="1" ?selected=${Number(f.IdleProtectMode) === 1}>
                        1 - 仅保护做种任务
                      </option>
                      <option value="2" ?selected=${Number(f.IdleProtectMode) === 2}>
                        2 - 保护做种与下载任务
                      </option>
                    </select>
                  </div>
                  <div class="field">
                    <label>最大允许空闲时间（秒）</label>
                    <input
                      type="number"
                      min="10"
                      placeholder="默认 ${D.IdleMaxSeconds}"
                      .value=${f.IdleMaxSeconds}
                      @input=${(e) => this._setField("IdleMaxSeconds", e.target.value)}
                      @blur=${() => this._normalizeDefault("IdleMaxSeconds")}
                    />
                  </div>
                  <div class="field">
                    <label>空闲速度阈值（B/s）</label>
                    <input
                      type="number"
                      min="0"
                      placeholder="默认 ${D.IdleSpeedThreshold}"
                      .value=${f.IdleSpeedThreshold}
                      @input=${(e) =>
                        this._setField("IdleSpeedThreshold", e.target.value)}
                      @blur=${() => this._normalizeDefault("IdleSpeedThreshold")}
                    />
                  </div>
                  <div class="field">
                    <label>空闲封禁时长（分钟）</label>
                    <input
                      type="number"
                      min="1"
                      placeholder="默认 ${D.IdleBanMinutes}"
                      .value=${f.IdleBanMinutes}
                      @input=${(e) =>
                        this._setField("IdleBanMinutes", e.target.value)}
                      @blur=${() => this._normalizeDefault("IdleBanMinutes")}
                    />
                  </div>
                </div>
              </div>

              <div class="form-section">
                <h3>BTN 协同网络</h3>
                <div class="btn-group check-row">
                  ${this._renderCheckbox("BTNEnabled", "启用 BTN 协同网络")}
                  ${this._renderCheckbox(
                    "BTNSubmit",
                    "允许上报数据（submit_bans + submit_swarm，含私有种子哈希，对齐 Java 版）"
                  )}
                  ${this._renderCheckbox(
                    "BTNForceIPv4",
                    "仅使用 IPv4 连接 BTN（覆盖默认 IPv6 优先）"
                  )}
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label>BTN 配置地址 (ConfigURL)</label>
                    <input
                      type="text"
                      placeholder="默认 ${D.BTNConfigURL}"
                      .value=${f.BTNConfigURL}
                      @input=${(e) => this._setField("BTNConfigURL", e.target.value)}
                      @blur=${() => this._normalizeDefault("BTNConfigURL")}
                    />
                  </div>
                  <div class="field">
                    <label>AppID</label>
                    <input
                      type="text"
                      .value=${f.BTNAppID}
                      @input=${(e) => this._setField("BTNAppID", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>AppSecret</label>
                    <input
                      type="password"
                      .value=${f.BTNAppSecret}
                      @input=${(e) => this._setField("BTNAppSecret", e.target.value)}
                    />
                  </div>
                </div>
              </div>
            `
          : html`
              <div>
                <textarea
                  class="json-editor"
                  spellcheck="false"
                  .value=${this.jsonText}
                  @input=${this._onJsonInput}
                ></textarea>
              </div>
            `}

        <div class="${this.msgCls} status-msg">${this.msg}</div>
      </div>
    `;
  }
}

customElements.define("bxl-config", BxlConfig);
