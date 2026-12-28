import type { WaypointCategory } from './types';

export type WaypointIconId =
  | 'camp'
  | 'campfire'
  | 'water'
  | 'spring'
  | 'waterfall'
  | 'swimming'
  | 'hut'
  | 'shelter'
  | 'lodging'
  | 'food'
  | 'cafe'
  | 'shop'
  | 'peak'
  | 'pass'
  | 'viewpoint'
  | 'parking'
  | 'train'
  | 'bus'
  | 'trailhead'
  | 'bike'
  | 'bridge'
  | 'landmark'
  | 'hazard'
  | 'flag';

export interface WaypointIconMeta {
  id: WaypointIconId;
  label: string;
  category: WaypointCategory;
  color: string;
  svgInner: string;
}

export const WAYPOINT_ICONS: WaypointIconMeta[] = [
  {
    id: 'camp',
    label: 'Camp / Tent',
    category: 'camp',
    color: '#16a34a',
    svgInner:
      '<path d="M3.5 21 14 3"/><path d="M20.5 21 10 3"/><path d="M15.5 21 12 15l-3.5 6"/><path d="M2 21h20"/>',
  },
  {
    id: 'campfire',
    label: 'Campfire / Picnic',
    category: 'camp',
    color: '#d97706',
    svgInner:
      '<path d="M8.5 14.5A2.5 2.5 0 0 0 11 12c0-1.38-.5-2-1-3-1.072-2.143-.224-4.054 2-6 .5 2.5 2 4.9 4 6.5 2 1.6 3 3.5 3 5.5a7 7 0 1 1-14 0c0-1.153.433-2.294 1-3a2.5 2.5 0 0 0 2.5 2.5z"/>',
  },
  {
    id: 'water',
    label: 'Drinking Water',
    category: 'water',
    color: '#0284c7',
    svgInner: '<path d="M12 2.69l5.66 5.66a8 8 0 1 1-11.31 0z"/>',
  },
  {
    id: 'spring',
    label: 'Spring / Stream',
    category: 'water',
    color: '#0ea5e9',
    svgInner:
      '<path d="M7 16.3c2.2 0 4-1.83 4-4.05 0-1.16-.57-2.26-1.71-3.19S7.29 6.75 7 5.3c-.29 1.45-1.14 2.84-2.29 3.76S3 11.1 3 12.25c0 2.22 1.8 4.05 4 4.05z"/><path d="M12.56 6.6A10.97 10.97 0 0 0 14 3.02c.5 2.5 2 4.9 4 6.5s3 3.5 3 5.5a6.98 6.98 0 0 1-11.91 4.97"/>',
  },
  {
    id: 'waterfall',
    label: 'Waterfall',
    category: 'water',
    color: '#0369a1',
    svgInner:
      '<path d="M4 5h10v6a3 3 0 0 0 3 3h3"/><path d="M8 5v10"/><path d="M12 5v12"/><path d="M3 19c1.5-1 3-1 4.5 0s3 1 4.5 0 3-1 4.5 0 3 1 4.5 0"/>',
  },
  {
    id: 'swimming',
    label: 'Swim / Beach / Sauna',
    category: 'water',
    color: '#06b6d4',
    svgInner:
      '<path d="M2 8c.6.5 1.2 1 2.5 1C7 9 7 7 9.5 7c2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/><path d="M2 14c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/><path d="M2 20c.6.5 1.2 1 2.5 1 2.5 0 2.5-2 5-2 2.6 0 2.4 2 5 2 2.5 0 2.5-2 5-2 1.3 0 1.9.5 2.5 1"/>',
  },
  {
    id: 'hut',
    label: 'Hut / Cabin',
    category: 'hut',
    color: '#b45309',
    svgInner:
      '<path d="M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"/>',
  },
  {
    id: 'shelter',
    label: 'Shelter / Lean-to',
    category: 'hut',
    color: '#92400e',
    svgInner:
      '<path d="M3 12 12 4l9 8"/><path d="M6 10v10"/><path d="M18 10v10"/><path d="M3 20h18"/>',
  },
  {
    id: 'lodging',
    label: 'Hotel / Hostel',
    category: 'hut',
    color: '#a16207',
    svgInner:
      '<path d="M2 4v16"/><path d="M2 8h18a2 2 0 0 1 2 2v10"/><path d="M2 17h20"/><path d="M6 8v9"/>',
  },
  {
    id: 'food',
    label: 'Restaurant / Food',
    category: 'food',
    color: '#ea580c',
    svgInner:
      '<path d="M3 2v7c0 1.1.9 2 2 2h4a2 2 0 0 0 2-2V2"/><path d="M7 2v20"/><path d="M21 15V2a5 5 0 0 0-5 5v6c0 1.1.9 2 2 2h3Zm0 0v7"/>',
  },
  {
    id: 'cafe',
    label: 'Cafe / Bakery',
    category: 'food',
    color: '#c2410c',
    svgInner:
      '<path d="M10 2v2"/><path d="M14 2v2"/><path d="M16 8a1 1 0 0 1 1 1v8a4 4 0 0 1-4 4H7a4 4 0 0 1-4-4V9a1 1 0 0 1 1-1h14a4 4 0 1 1 0 8h-1"/><path d="M6 2v2"/>',
  },
  {
    id: 'shop',
    label: 'Supermarket / Shop',
    category: 'food',
    color: '#f97316',
    svgInner:
      '<path d="M6 2 3 6v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V6l-3-4Z"/><path d="M3 6h18"/><path d="M16 10a4 4 0 0 1-8 0"/>',
  },
  {
    id: 'peak',
    label: 'Peak / Summit',
    category: 'peak',
    color: '#7c3aed',
    svgInner: '<path d="m8 3 4 8 5-5 5 15H2L8 3z"/>',
  },
  {
    id: 'pass',
    label: 'Pass / Saddle',
    category: 'peak',
    color: '#6d28d9',
    svgInner: '<path d="M2 19 8 7l4 6 4-6 6 12"/><path d="M12 13v8"/>',
  },
  {
    id: 'viewpoint',
    label: 'Viewpoint',
    category: 'peak',
    color: '#8b5cf6',
    svgInner:
      '<path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/><circle cx="12" cy="12" r="3"/>',
  },
  {
    id: 'parking',
    label: 'Parking',
    category: 'parking',
    color: '#475569',
    svgInner: '<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 17V7h4a3 3 0 0 1 0 6H9"/>',
  },
  {
    id: 'train',
    label: 'Train / Cable Car',
    category: 'parking',
    color: '#334155',
    svgInner:
      '<path d="M8 3.1V7a4 4 0 0 0 8 0V3.1"/><path d="m9 15-1-1"/><path d="m15 15 1-1"/><path d="M9 19c-2.8 0-5-2.2-5-5v-4a8 8 0 0 1 16 0v4c0 2.8-2.2 5-5 5Z"/><path d="m8 19-2 3"/><path d="m16 19 2 3"/>',
  },
  {
    id: 'bus',
    label: 'Bus / Ferry',
    category: 'parking',
    color: '#64748b',
    svgInner:
      '<path d="M4 6 2 7"/><path d="M10 6h4"/><path d="m22 7-2-1"/><rect width="16" height="16" x="4" y="3" rx="2"/><path d="M4 11h16"/><path d="M8 15h.01"/><path d="M16 15h.01"/><path d="M6 19v2"/><path d="M18 19v2"/>',
  },
  {
    id: 'trailhead',
    label: 'Trailhead / Info',
    category: 'parking',
    color: '#15803d',
    svgInner:
      '<path d="M12 3v3"/><path d="M18.5 13h-13L2 9.5 5.5 6h13L22 9.5Z"/><path d="M12 13v8"/>',
  },
  {
    id: 'bike',
    label: 'Bike Shop / Repair',
    category: 'bike',
    color: '#0891b2',
    svgInner:
      '<circle cx="18.5" cy="17.5" r="3.5"/><circle cx="5.5" cy="17.5" r="3.5"/><circle cx="15" cy="5" r="1"/><path d="M12 17.5V14l-3-3 4-3 2 3h2"/>',
  },
  {
    id: 'bridge',
    label: 'Bridge / Ford',
    category: 'note',
    color: '#0f766e',
    svgInner:
      '<path d="M2 10h20"/><path d="M4 10v8"/><path d="M20 10v8"/><path d="M4 18a8 8 0 0 1 16 0"/><path d="M8 10v3"/><path d="M12 10v2"/><path d="M16 10v3"/>',
  },
  {
    id: 'landmark',
    label: 'Historic / Sight',
    category: 'note',
    color: '#6366f1',
    svgInner:
      '<line x1="3" x2="21" y1="22" y2="22"/><line x1="6" x2="6" y1="18" y2="11"/><line x1="10" x2="10" y1="18" y2="11"/><line x1="14" x2="14" y1="18" y2="11"/><line x1="18" x2="18" y1="18" y2="11"/><polygon points="12 2 20 7 4 7"/>',
  },
  {
    id: 'hazard',
    label: 'Hazard / Caution',
    category: 'hazard',
    color: '#dc2626',
    svgInner:
      '<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>',
  },
  {
    id: 'flag',
    label: 'Pin / Note',
    category: 'note',
    color: '#2563eb',
    svgInner:
      '<path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z"/><line x1="4" x2="4" y1="22" y2="15"/>',
  },
];

const ICON_BY_ID = new Map<string, WaypointIconMeta>(WAYPOINT_ICONS.map((m) => [m.id, m]));

export const DEFAULT_ICON_FOR_CATEGORY: Record<WaypointCategory, WaypointIconId> = {
  camp: 'camp',
  water: 'water',
  hut: 'hut',
  food: 'food',
  peak: 'peak',
  parking: 'parking',
  bike: 'bike',
  hazard: 'hazard',
  note: 'flag',
};

export function resolveWaypointIcon(icon?: string | null, category?: string | null): WaypointIconMeta {
  const cleanIcon = (icon ?? '').trim().toLowerCase();
  if (cleanIcon && ICON_BY_ID.has(cleanIcon)) {
    return ICON_BY_ID.get(cleanIcon)!;
  }
  const cleanCat = (category ?? '').trim().toLowerCase() as WaypointCategory;
  const fallbackId = DEFAULT_ICON_FOR_CATEGORY[cleanCat] ?? 'flag';
  return ICON_BY_ID.get(fallbackId)!;
}

export function categoryForIcon(icon?: string | null): WaypointCategory {
  return resolveWaypointIcon(icon, null).category;
}

export function renderWaypointIconSvg(iconId?: string | null, category?: string | null, size = 14): string {
  const meta = resolveWaypointIcon(iconId, category);
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${meta.svgInner}</svg>`;
}
