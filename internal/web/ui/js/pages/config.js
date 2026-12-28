import { css, html } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { api, setToken } from "../api.js";
import { TaskController } from "../controllers.js";
import { baseStyles, controlStyles, layoutStyles } from "../styles.js";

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
      ScanIntervalSeconds: 10,
      BanDurationHours: 12,
      BanHistoryRetentionDays: 90,
      ExternalBanListURL: "",
      WebUIToken: "",
      UseJavaDefaults: false,
      EnableBuiltinRules: false,
      AutoRangeEnabled: true,
      AutoRangeIPv4Prefix: 30,
      AutoRangeIPv6Prefix: 48,
      AutoRangeBanHours: 168,
      AntiVampireEnabled: true,
      AntiVampireXunlei: true,
      AntiVampireBanHours: 4,
      MultiDialEnabled: true,
      MultiDialMaskV4: 24,
      MultiDialMaskV6: 56,
      MultiDialTolerateV4: 2,
      MultiDialTolerateV6: 5,
      MultiDialKeepHunting: false,
      MultiDialBanHours: 360,
      IdleEnabled: false,
      IdleProtectMode: 0,
      IdleMaxSeconds: 300,
      IdleSpeedThreshold: 64,
      IdleResetOnChange: true,
      IdleBanMinutes: 15,
      PCBEnabled: false,
      PCBExcessive: false,
      PCBAbnormalColdStart: true,
      PCBFastTestPct: 0.1,
      PCBBanHours: 720,
      PCBMinSize: 50000000,
      PCBMaxDiff: 0.1,
      PCBRewind: 0.07,
      PCBExcessTh: 1.5,
      PeerIDBlacklist: "",
      ClientNameBlacklist: "",
      BTNEnabled: false,
      BTNSubmit: false,
      BTNConfigURL: "",
      BTNAppID: "",
      BTNAppSecret: "",
    };
  }

  _cfgToForm(cfg) {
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
      ScanIntervalSeconds: cfg.ScanIntervalSeconds ?? 10,
      BanDurationHours: cfg.BanDurationHours ?? 12,
      BanHistoryRetentionDays: cfg.BanHistoryRetentionDays ?? 90,
      ExternalBanListURL: cfg.ExternalBanListURL || "",
      WebUIToken: (cfg.WebUI && cfg.WebUI.Token) || "",
      UseJavaDefaults: !!rules.UseJavaDefaults,
      EnableBuiltinRules: !!rules.EnableBuiltinRules,
      AutoRangeEnabled: ar.Enabled !== undefined ? !!ar.Enabled : true,
      AutoRangeIPv4Prefix: ar.IPv4Prefix ?? 30,
      AutoRangeIPv6Prefix: ar.IPv6Prefix ?? 48,
      AutoRangeBanHours: msToHours(ar.BanDurationMs, 168),
      AntiVampireEnabled: av.Enabled !== undefined ? !!av.Enabled : true,
      AntiVampireXunlei:
        av.XunleiPreset !== undefined ? !!av.XunleiPreset : true,
      AntiVampireBanHours: msToHours(av.BanDurationMs, 4),
      MultiDialEnabled: md.Enabled !== undefined ? !!md.Enabled : true,
      MultiDialMaskV4: md.SubnetMaskV4 ?? 24,
      MultiDialMaskV6: md.SubnetMaskV6 ?? 56,
      MultiDialTolerateV4: md.TolerateNumIPv4 ?? 2,
      MultiDialTolerateV6: md.TolerateNumIPv6 ?? 5,
      MultiDialKeepHunting: !!md.KeepHunting,
      MultiDialBanHours: msToHours(md.BanDurationMs, 360),
      IdleEnabled: !!idle.Enabled,
      IdleProtectMode: idle.ProtectMode ?? 0,
      IdleMaxSeconds: msToSeconds(idle.MaxAllowedIdleTimeMs, 300),
      IdleSpeedThreshold: idle.IdleSpeedThreshold ?? 64,
      IdleResetOnChange:
        idle.ResetOnStatusChange !== undefined ? !!idle.ResetOnStatusChange : true,
      IdleBanMinutes: msToMinutes(idle.BanDurationMs, 15),
      PCBEnabled: !!pcb.Enabled,
      PCBExcessive: !!pcb.BlockExcessiveClients,
      PCBAbnormalColdStart:
        pcb.BlockAbnormalColdStart !== undefined
          ? !!pcb.BlockAbnormalColdStart
          : true,
      PCBFastTestPct: pcb.FastPcbTestPercentage ?? 0.1,
      PCBBanHours: msToHours(pcb.BanDurationMs, 720),
      PCBMinSize: pcb.MinimumSize ?? 50000000,
      PCBMaxDiff: pcb.MaximumDifference ?? 0.1,
      PCBRewind: pcb.RewindMaximumDifference ?? 0.07,
      PCBExcessTh: pcb.ExcessiveThreshold ?? 1.5,
      PeerIDBlacklist: (rules.PeerIDBlacklist || []).join("\n"),
      ClientNameBlacklist: (rules.ClientNameBlacklist || []).join("\n"),
      BTNEnabled: !!btn.Enabled,
      BTNSubmit: !!btn.Submit,
      BTNConfigURL: btn.ConfigURL || "",
      BTNAppID: btn.AppID || "",
      BTNAppSecret: btn.AppSecret || "",
    };
  }

  _formToCfg() {
    const f = this.form;
    const base = JSON.parse(JSON.stringify(this.cfgObject || {}));
    base.Root = String(f.Root || "").trim();
    base.UserName = f.UserName || "";
    base.PassWord = f.PassWord || "";
    base.ScanIntervalSeconds = Number(f.ScanIntervalSeconds) || 10;
    base.BanDurationHours = Number(f.BanDurationHours) || 12;
    base.BanHistoryRetentionDays = Number(f.BanHistoryRetentionDays) || 0;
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
        IPv4Prefix: Number(f.AutoRangeIPv4Prefix) || 30,
        IPv6Prefix: Number(f.AutoRangeIPv6Prefix) || 48,
        BanDurationMs: Math.round((Number(f.AutoRangeBanHours) || 168) * 3600000),
      }),
      AntiVampire: Object.assign({}, prevAV, {
        Enabled: !!f.AntiVampireEnabled,
        XunleiPreset: !!f.AntiVampireXunlei,
        BanDurationMs: Math.round((Number(f.AntiVampireBanHours) || 4) * 3600000),
      }),
      MultiDialing: Object.assign({}, prevMD, {
        Enabled: !!f.MultiDialEnabled,
        SubnetMaskV4: Number(f.MultiDialMaskV4) || 24,
        SubnetMaskV6: Number(f.MultiDialMaskV6) || 56,
        TolerateNumIPv4: Number(f.MultiDialTolerateV4) || 2,
        TolerateNumIPv6: Number(f.MultiDialTolerateV6) || 5,
        KeepHunting: !!f.MultiDialKeepHunting,
        BanDurationMs: Math.round((Number(f.MultiDialBanHours) || 360) * 3600000),
      }),
      IdleConnection: Object.assign({}, prevIdle, {
        Enabled: !!f.IdleEnabled,
        ProtectMode: Number(f.IdleProtectMode) || 0,
        MaxAllowedIdleTimeMs: Math.round((Number(f.IdleMaxSeconds) || 300) * 1000),
        IdleSpeedThreshold: Math.max(0, Number(f.IdleSpeedThreshold) || 0),
        ResetOnStatusChange: !!f.IdleResetOnChange,
        BanDurationMs: Math.round((Number(f.IdleBanMinutes) || 15) * 60000),
      }),
      PeerIDBlacklist: splitLines(f.PeerIDBlacklist),
      ClientNameBlacklist: splitLines(f.ClientNameBlacklist),
      PCB: Object.assign({}, prevPCB, {
        Enabled: !!f.PCBEnabled,
        BlockExcessiveClients: !!f.PCBExcessive,
        BlockAbnormalColdStart: !!f.PCBAbnormalColdStart,
        FastPcbTestPercentage: Math.max(0, Number(f.PCBFastTestPct) || 0),
        BanDurationMs: Math.round((Number(f.PCBBanHours) || 720) * 3600000),
        MinimumSize: Number(f.PCBMinSize) || 0,
        MaximumDifference: Number(f.PCBMaxDiff) || 0.1,
        RewindMaximumDifference:
          f.PCBRewind === "" ||
          f.PCBRewind === null ||
          f.PCBRewind === undefined ||
          Number.isNaN(Number(f.PCBRewind))
            ? 0.07
            : Number(f.PCBRewind),
        ExcessiveThreshold: Number(f.PCBExcessTh) || 1.5,
      }),
    });

    base.BTN = Object.assign({}, base.BTN || {}, {
      Enabled: !!f.BTNEnabled,
      Submit: !!f.BTNSubmit,
      ConfigURL: String(f.BTNConfigURL || "").trim(),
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
        this.form = this._cfgToForm(payloadObj);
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
          需直接修改配置文件并重启。WebUI.Token 不能为空。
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
                      .value=${String(f.ScanIntervalSeconds)}
                      @input=${(e) =>
                        this._setField("ScanIntervalSeconds", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>默认封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      .value=${String(f.BanDurationHours)}
                      @input=${(e) => this._setField("BanDurationHours", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>历史保留天数 (0=永久)</label>
                    <input
                      type="number"
                      min="0"
                      .value=${String(f.BanHistoryRetentionDays)}
                      @input=${(e) =>
                        this._setField("BanHistoryRetentionDays", e.target.value)}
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
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.UseJavaDefaults}
                      @change=${(e) =>
                        this._setField("UseJavaDefaults", e.target.checked)}
                    />
                    启用 Java 默认规则库
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.EnableBuiltinRules}
                      @change=${(e) =>
                        this._setField("EnableBuiltinRules", e.target.checked)}
                    />
                    启用内置脚本规则
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.AntiVampireEnabled}
                      @change=${(e) =>
                        this._setField("AntiVampireEnabled", e.target.checked)}
                    />
                    启用 AntiVampire 反吸血
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.AntiVampireXunlei}
                      @change=${(e) =>
                        this._setField("AntiVampireXunlei", e.target.checked)}
                    />
                    迅雷预设（0019/0020 仅做种封禁）
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.PCBEnabled}
                      @change=${(e) => this._setField("PCBEnabled", e.target.checked)}
                    />
                    启用 PCB 进度作弊检测
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.PCBExcessive}
                      @change=${(e) => this._setField("PCBExcessive", e.target.checked)}
                    />
                    拦截超量下载客户端
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.PCBAbnormalColdStart}
                      @change=${(e) =>
                        this._setField("PCBAbnormalColdStart", e.target.checked)}
                    />
                    拦截大种异常冷启动
                  </label>
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label>AntiVampire 封禁时长（小时）</label>
                    <input
                      type="number"
                      min="1"
                      .value=${String(f.AntiVampireBanHours)}
                      @input=${(e) =>
                        this._setField("AntiVampireBanHours", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 封禁时长（小时，默认 720）</label>
                    <input
                      type="number"
                      min="1"
                      .value=${String(f.PCBBanHours)}
                      @input=${(e) => this._setField("PCBBanHours", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 最小种子体积（字节）</label>
                    <input
                      type="number"
                      min="0"
                      .value=${String(f.PCBMinSize)}
                      @input=${(e) => this._setField("PCBMinSize", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 最大进度差 (如 0.1)</label>
                    <input
                      type="number"
                      step="0.01"
                      .value=${String(f.PCBMaxDiff)}
                      @input=${(e) => this._setField("PCBMaxDiff", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 进度回退阈值 (如 0.07)</label>
                    <input
                      type="number"
                      step="0.01"
                      .value=${String(f.PCBRewind)}
                      @input=${(e) => this._setField("PCBRewind", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 超量阈值倍数 (如 1.5)</label>
                    <input
                      type="number"
                      step="0.1"
                      .value=${String(f.PCBExcessTh)}
                      @input=${(e) => this._setField("PCBExcessTh", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>PCB 快速测试断连比例 (0=关闭)</label>
                    <input
                      type="number"
                      step="0.05"
                      min="0"
                      .value=${String(f.PCBFastTestPct)}
                      @input=${(e) => this._setField("PCBFastTestPct", e.target.value)}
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
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.AutoRangeEnabled}
                      @change=${(e) =>
                        this._setField("AutoRangeEnabled", e.target.checked)}
                    />
                    启用连坐封禁 (AutoRangeBan)
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.MultiDialEnabled}
                      @change=${(e) =>
                        this._setField("MultiDialEnabled", e.target.checked)}
                    />
                    启用多拨封禁 (MultiDialingBlocker)
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.MultiDialKeepHunting}
                      @change=${(e) =>
                        this._setField("MultiDialKeepHunting", e.target.checked)}
                    />
                    多拨持续追猎 (KeepHunting)
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.IdleEnabled}
                      @change=${(e) => this._setField("IdleEnabled", e.target.checked)}
                    />
                    启用空闲连接 DoS 防护
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.IdleResetOnChange}
                      @change=${(e) =>
                        this._setField("IdleResetOnChange", e.target.checked)}
                    />
                    进度变化时重置空闲计时
                  </label>
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label>连坐 IPv4 / IPv6 前缀</label>
                    <div class="dual-inputs">
                      <input
                        type="number"
                        min="1"
                        max="32"
                        .value=${String(f.AutoRangeIPv4Prefix)}
                        @input=${(e) =>
                          this._setField("AutoRangeIPv4Prefix", e.target.value)}
                      />
                      <input
                        type="number"
                        min="1"
                        max="128"
                        .value=${String(f.AutoRangeIPv6Prefix)}
                        @input=${(e) =>
                          this._setField("AutoRangeIPv6Prefix", e.target.value)}
                      />
                    </div>
                  </div>
                  <div class="field">
                    <label>连坐封禁时长（小时，默认 168）</label>
                    <input
                      type="number"
                      min="1"
                      .value=${String(f.AutoRangeBanHours)}
                      @input=${(e) =>
                        this._setField("AutoRangeBanHours", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>多拨 IPv4 / IPv6 子网掩码</label>
                    <div class="dual-inputs">
                      <input
                        type="number"
                        min="1"
                        max="32"
                        .value=${String(f.MultiDialMaskV4)}
                        @input=${(e) =>
                          this._setField("MultiDialMaskV4", e.target.value)}
                      />
                      <input
                        type="number"
                        min="1"
                        max="128"
                        .value=${String(f.MultiDialMaskV6)}
                        @input=${(e) =>
                          this._setField("MultiDialMaskV6", e.target.value)}
                      />
                    </div>
                  </div>
                  <div class="field">
                    <label>多拨 IPv4 / IPv6 容忍 IP 数</label>
                    <div class="dual-inputs">
                      <input
                        type="number"
                        min="1"
                        .value=${String(f.MultiDialTolerateV4)}
                        @input=${(e) =>
                          this._setField("MultiDialTolerateV4", e.target.value)}
                      />
                      <input
                        type="number"
                        min="1"
                        .value=${String(f.MultiDialTolerateV6)}
                        @input=${(e) =>
                          this._setField("MultiDialTolerateV6", e.target.value)}
                      />
                    </div>
                  </div>
                  <div class="field">
                    <label>多拨封禁时长（小时，默认 360）</label>
                    <input
                      type="number"
                      min="1"
                      .value=${String(f.MultiDialBanHours)}
                      @input=${(e) =>
                        this._setField("MultiDialBanHours", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>空闲连接保护模式</label>
                    <select
                      .value=${String(f.IdleProtectMode)}
                      @change=${(e) =>
                        this._setField("IdleProtectMode", Number(e.target.value))}
                    >
                      <option value="0" ?selected=${Number(f.IdleProtectMode) === 0}>
                        0 - 按 Peer Flags 自动判断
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
                    <label>最大允许空闲时间（秒，默认 300）</label>
                    <input
                      type="number"
                      min="10"
                      .value=${String(f.IdleMaxSeconds)}
                      @input=${(e) => this._setField("IdleMaxSeconds", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>空闲速度阈值（B/s，默认 64）</label>
                    <input
                      type="number"
                      min="0"
                      .value=${String(f.IdleSpeedThreshold)}
                      @input=${(e) =>
                        this._setField("IdleSpeedThreshold", e.target.value)}
                    />
                  </div>
                  <div class="field">
                    <label>空闲封禁时长（分钟，默认 15）</label>
                    <input
                      type="number"
                      min="1"
                      .value=${String(f.IdleBanMinutes)}
                      @input=${(e) =>
                        this._setField("IdleBanMinutes", e.target.value)}
                    />
                  </div>
                </div>
              </div>

              <div class="form-section">
                <h3>BTN 协同网络</h3>
                <div class="btn-group check-row">
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.BTNEnabled}
                      @change=${(e) => this._setField("BTNEnabled", e.target.checked)}
                    />
                    启用 BTN 协同网络
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.BTNSubmit}
                      @change=${(e) => this._setField("BTNSubmit", e.target.checked)}
                    />
                    允许上报数据（submit_bans + submit_swarm，含私有种子哈希，对齐 Java 版）
                  </label>
                </div>
                <div class="form-grid">
                  <div class="field">
                    <label>BTN 配置地址 (ConfigURL)</label>
                    <input
                      type="text"
                      .value=${f.BTNConfigURL}
                      @input=${(e) => this._setField("BTNConfigURL", e.target.value)}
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
