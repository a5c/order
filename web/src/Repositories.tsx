import { useEffect, useState, type FormEvent } from "react";
import { api, type Repository } from "./api";

export function RepositoriesPage() {
  const [repos, setRepos] = useState<Repository[]>([]);
  const [name, setName] = useState("");
  const [path, setPath] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [saved, setSaved] = useState("");

  async function load() {
    const r = await api<{ repositories: Repository[] }>("/api/v1/repositories");
    setRepos(r.repositories);
  }
  useEffect(() => { load().catch((err: Error) => setError(err.message)); }, []);

  async function create(e: FormEvent) {
    e.preventDefault();
    setError("");
    setSaved("");
    try {
      await api("/api/v1/repositories", {
        method: "POST",
        body: JSON.stringify({ name, path, password }),
      });
      setName("");
      setPath("");
      setPassword("");
      setSaved("Repository saved. The password is in the age vault. The agent creates the Kopia repository on the first backup.");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "save failed");
    }
  }

  return (
    <>
      <h1>Repositories</h1>
      <p className="muted">A repository is a Kopia filesystem folder the enrolled PC can write: a local disk, an external drive, or a UNC path such as \\nas\backups\order. SFTP is not in this version. The password is stored as secret:// in the age vault and is sent to the agent only when it claims a job.</p>
      {error && <div className="msg negative">{error}</div>}
      {saved && <div className="msg positive">{saved}</div>}
      <form className="segment" onSubmit={create}>
        <h2>New filesystem repository</h2>
        <div className="grid">
          <label className="field">Name<input value={name} onChange={(e) => setName(e.target.value)} required /></label>
          <label className="field">Folder path<input value={path} onChange={(e) => setPath(e.target.value)} placeholder="D:\Backups\order or \\nas\share\order" required /></label>
          <label className="field span2">Password
            <span className="hint">At least 10 characters. Kopia uses this to encrypt the repository.</span>
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" required />
          </label>
        </div>
        <div className="actions"><button className="btn primary" type="submit">Save repository</button></div>
      </form>
      <section className="segment">
        <h2>Saved</h2>
        {repos.length === 0 && <p className="muted">No repositories yet.</p>}
        {repos.length > 0 && (
          <table>
            <thead><tr><th>Name</th><th>Kind</th><th>Path</th><th>Password</th></tr></thead>
            <tbody>
              {repos.map((r) => (
                <tr key={r.id}>
                  <td>{r.name}</td>
                  <td>{r.kind}</td>
                  <td>{r.path}</td>
                  <td><code>{r.password_ref}</code></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </>
  );
}
