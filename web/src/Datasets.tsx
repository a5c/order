import { useEffect, useState, type FormEvent } from "react";
import { api, bytes, type DatasetView, type Device, type Repository } from "./api";

function gradeClass(code: string): string {
  if (code === "3-2-1") return "label green";
  if (code === "partial") return "label yellow";
  if (code === "at-risk") return "label orange";
  return "label red";
}

function jobClass(status: string): string {
  if (status === "succeeded") return "label green";
  if (status === "failed") return "label red";
  if (status === "running") return "label blue";
  return "label yellow";
}

export function DatasetsPage({ destructive }: { destructive: boolean }) {
  const [views, setViews] = useState<DatasetView[]>([]);
  const [devices, setDevices] = useState<Device[]>([]);
  const [repos, setRepos] = useState<Repository[]>([]);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [deviceID, setDeviceID] = useState("");
  const [path, setPath] = useState("");
  const [importance, setImportance] = useState("normal");

  async function load() {
    const [d, s, r] = await Promise.all([
      api<{ devices: Device[] }>("/api/v1/devices"),
      api<{ datasets: DatasetView[] }>("/api/v1/datasets"),
      api<{ repositories: Repository[] }>("/api/v1/repositories"),
    ]);
    setDevices(d.devices);
    setViews(s.datasets);
    setRepos(r.repositories);
    setDeviceID((prev) => prev || d.devices[0]?.id || "");
  }

  useEffect(() => {
    let stop = false;
    const tick = () => {
      load().catch((err: Error) => { if (!stop) setError(err.message); });
    };
    tick();
    const t = setInterval(tick, 3000);
    return () => { stop = true; clearInterval(t); };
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
      <p className="muted">A dataset is a folder on an enrolled device. Point it at a repository, then Back up now. The agent runs Kopia. Cloud, cold-drive, and archive copies still count as offsite. A successful backup records a backup copy; a successful verify sets its last-verified date.</p>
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
        <DatasetCard key={v.dataset.id} view={v} repos={repos} destructive={destructive} onChange={load} onError={setError} />
      ))}
      {views.length === 0 && <div className="segment"><p className="muted">No datasets yet.</p></div>}
    </>
  );
}

function DatasetCard({ view, repos, destructive, onChange, onError }: {
  view: DatasetView;
  repos: Repository[];
  destructive: boolean;
  onChange: () => Promise<void>;
  onError: (msg: string) => void;
}) {
  const [repoID, setRepoID] = useState(view.dataset.repository_id || "");
  const [when, setWhen] = useState(view.dataset.backup_time || "");
  const [kind, setKind] = useState("backup");
  const [location, setLocation] = useState("");
  const [verified, setVerified] = useState("");
  const [target, setTarget] = useState("");
  const job = view.jobs?.[0];

  useEffect(() => {
    setRepoID(view.dataset.repository_id || "");
    setWhen(view.dataset.backup_time || "");
  }, [view.dataset.repository_id, view.dataset.backup_time]);

  async function saveTarget(e: FormEvent) {
    e.preventDefault();
    try {
      await api(`/api/v1/datasets/${view.dataset.id}`, {
        method: "PUT",
        body: JSON.stringify({ ...view.dataset, repository_id: repoID, backup_time: when }),
      });
      await onChange();
    } catch (err) {
      onError(err instanceof Error ? err.message : "save failed");
    }
  }

  async function act(path: string, body?: object) {
    try {
      await api(`/api/v1/datasets/${view.dataset.id}/${path}`, {
        method: "POST",
        body: body ? JSON.stringify(body) : undefined,
      });
      await onChange();
    } catch (err) {
      onError(err instanceof Error ? err.message : "request failed");
    }
  }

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
        {job && <span className={jobClass(job.status)}>{job.kind} {job.status}</span>}
      </div>
      <p className="muted">{view.dataset.path}<br />{view.grade.summary}</p>
      <form onSubmit={saveTarget} className="grid">
        <label className="field">Repository
          <select value={repoID} onChange={(e) => setRepoID(e.target.value)}>
            <option value="">None</option>
            {repos.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
          </select>
        </label>
        <label className="field">Daily backup time
          <span className="hint">Local time on the controller. Leave empty for manual only.</span>
          <input type="time" value={when} onChange={(e) => setWhen(e.target.value)} />
        </label>
        <div className="actions">
          <button className="btn" type="submit">Save target</button>
          <button className="btn primary" type="button" onClick={() => act("backup")}>Back up now</button>
        </div>
      </form>
      {job && (
        <div>
          {job.kind === "backup" && <p className="muted">{job.progress_files || 0} files hashed, {bytes(job.progress_bytes || 0)} uploaded</p>}
          {job.error && <div className="msg negative">{job.error}</div>}
          {job.log && <pre className="log">{job.log}</pre>}
        </div>
      )}
      <h2>Recovery points</h2>
      {(view.snapshots || []).length === 0 && <p className="muted">No snapshots yet.</p>}
      {(view.snapshots || []).length > 0 && (
        <table>
          <thead><tr><th>When</th><th>Files</th><th>Size</th><th>Verified</th><th></th></tr></thead>
          <tbody>
            {view.snapshots.map((sn) => (
              <tr key={sn.id}>
                <td>{sn.created_at.replace("T", " ").slice(0, 19)}</td>
                <td>{sn.file_count}</td>
                <td>{bytes(sn.size_bytes)}</td>
                <td>{sn.verified_at ? sn.verified_at.slice(0, 10) : "—"}</td>
                <td><button className="btn link" type="button" onClick={() => act("verify", { snapshot_id: sn.engine_snapshot_id })}>Verify</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {(view.snapshots || []).length > 0 && (
        <form className="grid" onSubmit={(e) => {
          e.preventDefault();
          const id = view.snapshots[0].engine_snapshot_id;
          act("restore", { snapshot_id: id, restore_path: target });
        }}>
          <label className="field span2">Restore newest snapshot to an empty folder
            <span className="hint">A folder that already has files is refused.</span>
            <input value={target} onChange={(e) => setTarget(e.target.value)} placeholder="D:\Restore\photos" required />
          </label>
          <div className="actions"><button className="btn" type="submit">Restore</button></div>
        </form>
      )}
      <h2>Recorded copies</h2>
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
