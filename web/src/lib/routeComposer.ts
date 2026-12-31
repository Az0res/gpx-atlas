import {
  computeSegmentStats,
  haversineM,
  roleColor,
  type DetailPoint,
  type Track,
  type TrackRole,
  type Waypoint,
} from './types';

const SNAP_MAX_M = 2000;
const ON_ROUTE_WPT_MAX_M = 1500;

export interface ComposedPoint extends DetailPoint {
  trackId: number;
  role: TrackRole;
  color: string;
}

export interface ComposedSpan {
  trackId: number;
  name: string;
  role: TrackRole;
  color: string;
  startIdx: number;
  endIdx: number;
  coords: [number, number][];
}

export interface BypassedSpan {
  variantTrackId: number;
  coords: [number, number][];
  startCumDistM: number;
  endCumDistM: number;
}

export interface VariantAnalysis {
  track: Track;
  role: Exclude<TrackRole, 'main'>;
  color: string;
  mode: 'splice' | 'bailout' | 'detached';
  reversed: boolean;
  startIdx: number;
  endIdx: number;
  startSnapM: number;
  endSnapM: number;
  startKmOnMain: number;
  endKmOnMain: number;
  midpoint: [number, number] | null;
  variantDistM: number;
  variantAscentM: number;
  variantDescentM: number;
  deltaDistM: number;
  deltaAscentM: number;
  deltaDescentM: number;
  orientedPoints: DetailPoint[];
  coords: [number, number][];
}

export interface ItineraryWaypoint {
  waypoint: Waypoint;
  status: 'on-route' | 'bypassed';
  ptIdx: number;
  cumDistM: number;
  legDistM: number;
  legAscentM: number;
  distToRouteM: number;
}

export interface ProjectRouteAnalysis {
  basePoints: ComposedPoint[];
  baseStats: ReturnType<typeof computeSegmentStats>;
  variants: VariantAnalysis[];
}

export interface ComposedProjectRoute {
  basePoints: ComposedPoint[];
  baseStats: ReturnType<typeof computeSegmentStats>;
  composedStats: ReturnType<typeof computeSegmentStats>;
  deltaDistM: number;
  deltaAscentM: number;
  deltaDescentM: number;
  hasActiveVariants: boolean;
  activeVariantIds: number[];
  composedPoints: ComposedPoint[];
  activeSpans: ComposedSpan[];
  bypassedSpans: BypassedSpan[];
  inactiveVariants: {
    analysis: VariantAnalysis;
    coords: [number, number][];
  }[];
  variants: VariantAnalysis[];
  itinerary: ItineraryWaypoint[];
  onRouteWaypoints: Waypoint[];
  bypassedWaypointIds: Set<number>;
}

function nearestPointIndex(
  pts: DetailPoint[],
  lat: number,
  lon: number,
  excludeRange?: [number, number],
): { idx: number; distM: number } {
  let bestIdx = -1;
  let bestDist = Infinity;
  for (let i = 0; i < pts.length; i++) {
    if (excludeRange && i >= excludeRange[0] && i <= excludeRange[1]) continue;
    const d = haversineM(lat, lon, pts[i].lat, pts[i].lon);
    if (d < bestDist) {
      bestDist = d;
      bestIdx = i;
    }
  }
  return { idx: bestIdx, distM: bestDist };
}

function interpolatePolylineMidpoint(pts: DetailPoint[]): [number, number] | null {
  if (pts.length === 0) return null;
  if (pts.length === 1) return [pts[0].lon, pts[0].lat];
  let total = 0;
  const segLens: number[] = [];
  for (let i = 1; i < pts.length; i++) {
    const d = haversineM(pts[i - 1].lat, pts[i - 1].lon, pts[i].lat, pts[i].lon);
    segLens.push(d);
    total += d;
  }
  if (total <= 0) {
    const m = pts[Math.floor(pts.length / 2)];
    return [m.lon, m.lat];
  }
  const half = total / 2;
  let acc = 0;
  for (let i = 0; i < segLens.length; i++) {
    const nextAcc = acc + segLens[i];
    if (nextAcc >= half && segLens[i] > 0) {
      const t = (half - acc) / segLens[i];
      const a = pts[i];
      const b = pts[i + 1];
      return [a.lon + (b.lon - a.lon) * t, a.lat + (b.lat - a.lat) * t];
    }
    acc = nextAcc;
  }
  const last = pts[pts.length - 1];
  return [last.lon, last.lat];
}

function recomputeCumAndGrade<T extends DetailPoint>(pts: T[]): T[] {
  let cum = 0;
  for (let i = 0; i < pts.length; i++) {
    const p = pts[i];
    const sameSeg = i > 0 && (p.seg_idx ?? 0) === (pts[i - 1].seg_idx ?? 0);
    if (sameSeg) {
      cum += haversineM(pts[i - 1].lat, pts[i - 1].lon, p.lat, p.lon);
    }
    p.cum_dist_m = Math.round(cum * 10) / 10;
    p.grade_pct = 0;
  }
  for (let i = 1; i < pts.length; i++) {
    if (!pts[i].has_ele) continue;
    let j = i - 1;
    while (
      j > 0 &&
      (pts[j].seg_idx ?? 0) === (pts[i].seg_idx ?? 0) &&
      pts[i].cum_dist_m - pts[j].cum_dist_m < 40
    ) {
      j--;
    }
    if ((pts[j].seg_idx ?? 0) !== (pts[i].seg_idx ?? 0)) continue;
    const dd = pts[i].cum_dist_m - pts[j].cum_dist_m;
    if (dd >= 5 && pts[j].has_ele) {
      const g = ((pts[i].ele - pts[j].ele) / dd) * 100;
      pts[i].grade_pct = Math.max(-60, Math.min(60, Math.round(g * 10) / 10));
    }
  }
  return pts;
}

function buildBasePoints(
  tracks: Track[],
  trackPoints: Record<number, DetailPoint[]>,
): { basePoints: ComposedPoint[]; mainTracks: Track[] } {
  let mainTracks = tracks
    .filter((t) => !t.track_role || t.track_role === 'main')
    .sort((a, b) => (a.day_order ?? 999999) - (b.day_order ?? 999999) || a.id - b.id);

  if (mainTracks.length === 0 && tracks.length > 0) {
    mainTracks = [tracks[0]];
  }

  const out: ComposedPoint[] = [];
  let segCounter = 0;

  for (const tr of mainTracks) {
    const pts = trackPoints[tr.id];
    if (!pts || pts.length === 0) continue;
    const col = tr.color && tr.color !== '#38bdf8' ? tr.color : roleColor('main');

    for (let i = 0; i < pts.length; i++) {
      const p = pts[i];
      if (out.length > 0) {
        const prev = out[out.length - 1];
        const gap = haversineM(prev.lat, prev.lon, p.lat, p.lon);
        if (i === 0 && gap < 2) {
          continue; // deduplicate seamless day boundary
        }
        if (i > 0 && (p.seg_idx ?? 0) !== (pts[i - 1].seg_idx ?? 0) && gap > 250) {
          segCounter++;
        } else if (i === 0 && gap > 500) {
          segCounter++;
        }
      }
      out.push({
        lat: p.lat,
        lon: p.lon,
        ele: p.ele,
        has_ele: p.has_ele,
        cum_dist_m: 0,
        grade_pct: 0,
        seg_idx: segCounter,
        trackId: tr.id,
        role: 'main',
        color: col,
      });
    }
  }

  recomputeCumAndGrade(out);
  return { basePoints: out, mainTracks };
}

function spliceVariantsIntoBase(
  basePoints: ComposedPoint[],
  activeVariants: VariantAnalysis[],
): {
  composedPoints: ComposedPoint[];
  activeSpans: ComposedSpan[];
  bypassedSpans: BypassedSpan[];
} {
  if (basePoints.length === 0) {
    return { composedPoints: [], activeSpans: [], bypassedSpans: [] };
  }

  const sorted = [...activeVariants]
    .filter((v) => v.mode !== 'detached' && v.startIdx >= 0)
    .sort((a, b) => a.startIdx - b.startIdx);

  // Guard against overlapping variants if caller passed any
  const nonOverlapping: VariantAnalysis[] = [];
  for (const v of sorted) {
    if (nonOverlapping.length === 0) {
      nonOverlapping.push(v);
    } else {
      const prev = nonOverlapping[nonOverlapping.length - 1];
      if (v.startIdx >= prev.endIdx && prev.mode !== 'bailout') {
        nonOverlapping.push(v);
      }
    }
  }

  const composedPoints: ComposedPoint[] = [];
  const activeSpans: ComposedSpan[] = [];
  const bypassedSpans: BypassedSpan[] = [];

  const pushPoint = (pt: ComposedPoint) => {
    composedPoints.push({
      ...pt,
      seg_idx: 0,
    });
  };

  let cursor = 0;

  const emitMainSlice = (fromIdx: number, toIdx: number) => {
    if (toIdx < fromIdx || fromIdx >= basePoints.length) return;
    const clampedTo = Math.min(basePoints.length - 1, toIdx);
    const spanStart = composedPoints.length;
    const coords: [number, number][] = [];
    for (let i = fromIdx; i <= clampedTo; i++) {
      const bp = basePoints[i];
      if (
        composedPoints.length > 0 &&
        i === fromIdx &&
        haversineM(
          composedPoints[composedPoints.length - 1].lat,
          composedPoints[composedPoints.length - 1].lon,
          bp.lat,
          bp.lon,
        ) < 1.5
      ) {
        coords.push([bp.lon, bp.lat]);
        continue;
      }
      pushPoint(bp);
      coords.push([bp.lon, bp.lat]);
    }
    const spanEnd = composedPoints.length - 1;
    if (coords.length >= 2 && spanEnd >= spanStart) {
      const startPtIdx = Math.max(0, spanStart - (spanStart > 0 ? 1 : 0));
      activeSpans.push({
        trackId: basePoints[fromIdx].trackId,
        name: 'Main Route',
        role: 'main',
        color: basePoints[fromIdx].color,
        startIdx: startPtIdx,
        endIdx: spanEnd,
        coords,
      });
    }
  };

  for (const v of nonOverlapping) {
    // Emit main up to branch point (inclusive)
    if (v.startIdx >= cursor) {
      emitMainSlice(cursor, v.startIdx);
    }

    // Record bypassed main stretch
    const bypassEnd = Math.min(basePoints.length - 1, v.endIdx);
    if (bypassEnd > v.startIdx) {
      const bCoords: [number, number][] = [];
      for (let i = v.startIdx; i <= bypassEnd; i++) {
        bCoords.push([basePoints[i].lon, basePoints[i].lat]);
      }
      bypassedSpans.push({
        variantTrackId: v.track.id,
        coords: bCoords,
        startCumDistM: basePoints[v.startIdx].cum_dist_m,
        endCumDistM: basePoints[bypassEnd].cum_dist_m,
      });
    }

    // Emit variant span connected cleanly from branch point
    const varSpanStart = Math.max(0, composedPoints.length - 1);
    const vCoords: [number, number][] = [];
    if (composedPoints.length > 0) {
      const anchor = composedPoints[composedPoints.length - 1];
      vCoords.push([anchor.lon, anchor.lat]);
    }
    for (let i = 0; i < v.orientedPoints.length; i++) {
      const vp = v.orientedPoints[i];
      if (
        composedPoints.length > 0 &&
        i === 0 &&
        haversineM(
          composedPoints[composedPoints.length - 1].lat,
          composedPoints[composedPoints.length - 1].lon,
          vp.lat,
          vp.lon,
        ) < 2
      ) {
        continue;
      }
      pushPoint({
        lat: vp.lat,
        lon: vp.lon,
        ele: vp.ele,
        has_ele: vp.has_ele,
        cum_dist_m: 0,
        grade_pct: 0,
        seg_idx: 0,
        trackId: v.track.id,
        role: v.role,
        color: v.color,
      });
      vCoords.push([vp.lon, vp.lat]);
    }

    // For a splice (not a bailout), bridge cleanly to the rejoin point on main
    if (v.mode === 'splice' && bypassEnd < basePoints.length) {
      const rejoin = basePoints[bypassEnd];
      const last = composedPoints[composedPoints.length - 1];
      if (!last || haversineM(last.lat, last.lon, rejoin.lat, rejoin.lon) >= 2) {
        pushPoint({
          ...rejoin,
          trackId: v.track.id,
          role: v.role,
          color: v.color,
        });
        vCoords.push([rejoin.lon, rejoin.lat]);
      }
    }

    const varSpanEnd = composedPoints.length - 1;
    if (vCoords.length >= 2 && varSpanEnd >= varSpanStart) {
      activeSpans.push({
        trackId: v.track.id,
        name: v.track.name,
        role: v.role,
        color: v.color,
        startIdx: varSpanStart,
        endIdx: varSpanEnd,
        coords: vCoords,
      });
    }

    if (v.mode === 'bailout') {
      cursor = basePoints.length;
      break;
    }
    cursor = bypassEnd;
  }

  if (cursor < basePoints.length - 1) {
    emitMainSlice(cursor, basePoints.length - 1);
  } else if (cursor === 0 && nonOverlapping.length === 0) {
    emitMainSlice(0, basePoints.length - 1);
  }

  recomputeCumAndGrade(composedPoints);
  return { composedPoints, activeSpans, bypassedSpans };
}

export function variantsConflict(a: VariantAnalysis, b: VariantAnalysis): boolean {
  if (a.mode === 'detached' || b.mode === 'detached') return false;
  if (a.track.id === b.track.id) return false;
  return a.startIdx < b.endIdx && b.startIdx < a.endIdx;
}

export function toggleVariantSelection(
  currentActiveIds: number[],
  toggleId: number,
  analyses: VariantAnalysis[],
): { nextIds: number[]; added: boolean; replacedNames: string[] } {
  if (currentActiveIds.includes(toggleId)) {
    return {
      nextIds: currentActiveIds.filter((id) => id !== toggleId),
      added: false,
      replacedNames: [],
    };
  }
  const target = analyses.find((v) => v.track.id === toggleId);
  if (!target || target.mode === 'detached') {
    return { nextIds: currentActiveIds, added: false, replacedNames: [] };
  }

  const replacedNames: string[] = [];
  const kept: number[] = [];
  for (const id of currentActiveIds) {
    const existing = analyses.find((v) => v.track.id === id);
    if (existing && variantsConflict(existing, target)) {
      replacedNames.push(existing.track.name);
    } else {
      kept.push(id);
    }
  }
  kept.push(toggleId);
  return { nextIds: kept, added: true, replacedNames };
}

function minDistToCoordLines(lat: number, lon: number, lines: [number, number][][]): number {
  let best = Infinity;
  for (const coords of lines) {
    for (let i = 0; i < coords.length; i++) {
      const d = haversineM(lat, lon, coords[i][1], coords[i][0]);
      if (d < best) best = d;
    }
  }
  return best;
}

/**
 * Memoizable first pass: builds the continuous base main track, snaps all variant endpoints
 * onto main, determines reverse orientation, and computes per-variant solo deltas.
 * Only re-runs when the project's tracks or point arrays change (not on checkbox toggles).
 */
export function analyzeProjectRoute(
  tracks: Track[],
  trackPoints: Record<number, DetailPoint[]>,
): ProjectRouteAnalysis | null {
  if (tracks.length === 0) return null;

  const { basePoints, mainTracks } = buildBasePoints(tracks, trackPoints);
  if (basePoints.length < 2) return null;

  const baseStats = computeSegmentStats(basePoints);
  const mainTrackIds = new Set(mainTracks.map((t) => t.id));

  // Analyze every non-main track in the project
  const variants: VariantAnalysis[] = [];
  for (const tr of tracks) {
    if (mainTrackIds.has(tr.id)) continue;
    const role: Exclude<TrackRole, 'main'> =
      tr.track_role === 'shortcut' || tr.track_role === 'alternative' || tr.track_role === 'bailout'
        ? tr.track_role
        : 'alternative';
    const pts = trackPoints[tr.id] ?? [];
    const color = roleColor(role);
    const coords: [number, number][] = pts.map((p) => [p.lon, p.lat]);

    if (pts.length < 2) {
      variants.push({
        track: tr,
        role,
        color,
        mode: 'detached',
        reversed: false,
        startIdx: -1,
        endIdx: -1,
        startSnapM: Infinity,
        endSnapM: Infinity,
        startKmOnMain: 0,
        endKmOnMain: 0,
        midpoint: interpolatePolylineMidpoint(pts),
        variantDistM: tr.distance_m,
        variantAscentM: tr.ascent_m,
        variantDescentM: tr.descent_m,
        deltaDistM: 0,
        deltaAscentM: 0,
        deltaDescentM: 0,
        orientedPoints: pts,
        coords,
      });
      continue;
    }

    const startSnap = nearestPointIndex(basePoints, pts[0].lat, pts[0].lon);
    let endSnap = nearestPointIndex(basePoints, pts[pts.length - 1].lat, pts[pts.length - 1].lon);

    // Loop disambiguation: if start & end collapsed onto same point near a loop junction, search further along main
    if (
      role !== 'bailout' &&
      startSnap.distM <= SNAP_MAX_M &&
      endSnap.distM <= SNAP_MAX_M &&
      Math.abs(startSnap.idx - endSnap.idx) < 2 &&
      basePoints.length > 20
    ) {
      const margin = Math.max(4, Math.floor(basePoints.length * 0.05));
      const altEnd = nearestPointIndex(basePoints, pts[pts.length - 1].lat, pts[pts.length - 1].lon, [
        Math.max(0, startSnap.idx - margin),
        Math.min(basePoints.length - 1, startSnap.idx + margin),
      ]);
      if (altEnd.idx >= 0 && altEnd.distM <= SNAP_MAX_M) {
        endSnap = altEnd;
      }
    }

    let mode: 'splice' | 'bailout' | 'detached' = 'detached';
    let reversed = false;
    let startIdx = -1;
    let endIdx = -1;
    let startSnapM = startSnap.distM;
    let endSnapM = endSnap.distM;

    if (role === 'bailout') {
      if (Math.min(startSnap.distM, endSnap.distM) <= SNAP_MAX_M) {
        mode = 'bailout';
        if (endSnap.distM < startSnap.distM) {
          reversed = true;
          startIdx = endSnap.idx;
          startSnapM = endSnap.distM;
          endSnapM = startSnap.distM;
        } else {
          startIdx = startSnap.idx;
        }
        endIdx = basePoints.length - 1;
      }
    } else if (
      startSnap.distM <= SNAP_MAX_M &&
      endSnap.distM <= SNAP_MAX_M &&
      Math.abs(startSnap.idx - endSnap.idx) >= 2
    ) {
      mode = 'splice';
      if (startSnap.idx > endSnap.idx) {
        reversed = true;
        startIdx = endSnap.idx;
        endIdx = startSnap.idx;
        startSnapM = endSnap.distM;
        endSnapM = startSnap.distM;
      } else {
        startIdx = startSnap.idx;
        endIdx = endSnap.idx;
      }
    } else if (Math.min(startSnap.distM, endSnap.distM) <= SNAP_MAX_M) {
      // Only one endpoint touches main: acts like an alternate finish / bailout
      mode = 'bailout';
      if (endSnap.distM < startSnap.distM) {
        reversed = true;
        startIdx = endSnap.idx;
        startSnapM = endSnap.distM;
        endSnapM = startSnap.distM;
      } else {
        startIdx = startSnap.idx;
      }
      endIdx = basePoints.length - 1;
    }

    const orientedPoints = reversed
      ? recomputeCumAndGrade([...pts].reverse().map((p) => ({ ...p })))
      : pts;
    const varStats = computeSegmentStats(orientedPoints);

    const analysis: VariantAnalysis = {
      track: tr,
      role,
      color,
      mode,
      reversed,
      startIdx,
      endIdx,
      startSnapM,
      endSnapM,
      startKmOnMain: startIdx >= 0 ? basePoints[startIdx].cum_dist_m / 1000 : 0,
      endKmOnMain: endIdx >= 0 ? basePoints[endIdx].cum_dist_m / 1000 : 0,
      midpoint: interpolatePolylineMidpoint(orientedPoints),
      variantDistM: varStats.distanceM,
      variantAscentM: varStats.ascentM,
      variantDescentM: varStats.descentM,
      deltaDistM: 0,
      deltaAscentM: 0,
      deltaDescentM: 0,
      orientedPoints,
      coords: orientedPoints.map((p) => [p.lon, p.lat]),
    };

    if (mode !== 'detached') {
      const solo = spliceVariantsIntoBase(basePoints, [analysis]);
      const soloStats = computeSegmentStats(solo.composedPoints);
      analysis.deltaDistM = soloStats.distanceM - baseStats.distanceM;
      analysis.deltaAscentM = soloStats.ascentM - baseStats.ascentM;
      analysis.deltaDescentM = soloStats.descentM - baseStats.descentM;
    }

    variants.push(analysis);
  }

  variants.sort((a, b) => {
    if (a.mode === 'detached' && b.mode !== 'detached') return 1;
    if (b.mode === 'detached' && a.mode !== 'detached') return -1;
    if (a.startIdx !== b.startIdx) return a.startIdx - b.startIdx;
    return a.track.name.localeCompare(b.track.name);
  });

  return { basePoints, baseStats, variants };
}

/**
 * Fast second pass: splices the selected variant IDs into the cached analysis and projects waypoints.
 */
export function composeFromAnalysis(
  analysis: ProjectRouteAnalysis | null,
  waypoints: Waypoint[],
  activeVariantIds: number[],
): ComposedProjectRoute | null {
  if (!analysis) return null;
  const { basePoints, baseStats, variants } = analysis;

  const activeSet = new Set(activeVariantIds);
  const chosenVariants = variants.filter((v) => activeSet.has(v.track.id) && v.mode !== 'detached');

  const { composedPoints, activeSpans, bypassedSpans } = spliceVariantsIntoBase(
    basePoints,
    chosenVariants,
  );
  const composedStats = computeSegmentStats(composedPoints);

  const inactiveVariants = variants
    .filter((v) => !activeSet.has(v.track.id))
    .map((v) => ({
      analysis: v,
      coords: v.coords,
    }));

  // Project waypoints onto active composed route vs bypassed main spans
  const bypassedLines = bypassedSpans.map((b) => b.coords);
  const onRouteRaw: {
    waypoint: Waypoint;
    ptIdx: number;
    cumDistM: number;
    distToRouteM: number;
  }[] = [];
  const bypassedItems: ItineraryWaypoint[] = [];
  const bypassedWaypointIds = new Set<number>();

  for (const w of waypoints) {
    const nearActive = nearestPointIndex(composedPoints, w.lat, w.lon);
    const distBypassed =
      bypassedLines.length > 0 ? minDistToCoordLines(w.lat, w.lon, bypassedLines) : Infinity;

    let onRoute = nearActive.idx >= 0 && nearActive.distM <= ON_ROUTE_WPT_MAX_M;
    if (onRoute && nearActive.distM > 650 && distBypassed + 200 < nearActive.distM) {
      onRoute = false;
    }

    if (onRoute) {
      onRouteRaw.push({
        waypoint: w,
        ptIdx: nearActive.idx,
        cumDistM: composedPoints[nearActive.idx].cum_dist_m,
        distToRouteM: nearActive.distM,
      });
    } else {
      if (w.id && w.id > 0) bypassedWaypointIds.add(w.id);
      bypassedItems.push({
        waypoint: w,
        status: 'bypassed',
        ptIdx: -1,
        cumDistM: -1,
        legDistM: 0,
        legAscentM: 0,
        distToRouteM: nearActive.distM,
      });
    }
  }

  onRouteRaw.sort((a, b) => a.ptIdx - b.ptIdx);

  const onRouteItems: ItineraryWaypoint[] = onRouteRaw.map((item, i) => {
    const prevIdx = i === 0 ? 0 : onRouteRaw[i - 1].ptIdx;
    const legSlice = composedPoints.slice(prevIdx, item.ptIdx + 1);
    const legStats = computeSegmentStats(legSlice);
    return {
      waypoint: item.waypoint,
      status: 'on-route',
      ptIdx: item.ptIdx,
      cumDistM: item.cumDistM,
      legDistM: legStats.distanceM,
      legAscentM: legStats.ascentM,
      distToRouteM: item.distToRouteM,
    };
  });

  bypassedItems.sort((a, b) => (a.waypoint.name || '').localeCompare(b.waypoint.name || ''));

  return {
    basePoints,
    baseStats,
    composedStats,
    deltaDistM: composedStats.distanceM - baseStats.distanceM,
    deltaAscentM: composedStats.ascentM - baseStats.ascentM,
    deltaDescentM: composedStats.descentM - baseStats.descentM,
    hasActiveVariants: chosenVariants.length > 0,
    activeVariantIds: chosenVariants.map((v) => v.track.id),
    composedPoints,
    activeSpans,
    bypassedSpans,
    inactiveVariants,
    variants,
    itinerary: [...onRouteItems, ...bypassedItems],
    onRouteWaypoints: onRouteItems.map((i) => i.waypoint),
    bypassedWaypointIds,
  };
}

export function composeProjectRoute(
  tracks: Track[],
  trackPoints: Record<number, DetailPoint[]>,
  waypoints: Waypoint[],
  activeVariantIds: number[],
): ComposedProjectRoute | null {
  return composeFromAnalysis(analyzeProjectRoute(tracks, trackPoints), waypoints, activeVariantIds);
}

export function getVariantHoverPreview(
  route: ComposedProjectRoute | null,
  hoveredVariantId: number | null,
): {
  variantCoords: [number, number][];
  color: string;
  replacedMainCoords: [number, number][];
} | null {
  if (!route || !hoveredVariantId) return null;
  const v = route.variants.find((x) => x.track.id === hoveredVariantId);
  if (!v) return null;
  const replacedMainCoords: [number, number][] = [];
  if (v.mode !== 'detached' && v.startIdx >= 0 && v.endIdx > v.startIdx) {
    const end = Math.min(route.basePoints.length - 1, v.endIdx);
    for (let i = v.startIdx; i <= end; i++) {
      replacedMainCoords.push([route.basePoints[i].lon, route.basePoints[i].lat]);
    }
  }
  return {
    variantCoords: v.coords,
    color: v.color,
    replacedMainCoords,
  };
}
