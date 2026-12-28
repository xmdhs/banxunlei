import { LitElement } from "../vendor/lit.min.js";

/**
 * Base element using standard Shadow DOM with composed CustomEvent helper.
 */
export class BxlElement extends LitElement {
  emit(name, detail = undefined) {
    this.dispatchEvent(
      new CustomEvent(name, { detail, bubbles: true, composed: true })
    );
  }
}
