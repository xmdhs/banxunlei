import { LitElement } from "../vendor/lit.min.js";

/**
 * LightElement renders into Light DOM so all views seamlessly share the
 * global stylesheet without Shadow DOM duplication.
 */
export class LightElement extends LitElement {
  createRenderRoot() {
    return this;
  }

  emit(name, detail = undefined) {
    this.dispatchEvent(new CustomEvent(name, { detail, bubbles: true, composed: true }));
  }
}
