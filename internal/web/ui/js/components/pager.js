import { css, html } from "../../vendor/lit.min.js";
import { BxlElement } from "../base.js";
import { baseStyles, controlStyles } from "../styles.js";

/**
 * Reusable pagination bar component with Shadow DOM styling.
 */
export class BxlPager extends BxlElement {
  static styles = [
    baseStyles,
    controlStyles,
    css`
      .pager {
        display: flex;
        justify-content: flex-end;
        align-items: center;
        gap: 10px;
        margin-top: 12px;
      }
    `,
  ];

  static properties = {
    page: { type: Number },
    total: { type: Number },
    pageSize: { type: Number },
    unit: { type: String },
  };

  constructor() {
    super();
    this.page = 1;
    this.total = 0;
    this.pageSize = 20;
    this.unit = "条";
  }

  get _totalPages() {
    return Math.max(1, Math.ceil((this.total || 0) / (this.pageSize || 20)));
  }

  get _currentPage() {
    return Math.max(1, Math.min(this.page || 1, this._totalPages));
  }

  _goPrev() {
    const cur = this._currentPage;
    if (cur > 1) {
      this.dispatchEvent(
        new CustomEvent("page-change", { detail: { page: cur - 1 } })
      );
    }
  }

  _goNext() {
    const cur = this._currentPage;
    if (cur < this._totalPages) {
      this.dispatchEvent(
        new CustomEvent("page-change", { detail: { page: cur + 1 } })
      );
    }
  }

  render() {
    const cur = this._currentPage;
    const totalPages = this._totalPages;
    return html`
      <div class="pager">
        <button
          type="button"
          class="btn secondary sm"
          ?disabled=${cur <= 1}
          @click=${this._goPrev}
        >
          上一页
        </button>
        <span class="muted">
          第 ${cur} / ${totalPages} 页（共 ${this.total || 0} ${this.unit}）
        </span>
        <button
          type="button"
          class="btn secondary sm"
          ?disabled=${cur >= totalPages}
          @click=${this._goNext}
        >
          下一页
        </button>
      </div>
    `;
  }
}

customElements.define("bxl-pager", BxlPager);
