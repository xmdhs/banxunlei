import { fetchMissingGeo, getCachedGeo } from "./api.js";
import { fmtGeoShort } from "./format.js";

function isAbortError(err) {
  return Boolean(err && err.name === "AbortError");
}

/**
 * Lit Reactive Controller for cancellable async tasks with stale-response protection.
 * Automatically aborts in-flight requests when the host disconnects.
 */
export class TaskController {
  constructor(host, { initialLoading = false } = {}) {
    this.host = host;
    this.loading = initialLoading;
    this.error = "";
    this._seq = 0;
    this._abortController = null;
    host.addController(this);
  }

  hostDisconnected() {
    this.abort();
  }

  abort() {
    this._seq++;
    if (this._abortController) {
      this._abortController.abort();
      this._abortController = null;
    }
  }

  reset() {
    this.abort();
    this.loading = false;
    this.error = "";
  }

  /**
   * Executes an async task, aborting any previous run.
   * Safe to call from `willUpdate` (does not schedule a redundant update cycle)
   * or from event handlers (schedules an immediate update for loading state).
   */
  async run(taskFn, { onSuccess, onError, defaultError = "加载失败", silentLoading = false } = {}) {
    this.abort();
    const seq = this._seq;
    const ac = new AbortController();
    this._abortController = ac;

    if (!silentLoading) {
      this.loading = true;
      this._notify();
    }

    try {
      const result = await taskFn(ac.signal);
      if (seq !== this._seq || !this.host.isConnected) return undefined;
      this.loading = false;
      this.error = "";
      if (onSuccess) onSuccess(result);
      this._notify();
      return result;
    } catch (err) {
      if (seq !== this._seq || isAbortError(err) || !this.host.isConnected) {
        return undefined;
      }
      this.loading = false;
      this.error = (err && err.message) || defaultError;
      if (onError) onError(err);
      this._notify();
      return undefined;
    } finally {
      if (this._abortController === ac) {
        this._abortController = null;
      }
    }
  }

  _notify() {
    if (this.host.isConnected && !this.host.isUpdatePending) {
      this.host.requestUpdate();
    }
  }
}

/**
 * Lit Reactive Controller for batch GeoIP resolution with lifecycle-aware cleanup.
 */
export class GeoController {
  constructor(host) {
    this.host = host;
    this._seq = 0;
    this._abortController = null;
    host.addController(this);
  }

  hostDisconnected() {
    this.abort();
  }

  abort() {
    this._seq++;
    if (this._abortController) {
      this._abortController.abort();
      this._abortController = null;
    }
  }

  async ensure(ips) {
    this.abort();
    const seq = this._seq;
    const ac = new AbortController();
    this._abortController = ac;
    try {
      const updated = await fetchMissingGeo(ips, ac.signal);
      if (updated && seq === this._seq && this.host.isConnected) {
        this.host.requestUpdate();
      }
    } finally {
      if (this._abortController === ac) {
        this._abortController = null;
      }
    }
  }

  short(ip) {
    return fmtGeoShort(getCachedGeo(ip));
  }
}
