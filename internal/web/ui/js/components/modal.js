import { css, html, nothing } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { baseStyles, controlStyles } from "../styles.js";

/**
 * Reusable accessible modal dialog built on native <dialog> + Shadow DOM <slot>.
 * Handles top-layer stacking, ESC key dismissal, and backdrop clicks consistently.
 */
export class BxlModal extends BxlElement {
  static styles = [
    baseStyles,
    controlStyles,
    css`
      dialog {
        padding: 0;
        border: none;
        background: transparent;
        color: var(--text);
        width: min(520px, calc(100vw - 32px));
        max-width: none;
        max-height: 88vh;
        overflow: visible;
      }

      :host([wide]) dialog {
        width: min(960px, calc(100vw - 32px));
      }

      dialog::backdrop {
        background: rgba(15, 23, 42, 0.45);
      }

      .surface {
        display: flex;
        flex-direction: column;
        max-height: 88vh;
        background: var(--surface);
        border: 1px solid var(--border);
        border-radius: 12px;
        box-shadow: var(--shadow-md);
        overflow: hidden;
      }

      .head {
        display: flex;
        justify-content: space-between;
        align-items: center;
        gap: 10px;
        padding: 18px 20px 12px;
        flex-shrink: 0;
      }

      .head h3 {
        margin: 0;
        font-size: 16px;
        color: var(--text);
      }

      .body {
        padding: 0 20px 20px;
        overflow-y: auto;
      }
    `,
  ];

  static properties = {
    open: { type: Boolean, reflect: true },
    heading: { type: String },
    wide: { type: Boolean, reflect: true },
    dismissible: { type: Boolean },
  };

  constructor() {
    super();
    this.open = false;
    this.heading = "";
    this.wide = false;
    this.dismissible = true;
  }

  updated(changed) {
    if (changed.has("open")) {
      this._syncDialogState();
    }
  }

  disconnectedCallback() {
    super.disconnectedCallback();
    const dlg = this.renderRoot?.querySelector("dialog");
    if (dlg?.open) dlg.close();
  }

  _syncDialogState() {
    const dlg = this.renderRoot?.querySelector("dialog");
    if (!dlg) return;
    if (this.open && !dlg.open) {
      if (typeof dlg.showModal === "function") {
        dlg.showModal();
      } else {
        dlg.setAttribute("open", "");
      }
    } else if (!this.open && dlg.open) {
      dlg.close();
    }
  }

  _requestClose() {
    if (!this.dismissible) return;
    this.dispatchEvent(new CustomEvent("close"));
  }

  _onCancel(e) {
    e.preventDefault();
    this._requestClose();
  }

  _onDialogClick(e) {
    if (e.target === e.currentTarget) {
      this._requestClose();
    }
  }

  render() {
    return html`
      <dialog @cancel=${this._onCancel} @click=${this._onDialogClick}>
        ${this.open
          ? html`
              <div class="surface">
                <div class="head">
                  <h3>${this.heading}</h3>
                  ${this.dismissible
                    ? html`
                        <button
                          type="button"
                          class="btn secondary sm"
                          @click=${this._requestClose}
                        >
                          关闭
                        </button>
                      `
                    : nothing}
                </div>
                <div class="body">
                  <slot></slot>
                </div>
              </div>
            `
          : nothing}
      </dialog>
    `;
  }
}

customElements.define("bxl-modal", BxlModal);
