import { css } from "../vendor/lit.min.js";

/**
 * Shared Lit CSSResult modules adopted by components via `static styles`.
 * Theme tokens (--bg, --surface, --accent, ...) inherit from :root in style.css.
 */
export const baseStyles = css`
  :host {
    display: block;
    box-sizing: border-box;
  }

  *,
  *::before,
  *::after {
    box-sizing: border-box;
  }

  a {
    color: var(--accent);
    text-decoration: none;
  }
  a:hover {
    text-decoration: underline;
  }

  code {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 12px;
    background: #f1f5f9;
    color: #0f172a;
    padding: 2px 5px;
    border-radius: 4px;
  }

  details summary {
    cursor: pointer;
    font-weight: 600;
    color: var(--accent);
    margin-bottom: 8px;
    user-select: none;
  }

  pre.json-view {
    background: var(--surface-subtle);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 12px;
    font-size: 12px;
    overflow-x: auto;
    margin: 0;
    white-space: pre-wrap;
    word-break: break-word;
  }

  .muted {
    color: var(--muted);
    font-size: 13px;
  }
  .ok-text {
    color: var(--ok);
  }
  .err-text {
    color: var(--err);
  }
  .empty-state {
    text-align: center;
    padding: 28px 16px;
    color: var(--muted);
    font-size: 13px;
  }
`;

export const layoutStyles = css`
  .kpi-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
    gap: 14px;
    margin-bottom: 18px;
  }

  .kpi-card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 14px 16px;
    box-shadow: var(--shadow-sm);
  }
  .kpi-card.clickable {
    cursor: pointer;
    transition: border-color 0.15s, box-shadow 0.15s;
  }
  .kpi-card.clickable:hover {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-soft);
  }
  .kpi-sub {
    font-size: 11px;
    color: var(--accent);
    margin-top: 4px;
  }
  .kpi-label {
    font-size: 12px;
    color: var(--muted);
    font-weight: 500;
  }
  .kpi-value {
    font-size: 26px;
    font-weight: 700;
    margin-top: 4px;
    color: var(--text);
  }
  .kpi-value.accent {
    color: var(--accent);
  }
  .kpi-value.warn {
    color: var(--warn);
  }
  .kpi-value.ok {
    color: var(--ok);
  }

  .grid-2 {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
    margin-bottom: 16px;
  }

  .grid-3 {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 16px;
    margin-bottom: 16px;
  }

  @media (max-width: 980px) {
    .grid-2,
    .grid-3 {
      grid-template-columns: 1fr;
    }
  }

  .card {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 16px 18px;
    margin-bottom: 16px;
    box-shadow: var(--shadow-sm);
  }

  .grid-2 .card,
  .grid-3 .card {
    margin-bottom: 0;
  }

  .card-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    margin-bottom: 12px;
    flex-wrap: wrap;
  }
  .card-head h2,
  .card-head h3 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
    color: var(--text);
  }

  .kv-list {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: 10px 16px;
  }
  .kv-list > div {
    display: flex;
    flex-direction: column;
    gap: 2px;
    background: var(--surface-subtle);
    border: 1px solid var(--border);
    border-radius: 7px;
    padding: 8px 10px;
  }
  .kv-list .k {
    font-size: 12px;
    color: var(--muted);
  }
  .kv-list .v {
    font-size: 13px;
    color: var(--text);
    word-break: break-all;
  }

  .toolbar {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 12px;
    flex-wrap: wrap;
  }
  .toolbar input[type="search"],
  .toolbar input[type="text"] {
    flex: 1;
    min-width: 220px;
  }
`;

export const controlStyles = css`
  .pill {
    display: inline-flex;
    align-items: center;
    font-size: 12px;
    font-weight: 500;
    padding: 2px 9px;
    border-radius: 999px;
    background: #f1f5f9;
    color: var(--text-secondary);
    border: 1px solid var(--border);
    white-space: nowrap;
  }
  .pill.ok {
    background: var(--ok-soft);
    color: var(--ok);
    border-color: #bbf7d0;
  }
  .pill.warn {
    background: var(--warn-soft);
    color: var(--warn);
    border-color: #fde68a;
  }
  .pill.err {
    background: var(--err-soft);
    color: var(--err);
    border-color: #fecaca;
  }
  .pill.accent {
    background: var(--accent-soft);
    color: var(--accent);
    border-color: #bfdbfe;
  }

  .btn {
    background: var(--accent);
    color: #ffffff;
    border: 1px solid var(--accent);
    padding: 6px 13px;
    border-radius: 7px;
    cursor: pointer;
    font-size: 13px;
    font-weight: 500;
    font-family: inherit;
    display: inline-flex;
    align-items: center;
    gap: 5px;
    transition: background 0.15s, border-color 0.15s;
  }
  .btn:hover {
    background: var(--accent-hover);
    border-color: var(--accent-hover);
    text-decoration: none;
  }
  .btn:disabled {
    opacity: 0.55;
    cursor: not-allowed;
  }
  .btn.secondary {
    background: var(--surface);
    color: var(--text);
    border-color: var(--border-strong);
  }
  .btn.secondary:hover {
    background: var(--surface-subtle);
  }
  .btn.danger {
    background: var(--err-soft);
    color: var(--err);
    border-color: #fecaca;
  }
  .btn.danger:hover {
    background: #fee2e2;
  }
  .btn.sm {
    padding: 4px 9px;
    font-size: 12px;
  }
  .btn-group {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
    align-items: center;
  }

  input[type="text"],
  input[type="search"],
  input[type="password"],
  input[type="number"],
  select,
  textarea {
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border-strong);
    border-radius: 7px;
    padding: 6px 10px;
    font-size: 13px;
    font-family: inherit;
  }
  input:focus,
  select:focus,
  textarea:focus {
    outline: none;
    border-color: var(--accent);
    box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.12);
  }
  input::placeholder,
  textarea::placeholder {
    color: var(--muted);
    opacity: 0.72;
  }

  .checkbox {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 13px;
    color: var(--text);
    cursor: pointer;
    user-select: none;
  }

  .ip-link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 13px;
    font-weight: 600;
    cursor: pointer;
    text-align: left;
  }
  .ip-link:hover {
    text-decoration: underline;
  }

  .sub-line {
    font-size: 12px;
    color: var(--muted);
    margin-top: 2px;
    word-break: break-word;
  }

  .filter-badge {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    background: var(--accent-soft);
    color: var(--accent);
    border: 1px solid #bfdbfe;
    border-radius: 999px;
    padding: 3px 10px;
    font-size: 12px;
  }
  .filter-badge button {
    border: none;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-weight: 700;
    padding: 0 2px;
    font-family: inherit;
  }

  .btn-subtabs {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    flex-wrap: wrap;
    border-bottom: 1px solid var(--border);
    padding-bottom: 8px;
  }
  .btn-subtab-group {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .btn-subtab {
    border: 1px solid var(--border);
    background: var(--surface);
    color: var(--text-secondary);
    padding: 4px 10px;
    border-radius: 6px;
    font-size: 12px;
    font-weight: 500;
    font-family: inherit;
    cursor: pointer;
  }
  .btn-subtab.active {
    background: var(--accent-soft);
    color: var(--accent);
    border-color: #bfdbfe;
  }

  .modal-actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 14px;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .field label {
    font-size: 12px;
    font-weight: 500;
    color: var(--text-secondary);
  }
  .field textarea {
    min-height: 84px;
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-size: 12px;
  }
`;

export const tableStyles = css`
  .table-wrap {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow-x: auto;
    box-shadow: var(--shadow-sm);
  }
  .table-wrap.flat {
    box-shadow: none;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
  }
  th,
  td {
    padding: 10px 12px;
    border-bottom: 1px solid var(--border);
    text-align: left;
    vertical-align: top;
  }
  th {
    background: var(--surface-subtle);
    color: var(--text-secondary);
    font-weight: 600;
    font-size: 12px;
    white-space: nowrap;
  }
  tbody tr:hover {
    background: #f8fafc;
  }
  tbody tr:last-child td {
    border-bottom: none;
  }

  .progress-wrap {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 4px;
  }
  .progress-bar {
    width: 80px;
    height: 6px;
    background: #e2e8f0;
    border-radius: 999px;
    overflow: hidden;
    flex-shrink: 0;
  }
  .progress-fill {
    height: 100%;
    background: var(--accent);
    border-radius: 999px;
  }
  .progress-fill.ok {
    background: var(--ok);
  }
`;
