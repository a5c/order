import { useEffect, useState } from "react";
import { ago, api, type DatasetView, type Device } from "./api";

export function Overview() {
  const [devices, setDevices] = useState<Device[]>([]);
  const [datasets, setDatasets] = useState<DatasetView[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    let stop = false;
    async function load() {
      try {
        const [d, s] = await Promise.all([
          api<{ devices: Device[] }>("/api/v1/devices"),
          api<{ datasets: DatasetView[] }>("/api/v1/datasets"),
        ]);
        if (!stop) {
          setDevices(d.devices);
          setDatasets(s.datasets);
        }
      } catch (err) {
        if (!stop) setError(err instanceof Error ? err.message : "load failed");
      }
    }
    load();
    const t = setInterval(load, 20000);
    return () => { stop = true; clearInterval(t); };
  }, []);

  const warnings = devices.flatMap((d) => (d.warnings || []).map((w) => ({ device: d, w })));
  const full = datasets.filter((d) => d.grade.code === "3-2-1").length;

  return (
    <>
      <h1>Overview</h1>
      {error && <div className="msg negative">{error}</div>}
      <div className="stats">
        <div className="stat"><div className="n">{devices.length}</div><div className="l">Devices</div></div>
        <div className="stat"><div className="n">{datasets.length}</div><div className="l">Datasets</div></div>
        <div className="stat"><div className="n">{full}</div><div className="l">Meet 3-2-1</div></div>
        <div className="stat"><div className="n">{warnings.length}</div><div className="l">Date warnings</div></div>
      </div>
      <section className="segment">
        <h2>Warranty and insurance</h2>
        {warnings.length === 0 && <p className="muted">Nothing ends in the next 30 days.</p>}
        {warnings.length > 0 && (
          <table>
            <thead><tr><th>Device</th><th>Item</th><th>Status</th><th>Date</th></tr></thead>
            <tbody>
              {warnings.map(({ device, w }) => (
                <tr key={device.id + w.kind}>
                  <td><a href={`#/devices/${device.id}`}>{device.name}</a></td>
                  <td>{w.kind}</td>
                  <td><span className={w.status === "expired" ? "label red" : "label yellow"}>{w.status === "expired" ? "expired" : `${w.days}d left`}</span></td>
                  <td>{w.date}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      <section className="segment">
        <h2>Devices</h2>
        {devices.length === 0 && <p className="muted">No devices yet. <a href="#/devices/new">Add one</a> or enroll an agent.</p>}
        {devices.length > 0 && (
          <table>
            <thead><tr><th>Name</th><th>Type</th><th>Last seen</th></tr></thead>
            <tbody>
              {devices.map((d) => (
                <tr key={d.id}>
                  <td><a href={`#/devices/${d.id}`}>{d.name}</a></td>
                  <td>{d.type}</td>
                  <td>{d.agent_id ? ago(d.last_seen_at) : <span className="muted">no agent</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </>
  );
}
