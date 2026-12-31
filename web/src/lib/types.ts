import type { WaypointIconId } from './waypointIcons';

export type { WaypointIconId };

export type ActivityType =
  | 'hiking'
  | 'backcountry_skiing'
  | 'cycling'
  | 'gravel'
  | 'mtb'
  | 'running'
  | 'skiing'
  | 'other';

export type TrackRole = 'main' | 'shortcut' | 'alternative' | 'bailout';

export type WaypointCategory =
  | 'camp'
  | 'water'
  | 'food'
  | 'hut'
  | 'peak'
  | 'parking'
  | 'hazard'
  | 'bike'
  | 'note';

export type RoutingMode = 'follow' | 'direct';
export type RoutingProfile = 'hiking' | 'gravel' | 'cycling' | 'mtb';
export type BaseMapId =
  | 'osm'
  | 'opentopo'
  | 'satellite'
  | 'norway-topo'
  | 'norway-raster'
  | 'sweden-topo'
  | 'finland-topo';
export type TrackColorMode = 'activity' | 'track' | 'status';

export interface GeocodeResult {
  name: string;
  label: string;
  type: string;
  country: string;
  lat: number;
  lon: number;
  extent?: number[];
}

export interface Trip {
  id: number;
  name: string;
  country: string;
  trip_date: string;
  folder_relpath: string;
  status: string;
  activity_type: string;
  created_at: string;
  track_count: number;
  total_distance_m: number;
  total_ascent_m: number;
  total_descent_m: number;
}

export interface Track {
  id: number;
  trip_id?: number | null;
  day_order?: number | null;
  country: string;
  file_relpath: string;
  name: string;
  activity_type: string;
  track_role: TrackRole;
  source: string;
  source_priority: number;
  status: string;
  start_time: string;
  year: number;
  distance_m: number;
  ascent_m: number;
  descent_m: number;
  min_ele_m: number;
  max_ele_m: number;
  has_ele: boolean;
  start_lat: number;
  start_lon: number;
  min_lat: number;
  max_lat: number;
  min_lon: number;
  max_lon: number;
  color: string;
  file_mtime: number;
  created_at: string;
}

export interface DetailPoint {
  lat: number;
  lon: number;
  ele: number;
  has_ele: boolean;
  cum_dist_m: number;
  grade_pct: number;
  seg_idx?: number;
}

export interface Waypoint {
  id?: number;
  track_id?: number | null;
  trip_id?: number | null;
  name: string;
  desc: string;
  category: WaypointCategory;
  icon?: WaypointIconId;
  lat: number;
  lon: number;
  ele: number;
  has_ele: boolean;
  source?: string;
  created_at?: string;
}

export interface POI {
  id: string;
  name: string;
  desc?: string;
  category: WaypointCategory;
  icon?: WaypointIconId;
  poi_type?: string;
  lat: number;
  lon: number;
  ele?: number;
  has_ele?: boolean;
  source: 'osm' | 'archive';
  distance_m?: number;
}

export interface TrackDetail {
  track: Track;
  points: DetailPoint[];
  waypoints: Waypoint[];
}

export interface TripDetail {
  trip: Trip;
  tracks: Track[];
  waypoints: Waypoint[];
}

export interface RouteNode {
  id: string;
  lat: number;
  lon: number;
}

export interface RouteSegmentData {
  mode: RoutingMode;
  profile: RoutingProfile;
  points: DetailPoint[];
}

export interface ImportReport {
  imported_tracks: number;
  replaced_tracks: number;
  duplicates: number;
  countries: Record<string, number>;
  warnings?: string[];
}

export interface Facets {
  countries: string[];
  activities: string[];
  years: number[];
  sources: string[];
}

export interface HealthInfo {
  status: string;
  tracks: number;
  trips: number;
  gpx_dir: string;
  import_dir: string;
  share_dir: string;
  cache_max_mb?: number;
  has_finland_topo?: boolean;
}

export interface TrackFilters {
  country: string;
  activity_type: string;
  year: string;
  source: string;
  status: string;
  q: string;
}

export interface OverlayState {
  baseMap: BaseMapId;
  secondaryBase: '' | BaseMapId;
  secondaryBaseOpacity: number;
  slopeEnabled: boolean;
  slopeOpacity: number;
  gradeEnabled: boolean;
  gradeOpacity: number;
  routeGradeEnabled: boolean;
  showAllGpx: boolean;
  allGpxOpacity: number;
  colorMode: TrackColorMode;
  poiCategories: WaypointCategory[];
  poiIncludeOSM: boolean;
  poiIncludeArchive: boolean;
}

export const GRADE_BANDS: { maxPct: number; label: string; color: string; textColor: string }[] = [
  { maxPct: 5, label: '<5%', color: '#38bdf8', textColor: '#0f172a' },
  { maxPct: 10, label: '5-10%', color: '#22c55e', textColor: '#052e16' },
  { maxPct: 15, label: '10-15%', color: '#facc15', textColor: '#0f172a' },
  { maxPct: 25, label: '15-25%', color: '#f97316', textColor: '#0f172a' },
  { maxPct: 35, label: '25-35%', color: '#ef4444', textColor: '#ffffff' },
  { maxPct: Infinity, label: '35%+', color: '#a855f7', textColor: '#ffffff' },
];

export function gradeColorForPct(absGradePct: number): string {
  const g = Number.isFinite(absGradePct) ? Math.abs(absGradePct) : 0;
  for (const b of GRADE_BANDS) {
    if (g < b.maxPct) return b.color;
  }
  return GRADE_BANDS[GRADE_BANDS.length - 1].color;
}

export const WAYPOINT_CATEGORIES: {
  id: WaypointCategory;
  label: string;
  color: string;
  glyph: string;
  icon: WaypointIconId;
}[] = [
  { id: 'camp', label: 'Camp', color: '#16a34a', glyph: '⛺', icon: 'camp' },
  { id: 'water', label: 'Water', color: '#0284c7', glyph: '💧', icon: 'water' },
  { id: 'hut', label: 'Hut / Shelter', color: '#b45309', glyph: '🏠', icon: 'hut' },
  { id: 'food', label: 'Food / Shop', color: '#ea580c', glyph: '🍴', icon: 'food' },
  { id: 'peak', label: 'Peak / Pass', color: '#7c3aed', glyph: '▲', icon: 'peak' },
  { id: 'parking', label: 'Transit / Park', color: '#475569', glyph: 'P', icon: 'parking' },
  { id: 'bike', label: 'Bike Shop', color: '#0891b2', glyph: '🚲', icon: 'bike' },
  { id: 'hazard', label: 'Hazard', color: '#dc2626', glyph: '!', icon: 'hazard' },
  { id: 'note', label: 'Note', color: '#2563eb', glyph: '•', icon: 'flag' },
];

export const ACTIVITY_OPTIONS: { id: ActivityType; label: string; color: string }[] = [
  { id: 'hiking', label: 'Hiking', color: '#16a34a' },
  { id: 'backcountry_skiing', label: 'Backcountry Skiing', color: '#6366f1' },
  { id: 'cycling', label: 'Road Cycling', color: '#2563eb' },
  { id: 'gravel', label: 'Gravel / Trekking', color: '#ea580c' },
  { id: 'mtb', label: 'MTB', color: '#dc2626' },
  { id: 'running', label: 'Running', color: '#0891b2' },
  { id: 'skiing', label: 'Skiing', color: '#0284c7' },
  { id: 'other', label: 'Other', color: '#e11d48' },
];

export const TRACK_ROLES: { id: TrackRole; label: string; short: string; color: string }[] = [
  { id: 'main', label: 'Main Route', short: 'Main', color: '#3b82f6' },
  { id: 'shortcut', label: 'Shortcut', short: 'Shortcut', color: '#22c55e' },
  { id: 'alternative', label: 'Alternative', short: 'Alt', color: '#f97316' },
  { id: 'bailout', label: 'Bailout', short: 'Bailout', color: '#ef4444' },
];

export function roleColor(role?: string | null, fallback = '#2563eb'): string {
  switch (role) {
    case 'shortcut':
      return '#22c55e';
    case 'alternative':
      return '#f97316';
    case 'bailout':
      return '#ef4444';
    case 'main':
      return fallback || '#2563eb';
    default:
      return fallback || '#2563eb';
  }
}

export function formatSignedDist(meters: number): string {
  if (!Number.isFinite(meters)) return '0 km';
  const sign = meters > 0 ? '+' : meters < 0 ? '-' : '';
  const abs = Math.abs(meters);
  if (abs < 1000) return `${sign}${Math.round(abs)} m`;
  return `${sign}${(abs / 1000).toFixed(1)} km`;
}

export function formatSignedEle(meters: number): string {
  if (!Number.isFinite(meters)) return '0 m';
  const rounded = Math.round(meters);
  if (rounded === 0) return '0 m';
  return `${rounded > 0 ? '+' : ''}${rounded} m`;
}

export const ACTIVITY_COLORS: Record<string, string> = {
  hiking: '#16a34a',
  backcountry_skiing: '#6366f1',
  cycling: '#2563eb',
  gravel: '#ea580c',
  mtb: '#dc2626',
  running: '#0891b2',
  skiing: '#0284c7',
  other: '#e11d48',
};

export function formatActivityLabel(act: string): string {
  return ACTIVITY_OPTIONS.find((a) => a.id === act)?.label ?? act;
}

export const DAY_PALETTE = [
  '#2563eb',
  '#ea580c',
  '#16a34a',
  '#9333ea',
  '#e11d48',
  '#0891b2',
  '#ca8a04',
  '#4f46e5',
  '#db2777',
  '#059669',
];

export function formatDist(meters: number): string {
  if (!Number.isFinite(meters)) return '0 km';
  if (meters < 1000) return `${Math.round(meters)} m`;
  return `${(meters / 1000).toFixed(1)} km`;
}

export function formatEle(meters: number): string {
  if (!Number.isFinite(meters)) return '0 m';
  return `${Math.round(meters)} m`;
}

export function haversineM(lat1: number, lon1: number, lat2: number, lon2: number): number {
  const R = 6371008.8;
  const dLat = ((lat2 - lat1) * Math.PI) / 180;
  const dLon = ((lon2 - lon1) * Math.PI) / 180;
  const a =
    Math.sin(dLat / 2) ** 2 +
    Math.cos((lat1 * Math.PI) / 180) *
      Math.cos((lat2 * Math.PI) / 180) *
      Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.min(1, Math.sqrt(a)));
}

export function computeSegmentStats(points: DetailPoint[]): {
  distanceM: number;
  ascentM: number;
  descentM: number;
  minEleM: number;
  maxEleM: number;
  hasEle: boolean;
} {
  let distanceM = 0;
  let ascentM = 0;
  let descentM = 0;
  let minEleM = Infinity;
  let maxEleM = -Infinity;
  let hasEle = false;
  let refEle = 0;
  let refInit = false;
  const thresh = 2.5;

  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    const sameSeg = i > 0 && (p.seg_idx ?? 0) === (points[i - 1].seg_idx ?? 0);
    if (sameSeg) {
      distanceM += haversineM(points[i - 1].lat, points[i - 1].lon, p.lat, p.lon);
    }
    if (p.has_ele && Number.isFinite(p.ele)) {
      hasEle = true;
      if (p.ele < minEleM) minEleM = p.ele;
      if (p.ele > maxEleM) maxEleM = p.ele;
      if (!refInit || !sameSeg) {
        refEle = p.ele;
        refInit = true;
      } else {
        const diff = p.ele - refEle;
        if (diff >= thresh) {
          ascentM += diff;
          refEle = p.ele;
        } else if (diff <= -thresh) {
          descentM += -diff;
          refEle = p.ele;
        }
      }
    }
  }
  return {
    distanceM,
    ascentM,
    descentM,
    minEleM: hasEle ? minEleM : 0,
    maxEleM: hasEle ? maxEleM : 0,
    hasEle,
  };
}
