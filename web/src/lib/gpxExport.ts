import type { DetailPoint, Waypoint } from './types';
import { resolveWaypointIcon, type WaypointIconId } from './waypointIcons';

const ICON_TO_GPX_SYM: Record<WaypointIconId, string> = {
  camp: 'Campground',
  campfire: 'Picnic Area',
  water: 'Drinking Water',
  spring: 'Water Source',
  waterfall: 'Waterfall',
  swimming: 'Swimming Area',
  hut: 'Lodge',
  shelter: 'Shelter',
  lodging: 'Hotel',
  food: 'Restaurant',
  cafe: 'Cafe',
  shop: 'Shopping Center',
  peak: 'Summit',
  pass: 'Crossing',
  viewpoint: 'Scenic Area',
  parking: 'Parking Area',
  train: 'Ground Transportation',
  bus: 'Transit',
  trailhead: 'Trail Head',
  bike: 'Bike Trail',
  bridge: 'Bridge',
  landmark: 'Museum',
  hazard: 'Danger Area',
  flag: 'Flag, Blue',
};

function escapeXml(s: string): string {
  return s
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&apos;');
}

export function slugifyFilename(name: string): string {
  const clean = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return clean || 'route';
}

export function buildComposedGPX(opts: {
  name: string;
  activityType?: string;
  points: DetailPoint[];
  waypoints: Waypoint[];
}): string {
  const lines: string[] = [];
  lines.push('<?xml version="1.0" encoding="UTF-8"?>');
  lines.push(
    '<gpx version="1.1" creator="gpx-atlas" xmlns="http://www.topografix.com/GPX/1/1">',
  );
  lines.push('  <metadata>');
  lines.push(`    <name>${escapeXml(opts.name)}</name>`);
  lines.push('  </metadata>');

  for (const w of opts.waypoints) {
    const meta = resolveWaypointIcon(w.icon, w.category);
    const sym = ICON_TO_GPX_SYM[meta.id] ?? 'Flag, Blue';
    lines.push(`  <wpt lat="${w.lat.toFixed(7)}" lon="${w.lon.toFixed(7)}">`);
    if (w.has_ele && Number.isFinite(w.ele)) {
      lines.push(`    <ele>${w.ele.toFixed(1)}</ele>`);
    }
    if (w.name) {
      lines.push(`    <name>${escapeXml(w.name)}</name>`);
    }
    if (w.desc) {
      lines.push(`    <desc>${escapeXml(w.desc)}</desc>`);
    }
    lines.push(`    <sym>${escapeXml(sym)}</sym>`);
    lines.push(`    <type>${escapeXml(w.category || meta.category)}</type>`);
    lines.push('  </wpt>');
  }

  lines.push('  <trk>');
  lines.push(`    <name>${escapeXml(opts.name)}</name>`);
  if (opts.activityType) {
    lines.push(`    <type>${escapeXml(opts.activityType)}</type>`);
  }
  lines.push('    <trkseg>');
  for (const p of opts.points) {
    if (p.has_ele && Number.isFinite(p.ele)) {
      lines.push(
        `      <trkpt lat="${p.lat.toFixed(7)}" lon="${p.lon.toFixed(7)}"><ele>${p.ele.toFixed(1)}</ele></trkpt>`,
      );
    } else {
      lines.push(`      <trkpt lat="${p.lat.toFixed(7)}" lon="${p.lon.toFixed(7)}" />`);
    }
  }
  lines.push('    </trkseg>');
  lines.push('  </trk>');
  lines.push('</gpx>');
  return lines.join('\n') + '\n';
}

export function downloadTextFile(filename: string, content: string, mime = 'application/gpx+xml') {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
