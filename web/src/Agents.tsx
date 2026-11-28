import { useEffect, useState, type FormEvent } from "react";
import { ago, api, type Agent } from "./api";

export function AgentsPage() {
  const [agents, setAgents] = useState<Agent[]>([]);
  const [label, setLabel] = useState("this-pc");
  const [ttl, setTtl] = useState(168);
  const [issued, setIssued] = useState("");
  const [error, setError] = useState("");

  async function load() {
    const r = await api<{ agents: Agent[] }>("/api/v1/agents");
    setAgents(r.agents);
  }
  useEffect(() => { load().catch((err: Error) => setError(err.message)); }, []);

  async function create(e: FormEvent) {
    e.preventDefault();
    setError("");
    try {
      const tok = await api<{ token: string }>("/api/v1/enrollment-tokens", {
        method: "POST",
        body: JSON.stringify({ label, ttl_hours: ttl }),
      });
      setIssued(tok.token);
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "failed");
    }
  }

  const origin = window.location.origin;
  return (
    <>
      <h1>Agents</h1>
      <p className="muted">An enrollment token is single-use. The agent stores its own credential and then reports telemetry. On this machine the agent trusts the controller certificate automatically when the server is loopback.</p>
      {error && <div className="msg negative">{error}</div>}
      <form className="segment" onSubmit={create}>
        <div className="grid">
          <label className="field">Label<input value={label} onChange={(e) => setLabel(e.target.value)} /></label>
          <label className="field">Lifetime (hours)<input type="number" min={1} max={2160} value={ttl} onChange={(e) => setTtl(Number(e.target.value))} /></label>
        </div>
        <div className="actions"><button className="btn primary" type="submit">Create enrollment token</button></div>
        {issued && (
          <>
            <div className="msg warning">Copy this token now. It is not shown again.</div>
            <pre className="token">{`order-agent enroll --server ${origin} --token ${issued}\norder-agent run`}</pre>
          </>
        )}
      </form>
      <section className="segment">
        <h2>Enrolled</h2>
        {agents.length === 0 && <p className="muted">No agents yet.</p>}
        {agents.length > 0 && (
          <table>
            <thead><tr><th>Hostname</th><th>OS</th><th>Serial</th><th>Last seen</th><th>Device</th></tr></thead>
            <tbody>
              {agents.map((a) => (
                <tr key={a.id}>
                  <td>{a.hostname}</td>
                  <td>{a.os || "—"}</td>
                  <td>{a.serial_number || "—"}</td>
                  <td>{ago(a.last_seen_at)}</td>
                  <td>{a.device_id ? <a href={`#/devices/${a.device_id}`}>linked</a> : "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </>
  );
}
