import { useEffect, useState, type FormEvent } from "react";
import { api, type DatasetView, type Device } from "./api";

function gradeClass(code: string): string {
  if (code === "3-2-1") return "label green";
  if (code === "partial") return "label yellow";
  if (code === "at-risk") return "label orange";
  return "label red";
}

export function DatasetsPage({ destructive }: { destructive: boolean }) {
  const [views, setViews] = useState<DatasetView[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [deviceID, setDeviceID] = useState("");
  const [path, setPath] = useState("");
  const [importance, setImportance] = useState("normal");

  async function load() {
    const [d, s] = await Promise.all([
      api<{ devices: Device[] }>("/api/v1/devices"),
      api<{ datasets: DatasetView[] }>("/api/v1/datasets"),
    ]);
    setDevices(d.devices);
    setViews(s.datasets);
    if (!deviceID && d.devices[0]) setDeviceID(d.devices[0].id);
  }

  useEffect(() => {
    load().catch((err: Error) => setError(err.message));
  }, []);

  async function create(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      await api("/api/v1/datasets", { method: "POST", body: JSON.stringify({ name, device_id: deviceID, path, importance }) });
      setName("");
      setPath("");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "save failed");
    }
  }

  return (
    <>
      <h1>Datasets</h1>
      <p className="muted">A dataset is the live copy. Record every other copy you know about. The grade is the 3-2-1 rule: 3 copies, 2 media, 1 offsite. Cloud, cold-drive, and archive count as offsite. Backup counts as another medium on site. Nothing here starts a backup; Kopia comes later.</p>
      {error && <div className="msg negative">{error}</div>}
      <form className="segment" onSubmit={create}>
        <h2>Define a dataset</h2>
        <div className="grid">
          <label className="field">Name<input value={name} onChange={(e) => setName(e.target.value)} required /></label>
          <label className="field">Device
            <select value={deviceID} onChange={(e) => setDeviceID(e.target.value)} required>
              <option value="">Select</option>
              {devices.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
            </select>
          </label>
          <label className="field">Path<input value={path} onChange={(e) => setPath(e.target.value)} placeholder="D:\Photos or /share/photos" required /></label>
          <label className="field">Importance
            <select value={importance} onChange={(e) => setImportance(e.target.value)}>
              {["critical", "high", "normal", "low"].map((v) => <option key={v}>{v}</option>)}
            </select>
          </label>
        </div>
        <div className="actions"><button className="btn primary" type="submit">Save dataset</button></div>
      </form>
      {views.map((v) => (
        <DatasetCard key={v.dataset.id} view={v} destructive={destructive} onChange={load} onError={setError} />
      ))}
      {views.length === 0 && <div className="segment"><p className="muted">No datasets yet.</p></div>}
    </>
  );
}

function DatasetCard({ view, destructive, onChange, onError }: {
  view: DatasetView;
  destructive: boolean;
  onChange: () => Promise<void>;
  onError: (msg: string) => void;
}) {
  const [kind, setKind] = useState("backup");
  const [location, setLocation] = useState("");
  const [verified, setVerified] = useState("");

  async function addCopy(e: FormEvent) {
    e.preventDefault();
    try {
      await api(`/api/v1/datasets/${view.dataset.id}/copies`, {
        method: "POST",
        body: JSON.stringify({ kind, location, last_verified: verified }),
      });
      setLocation("");
      setVerified("");
      await onChange();
    } catch (err) {
      onError(err instanceof Error ? err.message : "copy failed");
    }
  }

  async function removeCopy(id: string) {
    try {
      await api(`/api/v1/copies/${id}`, { method: "DELETE" });
      await onChange();
    } catch (err) {
      onError(err instanceof Error ? err.message : "delete failed");
    }
  }

  async function removeDataset() {
    if (!confirm("Delete this dataset and its recorded copies?")) return;
    try {
      await api(`/api/v1/datasets/${view.dataset.id}`, { method: "DELETE" });
      await onChange();
    } catch (err) {
      onError(err instanceof Error ? err.message : "delete failed");
    }
  }

  return (
    <section className="segment">
      <div className="row">
        <h2>{view.dataset.name}</h2>
        <span className={gradeClass(view.grade.code)}>{view.grade.label}</span>
        <span className="label">{view.dataset.importance}</span>
      </div>
      <p className="muted">{view.dataset.path}<br />{view.grade.summary}</p>
      <table>
        <thead><tr><th>Kind</th><th>Location</th><th>Last verified</th><th></th></tr></thead>
        <tbody>
          <tr><td>live</td><td>{view.dataset.path}</td><td className="muted">original</td><td></td></tr>
          {view.copies.map((c) => (
            <tr key={c.id}>
              <td>{c.kind}</td>
              <td>{c.location}</td>
              <td>{c.last_verified || "—"}</td>
              <td>{destructive && <button className="btn link" onClick={() => removeCopy(c.id)}>Remove</button>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <form onSubmit={addCopy} className="grid">
        <label className="field">Kind
          <select value={kind} onChange={(e) => setKind(e.target.value)}>
            {["backup", "cloud", "cold-drive", "archive"].map((k) => <option key={k}>{k}</option>)}
          </select>
        </label>
        <label className="field">Location<input value={location} onChange={(e) => setLocation(e.target.value)} required /></label>
        <label className="field">Last verified<input type="date" value={verified} onChange={(e) => setVerified(e.target.value)} /></label>
        <div className="actions"><button className="btn" type="submit">Record copy</button></div>
      </form>
      <button className="btn red" disabled={!destructive} onClick={removeDataset}>Delete dataset</button>
    </section>
  );
}
