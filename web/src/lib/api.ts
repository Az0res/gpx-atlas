import type {
  DetailPoint,
  Facets,
  GeocodeResult,
  HealthInfo,
  ImportReport,
  POI,
  RoutingMode,
  RoutingProfile,
  Track,
  TrackDetail,
  TrackFilters,
  TrackRole,
  Trip,
  TripDetail,
  Waypoint,
  WaypointCategory,
  WaypointIconId,
} from './types';

async function jsonFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const data = await res.json();
      if (data?.error) msg = data.error;
    } catch {
      // ignore
    }
    throw new Error(msg);
  }
  return res.json() as Promise<T>;
}

function buildFilterQS(f?: Partial<TrackFilters>): string {
  if (!f) return '';
  const p = new URLSearchParams();
  if (f.country) p.set('country', f.country);
  if (f.activity_type) p.set('activity_type', f.activity_type);
  if (f.year) p.set('year', f.year);
  if (f.source) p.set('source', f.source);
  if (f.status) p.set('status', f.status);
  if (f.q) p.set('q', f.q);
  const s = p.toString();
  return s ? `?${s}` : '';
}

export const api = {
  health: () => jsonFetch<HealthInfo>('/api/health'),
  facets: () => jsonFetch<Facets>('/api/facets'),

  listTracks: (f?: Partial<TrackFilters>) =>
    jsonFetch<Track[]>(`/api/tracks${buildFilterQS(f)}`),

  tracksGeoJSON: (f?: Partial<TrackFilters>) =>
    jsonFetch<GeoJSON.FeatureCollection>(`/api/tracks/geojson${buildFilterQS(f)}`),

  getTrack: (id: number) => jsonFetch<TrackDetail>(`/api/tracks/${id}`),

  createTrack: (payload: {
    name: string;
    activity_type: string;
    track_role?: TrackRole;
    trip_id?: number | null;
    country?: string;
    date?: string;
    is_draft?: boolean;
    status?: string;
    extra_save_dir?: string;
    points: { lat: number; lon: number; ele?: number; has_ele?: boolean }[];
    waypoints?: Waypoint[];
  }) =>
    jsonFetch<{ id: number; track: Track; file_relpath: string; extra_saved_path?: string }>(
      '/api/tracks',
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      },
    ),

  updateTrack: (
    id: number,
    payload: {
      name?: string;
      activity_type?: string;
      track_role?: TrackRole;
      status?: string;
      color?: string;
    },
  ) =>
    jsonFetch<Track>(`/api/tracks/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  copyTrack: (id: number, destDir: string) =>
    jsonFetch<{ saved_path: string }>(`/api/tracks/${id}/copy`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ dest_dir: destDir }),
    }),

  deleteTrack: (id: number) =>
    jsonFetch<{ deleted: string }>(`/api/tracks/${id}`, { method: 'DELETE' }),

  reverseTrack: (id: number) =>
    jsonFetch<Track>(`/api/tracks/${id}/reverse`, { method: 'POST' }),

  simplifyTrack: (id: number, epsilonDeg = 0.00008) =>
    jsonFetch<{ track: Track; points_before: number; points_after: number }>(
      `/api/tracks/${id}/simplify`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ epsilon_deg: epsilonDeg }),
      },
    ),

  splitTrip: (payload: {
    track_id?: number;
    points?: { lat: number; lon: number; ele?: number; has_ele?: boolean }[];
    waypoints?: Waypoint[];
    split_indices: number[];
    trip_name: string;
    trip_date?: string;
    country?: string;
    activity_type?: string;
    status?: string;
    day_names?: string[];
    extra_save_dir?: string;
  }) =>
    jsonFetch<{ trip: Trip; tracks: Track[]; extra_saved_paths?: string[] }>(
      '/api/tracks/split-trip',
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      },
    ),

  listTrips: () => jsonFetch<Trip[]>('/api/trips'),
  getTrip: (id: number) => jsonFetch<TripDetail>(`/api/trips/${id}`),
  deleteTrip: (id: number) =>
    jsonFetch<{ deleted: string }>(`/api/trips/${id}`, { method: 'DELETE' }),
  copyTrip: (id: number, destDir: string) =>
    jsonFetch<{ saved_dir: string; files: string[] }>(`/api/trips/${id}/copy`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ dest_dir: destDir }),
    }),

  createWaypoint: (payload: {
    track_id?: number | null;
    trip_id?: number | null;
    name: string;
    desc?: string;
    category: WaypointCategory;
    icon?: WaypointIconId;
    lat: number;
    lon: number;
    ele?: number;
    has_ele?: boolean;
    source?: string;
  }) =>
    jsonFetch<Waypoint>('/api/waypoints', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  updateWaypoint: (
    id: number,
    payload: {
      name?: string;
      desc?: string;
      category?: WaypointCategory;
      icon?: WaypointIconId;
      lat?: number;
      lon?: number;
      ele?: number;
      has_ele?: boolean;
    },
  ) =>
    jsonFetch<Waypoint>(`/api/waypoints/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  deleteWaypoint: (id: number) =>
    jsonFetch<{ deleted: number }>(`/api/waypoints/${id}`, { method: 'DELETE' }),

  queryPOIs: (params: {
    categories: WaypointCategory[];
    bbox: [number, number, number, number];
    includeOSM: boolean;
    includeArchive: boolean;
  }) => {
    const q = new URLSearchParams({
      categories: params.categories.join(','),
      bbox: params.bbox.map((v) => v.toFixed(4)).join(','),
      include_osm: params.includeOSM ? '1' : '0',
      include_archive: params.includeArchive ? '1' : '0',
    });
    return jsonFetch<{ pois: POI[]; notice?: string }>(`/api/pois?${q.toString()}`);
  },

  nearbyPOIs: (
    lat: number,
    lon: number,
    opts?: { radius?: number; limit?: number; excludeWptId?: number; autoExpand?: boolean },
  ) => {
    const q = new URLSearchParams({
      lat: lat.toFixed(6),
      lon: lon.toFixed(6),
      radius: String(opts?.radius ?? 500),
      limit: String(opts?.limit ?? 3),
      auto_expand: opts?.autoExpand === false ? '0' : '1',
    });
    if (opts?.excludeWptId && opts.excludeWptId > 0) {
      q.set('exclude_wpt_id', String(opts.excludeWptId));
    }
    return jsonFetch<{ pois: POI[]; radius_m?: number; notice?: string }>(
      `/api/pois/nearby?${q.toString()}`,
    );
  },

  geocode: (query: string, lat?: number, lon?: number) => {
    const q = new URLSearchParams({ q: query });
    if (lat !== undefined && lon !== undefined) {
      q.set('lat', lat.toFixed(4));
      q.set('lon', lon.toFixed(4));
    }
    return jsonFetch<GeocodeResult[]>(`/api/geocode?${q.toString()}`);
  },

  routeSegment: (payload: {
    from_lat: number;
    from_lon: number;
    to_lat: number;
    to_lon: number;
    mode: RoutingMode;
    profile: RoutingProfile;
  }) =>
    jsonFetch<{
      points: DetailPoint[];
      mode: RoutingMode;
      notice?: string;
    }>('/api/route/segment', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  importUpload: async (files: FileList | File[]): Promise<ImportReport> => {
    const fd = new FormData();
    for (const f of Array.from(files)) {
      fd.append('files', f);
    }
    return jsonFetch<ImportReport>('/api/import/upload', {
      method: 'POST',
      body: fd,
    });
  },

  importFolder: (path?: string) =>
    jsonFetch<ImportReport>('/api/import/folder', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ path: path ?? '' }),
    }),

  rescanArchive: () =>
    jsonFetch<ImportReport>('/api/archive/rescan', { method: 'POST' }),

  clearTimeline: () =>
    jsonFetch<{ status: string }>('/api/timeline', { method: 'DELETE' }),
};
