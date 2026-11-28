import { useState } from "react";
import { api, type Meta } from "./api";

export function SettingsPage({ meta, onChange }: { meta: Meta; onChange: () => Promise<void> }) {
  const [enabled, setEnabled] = useState(meta.destructive_operations_enabled);
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");

  async function save() {
    setError("");
    setSaved("");
    if (enabled && !meta.destructive_operations_enabled && !confirm) {
      setError("Confirm that you understand deletes are permanent.");
      return;
    }
    try {
      await api("/api/v1/settings", {
        method: "PUT",
        body: JSON.stringify({ destructive_operations_enabled: enabled }),
      });
      setSaved(enabled ? "Destructive operations are on." : "Destructive operations are off.");
      setConfirm(false);
      await onChange();
    } catch (err) {
      setError(err instanceof Error ? err.message : "save failed");
    }
  }

  return (
    <>
      <h1>Settings</h1>
      <section className="segment">
        <h2>This controller</h2>
        <dl className="kv">
          <dt>Version</dt><dd>{meta.version}</dd>
          <dt>Role</dt><dd>{meta.role}</dd>
          <dt>Controller id</dt><dd><code>{meta.controller_id}</code></dd>
          <dt>Listener</dt><dd>{meta.tls ? "HTTPS (self-signed on first run)" : "HTTP, loopback only"}</dd>
          <dt>Secondary sync</dt><dd>Not built yet. Rows already carry an origin controller and an append-only change log.</dd>
        </dl>
      </section>
      <section className="segment">
        <h2>Destructive operations</h2>
        <p>Deletes of devices, datasets, and copies are refused unless you turn this on. The default is off. There is no authentication bypass.</p>
        {error && <div className="msg negative">{error}</div>}
        {saved && <div className="msg positive">{saved}</div>}
        <label className="check">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} /> Allow destructive operations on this primary controller
        </label>
        {enabled && !meta.destructive_operations_enabled && (
          <label className="check">
            <input type="checkbox" checked={confirm} onChange={(e) => setConfirm(e.target.checked)} /> I understand deletes are permanent
          </label>
        )}
        <div className="actions"><button className="btn primary" onClick={save}>Save</button></div>
      </section>
      <section className="segment">
        <h2>API</h2>
        <p>OpenAPI document: <a href="/api/v1/openapi.yaml">/api/v1/openapi.yaml</a></p>
      </section>
    </>
  );
}
