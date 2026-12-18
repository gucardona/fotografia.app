/** The signed-in admin, as /api/me and /api/session return it. */
export interface User {
  id: number;
  name: string;
}

/** The answer of GET /api/me. */
export interface Me {
  user: User;
}

/** A folder of GET /api/folders. Count and cover include the folders under it. */
export interface FolderNode {
  id: number;
  name: string;
  path: string;
  count: number;
  cover_asset_id: number | null;
  /** A move of this folder is queued or running ("movendo…"). */
  moving: boolean;
  children: FolderNode[];
}

/** A photo or video as the grids list it. `taken_at` is the camera's wall clock, without a zone. */
export interface AssetItem {
  id: number;
  name: string;
  kind: "photo" | "video";
  taken_at: string | null;
  /** YYYY-MM-DD: the camera's day, else the day of the folder, else null ("Sem data"). The grids group by it. */
  day: string | null;
  width: number | null;
  height: number | null;
  favorite: boolean;
  /** Lightroom stars, 0 to 5; null when unknown. */
  rating: number | null;
  /** Lightroom color label as written (Vermelho, Red...); null when none. */
  label: string | null;
  /** The RAW this photo was exported from; null when none. */
  raw_id: number | null;
  /** A RAW that has an edited export. */
  edited: boolean;
}

/** GET /assets/facets: the cameras, lenses and color labels of the library with how many photos carry each, for the filters of Fotos. */
export interface Facets {
  cameras: { value: string; count: number }[];
  lenses: { value: string; count: number }[];
  labels: { value: string; count: number }[];
}

/** One page of a list of assets; `next_cursor` is null on the last one. */
export interface TabCounts {
  edited: number;
  unedited: number;
}

export interface AssetPage {
  assets: AssetItem[];
  next_cursor: string | null;
  /** First page only: how many items the Editadas and Não editadas tabs hold. */
  counts?: TabCounts;
}

/** A trashed photo or video of GET /api/trash, with the days left before it is removed for good. */
export interface TrashItem extends AssetItem {
  days_left: number;
}

export interface TrashPage {
  assets: TrashItem[];
  next_cursor: string | null;
}

/** How a folder move is going (GET /api/move-jobs/{id}); `error` is the reason it failed. */
export interface MoveJob {
  id: number;
  status: "queued" | "running" | "done" | "failed";
  error: string;
}

/** GET /api/assets/{id}: the item plus what the camera recorded. Never the coordinates, only whether there are any. */
export interface AssetDetail extends AssetItem {
  folder_id: number;
  folder_path: string;
  mime: string;
  size: number;
  camera: string;
  lens: string;
  iso: string;
  aperture: string;
  shutter: string;
  focal_length: string;
  has_location: boolean;
}

/** An album of /api/albums. */
export interface Album {
  id: number;
  name: string;
  count: number;
  cover_asset_id: number | null;
}

/** The answer of POST /api/uploads. "exists" and "trashed" carry the asset's id and nothing is sent. */
export interface UploadStart {
  status: "exists" | "trashed" | "upload";
  id: number;
  part_size?: number;
  /** The parts still to send, each with a presigned URL (never log it). */
  parts?: { n: number; url: string }[];
  /** The parts the bucket already has when an open upload is resumed. */
  done?: { n: number; etag: string }[];
}

/** An unfinished upload of GET /api/uploads, for resuming after a reload. */
export interface OpenUpload {
  id: number;
  key: string;
  name: string;
  size: number;
  sha256: string;
  part_size: number;
  created_at: string;
}

/** A link of GET /api/shares. The token is never listed: it exists only in the answer that created the link. */
export interface Share {
  id: number;
  target_type: "folder" | "album" | "asset";
  target_id: number;
  /** Empty when the folder, album or photo is gone. */
  target_name: string;
  created_at: string;
  expires_at: string | null;
  revoked_at: string | null;
  has_password: boolean;
  can_download: "none" | "jpeg" | "original";
  strip_gps: boolean;
}

/** The answer of POST /api/shares: `path` (/s/<token>) is shown once. */
export interface ShareCreated {
  share: Share;
  path: string;
}

/** GET /settings/status: what Ajustes shows. */
export interface SettingsStatus {
  bucket: boolean;
  folders: number;
  assets: number;
  trashed: number;
  open_uploads: number;
}

/** GET and PUT /settings/auto-index: how the server indexes on its own. `hour` (0 to 23) only matters for "daily"; `last_run` is a UTC timestamp. */
export interface AutoIndex {
  mode: "off" | "hourly" | "every6h" | "daily";
  hour: number;
  last_run: string | null;
}

/** GET /index and the 202 of POST /index: where the index run stands. `phase_seconds` is how long the phase has run, by the server's clock. */
export interface IndexProgress {
  phase: "idle" | "listing" | "reading" | "thumbnails" | "done" | "failed";
  phase_seconds: number;
  objects_done: number;
  objects_total: number;
  bytes_done: number;
  bytes_total: number;
  thumbs_done: number;
  thumbs_total: number;
  result?: IndexResult;
  error?: string;
}

/** What the index run changed. */
export interface IndexResult {
  added: number;
  changed: number;
  hidden: number;
  moved: number;
  duplicates: number;
  failed: number;
}
