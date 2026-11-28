import { useCallback, useEffect, useState, type FormEvent } from "react";
import { api, ApiError, type Meta } from "./api";
import { AgentsPage } from "./Agents";
import { DatasetsPage } from "./Datasets";
import { RepositoriesPage } from "./Repositories";
import { DeviceDetail, DeviceForm, DeviceList } from "./Devices";
import { Overview } from "./Overview";
import { SettingsPage } from "./Settings";

type Route =
  | { page: "overview" }
  | { page: "devices" }
  | { page: "device-new" }
  | { page: "device"; id: string }
  | { page: "device-edit"; id: string }
  | { page: "datasets" }
  | { page: "repositories" }
  | { page: "agents" }
  | { page: "settings" };

function parseHash(): Route {
  const h = (window.location.hash || "#/").replace(/^#/, "");
  const parts = h.split("/").filter(Boolean);
  if (parts[0] === "devices" && parts[1] === "new") return { page: "device-new" };
  if (parts[0] === "devices" && parts[1] && parts[2] === "edit") return { page: "device-edit", id: parts[1] };
  if (parts[0] === "devices" && parts[1]) return { page: "device", id: parts[1] };
  if (parts[0] === "devices") return { page: "devices" };
  if (parts[0] === "datasets") return { page: "datasets" };
  if (parts[0] === "repositories") return { page: "repositories" };
  if (parts[0] === "agents") return { page: "agents" };
  if (parts[0] === "settings") return { page: "settings" };
  return { page: "overview" };
}

export function App() {
  const [meta, setMeta] = useState<Meta | null>(null);
  const [me, setMe] = useState<string | null>(null);
  const [route, setRoute] = useState<Route>(parseHash());
  const [error, setError] = useState("");

  const boot = useCallback(async () => {
    const m = await api<Meta>("/api/v1/meta");
    setMeta(m);
    if (!m.setup_required) {
      try {
        const u = await api<{ username: string }>("/api/v1/me");
        setMe(u.username);
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) setMe(null);
        else throw err;
      }
    } else {
      setMe(null);
    }
  }, []);

  useEffect(() => {
    boot().catch((err: Error) => setError(err.message));
    const onHash = () => setRoute(parseHash());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, [boot]);

  async function logout() {
    await api("/api/v1/logout", { method: "POST" });
    setMe(null);
    window.location.hash = "#/";
  }

  if (error) {
    return <div className="page"><div className="msg negative">{error}</div></div>;
  }
  if (!meta) return <div className="page"><p className="muted">Loading…</p></div>;
  if (meta.setup_required) {
    return <Auth mode="setup" onDone={async (username) => { setMe(username); setMeta({ ...meta, setup_required: false }); }} />;
  }
  if (!me) return <Auth mode="login" onDone={(username) => setMe(username)} />;

  return (
    <>
      <nav className="menu">
        <a className="brand" href="#/">Order</a>
        <a className={route.page === "overview" ? "active" : ""} href="#/">Overview</a>
        <a className={route.page.startsWith("device") ? "active" : ""} href="#/devices">Devices</a>
        <a className={route.page === "datasets" ? "active" : ""} href="#/datasets">Datasets</a>
        <a className={route.page === "repositories" ? "active" : ""} href="#/repositories">Repositories</a>
        <a className={route.page === "agents" ? "active" : ""} href="#/agents">Agents</a>
        <a className={route.page === "settings" ? "active" : ""} href="#/settings">Settings</a>
        <span className="spacer" />
        <span className="who">{me}</span>
        <button className="btn" onClick={() => logout().catch((err: Error) => setError(err.message))}>Log out</button>
      </nav>
      <main className="page">
        {route.page === "overview" && <Overview />}
        {route.page === "devices" && <DeviceList />}
        {route.page === "device-new" && <DeviceForm />}
        {route.page === "device-edit" && <DeviceForm id={route.id} />}
        {route.page === "device" && <DeviceDetail id={route.id} destructive={meta.destructive_operations_enabled} />}
        {route.page === "datasets" && <DatasetsPage destructive={meta.destructive_operations_enabled} />}
        {route.page === "repositories" && <RepositoriesPage />}
        {route.page === "agents" && <AgentsPage />}
        {route.page === "settings" && <SettingsPage meta={meta} onChange={boot} />}
      </main>
    </>
  );
}

function Auth({ mode, onDone }: { mode: "setup" | "login"; onDone: (username: string) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const path = mode === "setup" ? "/api/v1/setup" : "/api/v1/login";
      const res = await api<{ username: string }>(path, {
        method: "POST",
        body: JSON.stringify({ username, password }),
      });
      onDone(res.username);
    } catch (err) {
      setError(err instanceof Error ? err.message : "request failed");
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="page">
      <form className="auth segment" onSubmit={submit}>
        <h1>Order</h1>
        <p className="muted">{mode === "setup" ? "Create the administrator for this controller." : "Sign in to this controller."}</p>
        {error && <div className="msg negative">{error}</div>}
        <label className="field">Username
          <input value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" required />
        </label>
        <div className="gap" />
        <label className="field">Password
          <span className="hint">At least 10 characters. This is stored as a bcrypt hash.</span>
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete={mode === "setup" ? "new-password" : "current-password"} required />
        </label>
        <div className="actions">
          <button className="btn primary" disabled={busy} type="submit">{mode === "setup" ? "Create admin" : "Log in"}</button>
        </div>
      </form>
    </div>
  );
}
