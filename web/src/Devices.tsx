import { useEffect, useState, type FormEvent } from "react";
import { ago, api, bytes, emptyDevice, uptime, type Device, type Identifier, type Telemetry } from "./api";

export function DeviceList() {
  const [devices, setDevices] = useState<Device[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    api<{ devices: Device[] }>("/api/v1/devices").then((r) => setDevices(r.devices)).catch((err: Error) => setError(err.message));
  }, []);
  return (
    <>
      <div className="row">
        <h1>Devices</h1>
        <a className="btn primary" href="#/devices/new">Add device</a>
      </div>
      {error && <div className="msg negative">{error}</div>}
      <div className="segment">
        {devices.length === 0 && <p className="muted">The registry is empty.</p>}
        {devices.length > 0 && (
          <table>
            <thead><tr><th>Name</th><th>Type</th><th>Serial</th><th>Last seen</th><th>Coverage dates</th></tr></thead>
            <tbody>
              {devices.map((d) => (
                <tr key={d.id}>
                  <td><a href={`#/devices/${d.id}`}>{d.name}</a><div className="muted">{[d.manufacturer, d.model].filter(Boolean).join(" ")}</div></td>
                  <td>{d.type}</td>
                  <td>{d.serial_number || <span className="muted">—</span>}</td>
                  <td>{d.agent_id ? ago(d.last_seen_at) : <span className="muted">no agent</span>}</td>
                  <td>{(d.warnings || []).map((w) => (
                    <span key={w.kind} className={w.status === "expired" ? "label red" : "label yellow"}>
                      {w.kind} {w.status === "expired" ? "expired" : `${w.days}d`}
                    </span>
                  ))}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
}

type Draft = typeof emptyDevice;

function fromDevice(d: Device): Draft {
  return {
    name: d.name,
    type: d.type,
    manufacturer: d.manufacturer,
    model: d.model,
    serial_number: d.serial_number,
    imei: d.imei,
    mac_addresses: d.mac_addresses || [],
    other_identifiers: d.other_identifiers || [],
    purchase_date: d.purchase_date,
    price: d.price,
    currency: d.currency,
    vendor: d.vendor,
    warranty_end: d.warranty_end,
    insurance_provider: d.insurance_provider,
    policy_number: d.policy_number,
    insurance_end: d.insurance_end,
    notes: d.notes,
  };
}

export function DeviceForm({ id }: { id?: string }) {
  const [draft, setDraft] = useState<Draft>(emptyDevice);
  const [macs, setMacs] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!id) return;
    api<{ device: Device }>(`/api/v1/devices/${id}`).then((r) => {
      setDraft(fromDevice(r.device));
      setMacs((r.device.mac_addresses || []).join(", "));
    }).catch((err: Error) => setError(err.message));
  }, [id]);

  function set<K extends keyof Draft>(key: K, value: Draft[K]) {
    setDraft((d) => ({ ...d, [key]: value }));
  }

  function setIdent(i: number, key: keyof Identifier, value: string) {
    setDraft((d) => {
      const next = d.other_identifiers.map((row, idx) => idx === i ? { ...row, [key]: value } : row);
      return { ...d, other_identifiers: next };
    });
  }

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    const body = {
      ...draft,
      mac_addresses: macs.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean),
      other_identifiers: draft.other_identifiers.filter((row) => row.name || row.value),
    };
    try {
      const saved = id
        ? await api<Device>(`/api/v1/devices/${id}`, { method: "PUT", body: JSON.stringify(body) })
        : await api<Device>("/api/v1/devices", { method: "POST", body: JSON.stringify(body) });
      window.location.hash = `#/devices/${saved.id}`;
    } catch (err) {
      setError(err instanceof Error ? err.message : "save failed");
      setBusy(false);
    }
  }

  return (
    <>
      <h1>{id ? "Edit device" : "New device"}</h1>
      {error && <div className="msg negative">{error}</div>}
      <form className="segment" onSubmit={submit}>
        <div className="grid">
          <label className="field">Name<input value={draft.name} onChange={(e) => set("name", e.target.value)} required /></label>
          <label className="field">Type
            <select value={draft.type} onChange={(e) => set("type", e.target.value)}>
              {["pc", "laptop", "phone", "tablet", "nas", "server", "vm", "network", "other"].map((t) => <option key={t}>{t}</option>)}
            </select>
          </label>
          <label className="field">Manufacturer<input value={draft.manufacturer} onChange={(e) => set("manufacturer", e.target.value)} /></label>
          <label className="field">Model<input value={draft.model} onChange={(e) => set("model", e.target.value)} /></label>
          <label className="field">Serial number<input value={draft.serial_number} onChange={(e) => set("serial_number", e.target.value)} /></label>
          <label className="field">IMEI<input value={draft.imei} onChange={(e) => set("imei", e.target.value)} /></label>
          <label className="field span2">MAC addresses<span className="hint">Comma-separated</span>
            <input value={macs} onChange={(e) => setMacs(e.target.value)} placeholder="aa:bb:cc:dd:ee:ff" />
          </label>
          <label className="field">Purchase date<input type="date" value={draft.purchase_date} onChange={(e) => set("purchase_date", e.target.value)} /></label>
          <label className="field">Vendor<input value={draft.vendor} onChange={(e) => set("vendor", e.target.value)} /></label>
          <label className="field">Price<input value={draft.price} onChange={(e) => set("price", e.target.value)} placeholder="1299.00" /></label>
          <label className="field">Currency<input value={draft.currency} onChange={(e) => set("currency", e.target.value)} placeholder="USD" maxLength={3} /></label>
          <label className="field">Warranty end<input type="date" value={draft.warranty_end} onChange={(e) => set("warranty_end", e.target.value)} /></label>
          <label className="field">Insurance end<input type="date" value={draft.insurance_end} onChange={(e) => set("insurance_end", e.target.value)} /></label>
          <label className="field">Insurance provider<input value={draft.insurance_provider} onChange={(e) => set("insurance_provider", e.target.value)} /></label>
          <label className="field">Policy number<span className="hint">Plain text or secret://name</span>
            <input value={draft.policy_number} onChange={(e) => set("policy_number", e.target.value)} />
          </label>
          <label className="field span2">Notes<textarea value={draft.notes} onChange={(e) => set("notes", e.target.value)} /></label>
        </div>
        <h2>Other identifiers</h2>
        {draft.other_identifiers.map((row, i) => (
          <div className="grid" key={i}>
            <label className="field">Name<input value={row.name} onChange={(e) => setIdent(i, "name", e.target.value)} /></label>
            <label className="field">Value<input value={row.value} onChange={(e) => setIdent(i, "value", e.target.value)} /></label>
          </div>
        ))}
        <button type="button" className="btn" onClick={() => set("other_identifiers", [...draft.other_identifiers, { name: "", value: "" }])}>Add identifier</button>
        <div className="actions">
          <button className="btn primary" disabled={busy} type="submit">Save</button>
          <a className="btn" href={id ? `#/devices/${id}` : "#/devices"}>Cancel</a>
        </div>
      </form>
    </>
  );
}

export function DeviceDetail({ id, destructive }: { id: string; destructive: boolean }) {
  const [device, setDevice] = useState<Device | null>(null);
  const [telemetry, setTelemetry] = useState<Telemetry | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let stop = false;
    async function load() {
      try {
        const r = await api<{ device: Device; telemetry: Telemetry | null }>(`/api/v1/devices/${id}`);
        if (!stop) {
          setDevice(r.device);
          setTelemetry(r.telemetry);
        }
      } catch (err) {
        if (!stop) setError(err instanceof Error ? err.message : "load failed");
      }
    }
    load();
    const t = setInterval(load, 10000);
    return () => { stop = true; clearInterval(t); };
  }, [id]);

  async function remove() {
    if (!confirm("Delete this device?")) return;
    try {
      await api(`/api/v1/devices/${id}`, { method: "DELETE" });
      window.location.hash = "#/devices";
    } catch (err) {
      setError(err instanceof Error ? err.message : "delete failed");
    }
  }

  if (!device) return error ? <div className="msg negative">{error}</div> : <p className="muted">Loading…</p>;
  const t = telemetry;
  return (
    <>
      <div className="row">
        <h1>{device.name}</h1>
        <span className="label blue">{device.type}</span>
        {(device.warnings || []).map((w) => (
          <span key={w.kind} className={w.status === "expired" ? "label red" : "label yellow"}>
            {w.kind} {w.status === "expired" ? "expired" : `ends in ${w.days}d`}
          </span>
        ))}
      </div>
      {error && <div className="msg negative">{error}</div>}
      <section className="segment">
        <h2>Registry</h2>
        <dl className="kv">
          <dt>Manufacturer</dt><dd>{device.manufacturer || "—"}</dd>
          <dt>Model</dt><dd>{device.model || "—"}</dd>
          <dt>Serial</dt><dd>{device.serial_number || "—"}</dd>
          <dt>IMEI</dt><dd>{device.imei || "—"}</dd>
          <dt>MAC addresses</dt><dd>{(device.mac_addresses || []).join(", ") || "—"}</dd>
          <dt>Other identifiers</dt><dd>{(device.other_identifiers || []).map((i) => `${i.name}: ${i.value}`).join("; ") || "—"}</dd>
          <dt>Purchased</dt><dd>{[device.purchase_date, device.price && `${device.price} ${device.currency}`, device.vendor].filter(Boolean).join(" · ") || "—"}</dd>
          <dt>Warranty end</dt><dd>{device.warranty_end || "—"}</dd>
          <dt>Insurance</dt><dd>{[device.insurance_provider, device.policy_number, device.insurance_end].filter(Boolean).join(" · ") || "—"}</dd>
          <dt>Last seen</dt><dd>{device.agent_id ? `${ago(device.last_seen_at)} (${device.last_seen_at || ""})` : "no agent linked"}</dd>
          <dt>Notes</dt><dd>{device.notes || "—"}</dd>
        </dl>
        <div className="actions">
          <a className="btn" href={`#/devices/${id}/edit`}>Edit</a>
          <button className="btn red" disabled={!destructive} onClick={remove} title={destructive ? "" : "Destructive operations are disabled"}>Delete</button>
        </div>
        {!destructive && <p className="muted">Delete stays off until you enable destructive operations in Settings.</p>}
      </section>
      <section className="segment">
        <h2>Telemetry</h2>
        {!t && <p className="muted">No report yet. Enroll <code>order-agent</code> and let it run.</p>}
        {t && (
          <>
            <dl className="kv">
              <dt>Hostname</dt><dd>{t.hostname}</dd>
              <dt>OS</dt><dd>{[t.os, t.platform, t.platform_version].filter(Boolean).join(" · ")}</dd>
              <dt>Kernel</dt><dd>{t.kernel_version || "—"}</dd>
              <dt>Uptime</dt><dd>{uptime(t.uptime_seconds || 0)}</dd>
              <dt>BIOS serial</dt><dd>{t.serial_available ? t.serial_number : <span className="label grey">unavailable</span>}</dd>
              <dt>Battery</dt><dd>{t.battery?.available ? `${t.battery.percent}% · ${t.battery.state}` : <span className="label grey">unavailable</span>}</dd>
              <dt>Temperatures</dt><dd>{t.temperatures_available ? t.temperatures.map((x) => `${x.sensor} ${x.celsius.toFixed(1)}°C`).join(", ") : <span className="label grey">unavailable</span>}</dd>
              <dt>Collected</dt><dd>{ago(t.collected_at)}</dd>
            </dl>
            <h2>Interfaces</h2>
            <table>
              <thead><tr><th>Name</th><th>State</th><th>MAC</th><th>Addresses</th><th>Gateway</th><th>DNS</th><th>MTU</th></tr></thead>
              <tbody>
                {(t.interfaces || []).map((n) => (
                  <tr key={n.name}>
                    <td>{n.name}</td>
                    <td>{n.up ? "up" : "down"}</td>
                    <td>{n.mac || "—"}</td>
                    <td>{[...(n.ipv4 || []), ...(n.ipv6 || [])].join(", ") || "—"}</td>
                    <td>{n.gateway || "—"}</td>
                    <td>{(n.dns || []).join(", ") || "—"}</td>
                    <td>{n.mtu}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <h2>Disks</h2>
            <table>
              <thead><tr><th>Mount</th><th>Device</th><th>Type</th><th>Used</th><th>Free</th><th>Total</th></tr></thead>
              <tbody>
                {(t.disks || []).map((d) => (
                  <tr key={d.mountpoint + d.device}>
                    <td>{d.mountpoint}</td>
                    <td>{d.device}</td>
                    <td>{d.fstype}</td>
                    <td>{d.available ? bytes(d.used_bytes) : <span className="label grey">unavailable</span>}</td>
                    <td>{d.available ? bytes(d.free_bytes) : "—"}</td>
                    <td>{d.available ? bytes(d.total_bytes) : "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </>
        )}
      </section>
    </>
  );
}
