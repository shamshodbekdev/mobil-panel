export interface Account {
  id: string;
  plan_code: string;
  domain: string;
  free_subdomain: string | null;
  panel_username: string;
  status: "active" | "suspended" | string;
  created_at: string;
}

export interface Usage {
  key: string;
  label: string;
  unit: string;
  used: number;
  total: number;
}

export interface Entry {
  name: string;
  type: "file" | "dir" | "link" | "other";
  size: number;
  mode: string;
  modified: string;
  target?: string;
}

export interface Listing {
  path: string;
  entries: Entry[];
  truncated: boolean;
}

export interface Site {
  name: string;
  docroot: string;
  active: boolean;
  php_version: string;
  php_mode: string;
  handler: string;
  ssl: boolean;
}

export interface Option {
  key: string;
  label: string;
}

export interface SiteDetail {
  name: string;
  aliases: string;
  home: string;
  active: boolean;
  php_mode: string;
  php_version: string;
  php_versions: Option[];
  ssl_cert: string;
  ssl: boolean;
  redirect_http: boolean;
  hsts: boolean;
  redirect_www: "off_www" | "to_www" | "from_www";
  gzip: boolean;
  cache: boolean;
}

export interface Database {
  name: string;
  server: string;
  size_mb: number;
  users: number;
  version: string;
  host: string;
}

export interface FTPUser {
  name: string;
  home: string;
  active: boolean;
}

export interface CronJob {
  id: string;
  command: string;
  schedule: string;
  active: boolean;
  description: string;
}

export interface MailDomain {
  name: string;
  active: boolean;
  dkim: string;
  dmarc: string;
}

export interface Mailbox {
  address: string;
  active: boolean;
  used_mb: number;
  quota_mb: number;
  aliases: string;
}

export interface ActivityItem {
  id: number;
  action: string;
  target: string;
  ok: boolean;
  error_code: string;
  created_at: string;
}

export interface UsagePoint {
  at: string;
  disk_used_mb: number;
  disk_total_mb: number;
  traffic_used_mb: number;
}

export interface Items<T> {
  items: T[];
}
