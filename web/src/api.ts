export type Warning = { kind: string; status: string; days: number; date: string };
export type Identifier = { name: string; value: string };

export type Device = {
  id: string;
  name: string;
  type: string;
  manufacturer: string;
  model: string;
  serial_number: string;
  imei: string;
  mac_addresses: string[];
  other_identifiers: Identifier[];
  purchase_date: string;
  price: string;
  currency: string;
  vendor: string;
  warranty_end: string;
  insurance_provider: string;
  policy_number: string;
  insurance_end: string;
  notes: string;
  created_at: string;
  updated_at: string;
  agent_id?: string;
  last_seen_at?: string;
  warnings?: Warning[];
};

export type NetIF = {
  name: string;
  mac: string;
  mtu: number;
  up: boolean;
  ipv4: string[];
  ipv6: string[];
  gateway?: string;
  dns: string[];
};

export type Disk = {
  device: string;
  mountpoint: string;
  fstype: string;
  total_bytes: number;
  used_bytes: number;
  free_bytes: number;
  available: boolean;
};

export type Telemetry = {
  hostname: string;
  os: string;
  platform: string;
  platform_version: string;
  kernel_version: string;
  uptime_seconds: number;
  serial_number: string;
  serial_available: boolean;
  interfaces: NetIF[];
  disks: Disk[];
  battery: { available: boolean; percent?: number; charging: boolean; state: string };
  temperatures: { sensor: string; celsius: number }[];
  temperatures_available: boolean;
  dns_servers: string[];
  collected_at: string;
};

export type Agent = {
  id: string;
  device_id?: string;
  hostname: string;
  os: string;
  serial_number: string;
  last_seen_at?: string;
  enrolled_at: string;
};

export type Dataset = {
  id: string;
  name: string;
  device_id: string;
  path: string;
  importance: string;
  repository_id: string;
  backup_time: string;
  created_at: string;
  updated_at: string;
};

export type Repository = {
  id: string;
  name: string;
  engine: string;
  kind: string;
  path: string;
  password_ref: string;
};

export type Snapshot = {
  id: string;
  engine_snapshot_id: string;
  file_count: number;
  size_bytes: number;
  verified_at?: string;
  created_at: string;
  source_path: string;
};

export type Job = {
  id: string;
  kind: string;
  status: string;
  progress_files: number;
  progress_bytes: number;
  error?: string;
  log?: string;
  result_snapshot_id?: string;
  created_at: string;
  finished_at?: string;
};

export type Copy = {
  id: string;
  dataset_id: string;
  kind: string;
  location: string;
  last_verified: string;
  notes: string;
};

export type Grade = {
  code: string;
  label: string;
  copies: number;
  media: number;
  offsite: number;
  summary: string;
};

export type DatasetView = {
  dataset: Dataset;
  copies: Copy[];
  grade: Grade;
  snapshots: Snapshot[];
  jobs: Job[];
};

export type Meta = {
  version: string;
  setup_required: boolean;
  tls: boolean;
  destructive_operations_enabled: boolean;
  controller_id: string;
  role: string;
};

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export async function api<T>(path: string, opts: RequestInit = {}): Promise<T> {
  const headers = new Headers(opts.headers);
  headers.set("Accept", "application/json");
  if (opts.body) headers.set("Content-Type", "application/json");
  const method = (opts.method || "GET").toUpperCase();
  if (method !== "GET" && method !== "HEAD") headers.set("X-Order-Client", "dashboard");
  const res = await fetch(path, { ...opts, headers, credentials: "same-origin" });
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) {
    const message = data && typeof data.error === "string" ? data.error : res.statusText;
    throw new ApiError(res.status, message);
  }
  return data as T;
}

export function ago(iso?: string): string {
  if (!iso) return "never";
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return `${Math.floor(s)}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function bytes(n: number): string {
  if (!n) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v >= 10 || i === 0 ? 0 : 1)} ${u[i]}`;
}

export function uptime(sec: number): string {
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

export const emptyDevice = {
  name: "",
  type: "pc",
  manufacturer: "",
  model: "",
  serial_number: "",
  imei: "",
  mac_addresses: [] as string[],
  other_identifiers: [] as Identifier[],
  purchase_date: "",
  price: "",
  currency: "",
  vendor: "",
  warranty_end: "",
  insurance_provider: "",
  policy_number: "",
  insurance_end: "",
  notes: "",
};
