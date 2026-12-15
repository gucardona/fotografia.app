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
  children: FolderNode[];
}

/** A photo or video as the grids list it. `taken_at` is the camera's wall clock, without a zone. */
export interface AssetItem {
  id: number;
  name: string;
  kind: "photo" | "video";
  taken_at: string | null;
  width: number | null;
  height: number | null;
  favorite: boolean;
}

/** One page of a list of assets; `next_cursor` is null on the last one. */
export interface AssetPage {
  assets: AssetItem[];
  next_cursor: string | null;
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
