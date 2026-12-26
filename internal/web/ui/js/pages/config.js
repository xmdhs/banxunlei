import { html } from "../../vendor/lit.min.js";
import { LightElement } from "../base.js";
import { api, setToken } from "../api.js";

function splitLines(v) {
  return String(v || "")
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export class BxlConfig extends LightElement {
  static properties = {
    refreshTick: { type: Number },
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
    this.refreshTick = 0;
    this.mode = "form";
    this.cfgObject = null;
    this.form = this._emptyForm();
    this.jsonText = "";
    this.msg = "";
    this.msgCls = "muted";
    this.saving = false;
    this._reqSeq = 0;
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
      AutoRangeBan: false,
      PCBEnabled: false,
      PCBExcessive: false,
      PCBMinSize: 50000000,
      PCBMaxDiff: 0.1,
      PCBRewind: 0.07,
      PCBExcessTh: 1.5,
      PeerIDBlacklist: "",
      ClientNameBlacklist: "",
      BTNEnabled: false,
      BTNSubmit: false,
      BTNSubmitSwarm: false,
      BTNSubmitPrivate: false,
      BTNConfigURL: "",
      BTNAppID: "",
      BTNAppSecret: "",
    };
  }

  _cfgToForm(cfg) {
    const rules = cfg.Rules || {};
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
      AutoRangeBan: !!rules.AutoRangeBan,
      PCBEnabled: !!pcb.Enabled,
      PCBExcessive: !!pcb.BlockExcessiveClients,
      PCBMinSize: pcb.MinimumSize ?? 50000000,
      PCBMaxDiff: pcb.MaximumDifference ?? 0.1,
      PCBRewind: pcb.RewindMaximumDifference ?? 0.07,
      PCBExcessTh: pcb.ExcessiveThreshold ?? 1.5,
      PeerIDBlacklist: (rules.PeerIDBlacklist || []).join("\n"),
      ClientNameBlacklist: (rules.ClientNameBlacklist || []).join("\n"),
      BTNEnabled: !!btn.Enabled,
      BTNSubmit: !!btn.Submit,
      BTNSubmitSwarm: !!btn.SubmitSwarm,
      BTNSubmitPrivate: !!btn.SubmitPrivate,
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

    base.Rules = Object.assign({}, base.Rules || {}, {
      UseJavaDefaults: !!f.UseJavaDefaults,
      EnableBuiltinRules: !!f.EnableBuiltinRules,
      AutoRangeBan: !!f.AutoRangeBan,
      PeerIDBlacklist: splitLines(f.PeerIDBlacklist),
      ClientNameBlacklist: splitLines(f.ClientNameBlacklist),
      PCB: Object.assign({}, (base.Rules && base.Rules.PCB) || {}, {
        Enabled: !!f.PCBEnabled,
        BlockExcessiveClients: !!f.PCBExcessive,
        MinimumSize: Number(f.PCBMinSize) || 0,
        MaximumDifference: Number(f.PCBMaxDiff) || 0.1,
        RewindMaximumDifference: Number(f.PCBRewind) || 0.07,
        ExcessiveThreshold: Number(f.PCBExcessTh) || 1.5,
      }),
    });

    base.BTN = Object.assign({}, base.BTN || {}, {
      Enabled: !!f.BTNEnabled,
      Submit: !!f.BTNSubmit,
      SubmitSwarm: !!f.BTNSubmitSwarm,
      SubmitPrivate: !!f.BTNSubmitPrivate,
      ConfigURL: String(f.BTNConfigURL || "").trim(),
      AppID: String(f.BTNAppID || "").trim(),
      AppSecret: String(f.BTNAppSecret || "").trim(),
    });

    return base;
  }

  _setField(key, val) {
    this.form = Object.assign({}, this.form, { [key]: val });
  }

  updated(changed) {
    if (changed.has("refreshTick")) {
      this.load();
    }
  }

  async load() {
    const seq = ++this._reqSeq;
    try {
      const cfg = await api("/api/config");
      if (seq !== this._reqSeq) return;
      this.cfgObject = cfg;
      this.form = this._cfgToForm(cfg);
      this.jsonText = JSON.stringify(cfg, null, 4);
      this.msg = "已加载当前配置";
      this.msgCls = "muted";
    } catch (err) {
      if (seq !== this._reqSeq) return;
      this.msg = "加载失败: " + err.message;
      this.msgCls = "err-text";
    }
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
              @click=${() => this.load()}
            >
              重新加载
            </button>
            <button
              type="button"
              class="btn sm"
              ?disabled=${this.saving}
              @click=${() => this._save()}
            >
              ${this.saving ? "保存中..." : "保存并应用"}
            </button>
          </div>
        </div>
        <p class="muted" style="margin-top:0;">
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
                    <label>封禁时长（小时）</label>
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
                <div class="btn-group" style="margin-bottom:12px;">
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
                      .checked=${f.AutoRangeBan}
                      @change=${(e) => this._setField("AutoRangeBan", e.target.checked)}
                    />
                    启用连坐封禁 (AutoRangeBan)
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
                </div>
                <div class="form-grid">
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
                    <label>自定义 PeerID 黑名单（每行一条）</label>
                    <textarea
                      placeholder="例如 STARTS_WITH:-XL"
                      .value=${f.PeerIDBlacklist}
                      @input=${(e) =>
                        this._setField("PeerIDBlacklist", e.target.value)}
                    ></textarea>
                  </div>
                  <div class="field">
                    <label>自定义 ClientName 黑名单（每行一条）</label>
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
                <h3>BTN 协同网络</h3>
                <div class="btn-group" style="margin-bottom:12px;">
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
                    允许上报封禁 (submit_bans)
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.BTNSubmitSwarm}
                      @change=${(e) =>
                        this._setField("BTNSubmitSwarm", e.target.checked)}
                    />
                    允许上报 Swarm (submit_swarm)
                  </label>
                  <label class="checkbox">
                    <input
                      type="checkbox"
                      .checked=${f.BTNSubmitPrivate}
                      @change=${(e) =>
                        this._setField("BTNSubmitPrivate", e.target.checked)}
                    />
                    允许上报私有种子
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
                  id="cfg-editor"
                  spellcheck="false"
                  .value=${this.jsonText}
                  @input=${(e) => {
                    this.jsonText = e.target.value;
                  }}
                ></textarea>
              </div>
            `}

        <div class=${this.msgCls} style="margin-top:10px;">${this.msg}</div>
      </div>
    `;
  }
}

customElements.define("bxl-config", BxlConfig);
