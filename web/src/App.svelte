<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from './lib/api';
  import MapCanvas from './lib/components/MapCanvas.svelte';
  import OverlayDrawer from './lib/components/OverlayDrawer.svelte';
  import ElevationBar from './lib/components/ElevationBar.svelte';
  import PlaceSearch from './lib/components/PlaceSearch.svelte';
  import Sidebar, { type SidebarTab } from './lib/components/Sidebar.svelte';
  import {
    computeSegmentStats,
    gradeColorForPct,
    haversineM,
    roleColor,
    type DetailPoint,
    type Facets,
    type GeocodeResult,
    type HealthInfo,
    type ImportReport,
    type OverlayState,
    type POI,
    type RouteNode,
    type RouteSegmentData,
    type RoutingMode,
    type RoutingProfile,
    type Track,
    type TrackDetail,
    type TrackFilters,
    type TrackRole,
    type Trip,
    type TripDetail,
    type Waypoint,
    type WaypointCategory,
    type WaypointIconId,
  } from './lib/types';
  import {
    analyzeProjectRoute,
    composeFromAnalysis,
    toggleVariantSelection,
    type ComposedProjectRoute,
    type ProjectRouteAnalysis,
  } from './lib/routeComposer';
  import { buildComposedGPX, downloadTextFile, slugifyFilename } from './lib/gpxExport';
  import { categoryForIcon, resolveWaypointIcon } from './lib/waypointIcons';

  let mapRef: MapCanvas | null = $state(null);

  // App UI state
  let sidebarOpen = $state(typeof window !== 'undefined' ? window.innerWidth > 900 : true);
  let activeTab = $state<SidebarTab>('archive');
  let toast = $state<string>('');
  let toastTimer: ReturnType<typeof setTimeout> | null = null;

  // Data state
  let health = $state<HealthInfo | null>(null);
  let facets = $state<Facets>({ countries: [], activities: [], years: [], sources: [] });
  let filters = $state<TrackFilters>({
    country: '',
    activity_type: '',
    year: '',
    source: '',
    status: '',
    q: '',
  });
  let tracks = $state<Track[]>([]);
  let trips = $state<Trip[]>([]);
  let allTracksGeoJSON = $state<GeoJSON.FeatureCollection>({
    type: 'FeatureCollection',
    features: [],
  });

  // Active inspection state
  let activeTrackDetail = $state<TrackDetail | null>(null);
  let activeTripDetail = $state<TripDetail | null>(null);
  let activeTripDaysCoords = $state<
    { id: number; name: string; color: string; role?: string; lines: [number, number][][] }[]
  >([]);
  let projectTrackPoints = $state<Record<number, DetailPoint[]>>({});
  let activeVariantIds = $state<number[]>([]);
  let editingTrackId = $state<number | null>(null);
  let hoveredVariantId = $state<number | null>(null);
  let projectProfileMode = $state<'composed' | 'track'>('composed');
  let elevationOpen = $state(true);
  let selectionIsManual = $state(false);
  let lastAutoRequestedKey = '';
  let selectSeq = 0;
  let shareDir = $state<string>(
    typeof window !== 'undefined' ? window.localStorage.getItem('gpx-atlas-share-dir') || '' : '',
  );

  // Overlay state
  let overlays = $state<OverlayState>({
    baseMap: 'osm',
    secondaryBase: '',
    secondaryBaseOpacity: 0.45,
    slopeEnabled: false,
    slopeOpacity: 0.65,
    gradeEnabled: false,
    gradeOpacity: 0.62,
    routeGradeEnabled: false,
    showAllGpx: true,
    allGpxOpacity: 0.9,
    colorMode: 'activity',
    poiCategories: [],
    poiIncludeOSM: true,
    poiIncludeArchive: true,
  });

  // POIs & place search state
  let currentBBox = $state<[number, number, number, number] | null>(null);
  let searchPlace = $state<GeocodeResult | null>(null);
  let discoveredPOIs = $state<POI[]>([]);
  let poiNotice = $state('');

  const mapCenter = $derived<[number, number] | null>(
    currentBBox
      ? [(currentBBox[0] + currentBBox[2]) / 2, (currentBBox[1] + currentBBox[3]) / 2]
      : null,
  );

  // Route planner state (with full undo/redo snapshots)
  interface PlannerSnapshot {
    nodes: RouteNode[];
    segments: RouteSegmentData[];
  }
  let routingMode = $state<RoutingMode>('follow');
  let routingProfile = $state<RoutingProfile>('hiking');
  let planRole = $state<TrackRole>('main');
  let planTripId = $state<number | null>(null);
  let planEditingSource = $state('');
  let planDraftSeed = $state<{ key: number; name: string; country: string; activity: string } | null>(
    null,
  );
  let plannerNodes = $state<RouteNode[]>([]);
  let plannerSegments = $state<RouteSegmentData[]>([]);
  let plannerWaypoints = $state<Waypoint[]>([]);
  let undoStack = $state<PlannerSnapshot[]>([]);
  let redoStack = $state<PlannerSnapshot[]>([]);
  let routingBusy = $state(false);

  // Elevation & multi-day split state
  let splitMode = $state(false);
  let splitIndices = $state<number[]>([]);
  let savingSplit = $state(false);
  let hoverIndex = $state<number | null>(null);
  let selectionRange = $state<[number, number] | null>(null);

  // Add waypoint state
  let addingWaypointMode = $state(false);
  let newWptIcon = $state<WaypointIconId>('camp');
  let newWptName = $state('');
  let newWptDesc = $state('');

  // Import state
  let importBusy = $state(false);
  let importReport = $state<ImportReport | null>(null);

  function notify(msg: string) {
    toast = msg;
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toast = '';
    }, 4200);
  }

  // Flatten planner segments into a unified DetailPoint[] with continuous cumulative distance
  const plannerPoints = $derived.by<DetailPoint[]>(() => {
    const out: DetailPoint[] = [];
    let cum = 0;
    for (const seg of plannerSegments) {
      for (let i = 0; i < seg.points.length; i++) {
        if (i === 0 && out.length > 0) continue;
        const p = seg.points[i];
        if (out.length > 0) {
          const prev = out[out.length - 1];
          cum += haversineM(prev.lat, prev.lon, p.lat, p.lon);
        }
        out.push({
          ...p,
          cum_dist_m: Math.round(cum * 10) / 10,
        });
      }
    }
    // Recompute smoothed grade
    for (let i = 1; i < out.length; i++) {
      if (!out[i].has_ele) continue;
      let j = i - 1;
      while (j > 0 && out[i].cum_dist_m - out[j].cum_dist_m < 40) j--;
      const dd = out[i].cum_dist_m - out[j].cum_dist_m;
      if (dd >= 5 && out[j].has_ele) {
        const g = ((out[i].ele - out[j].ele) / dd) * 100;
        out[i].grade_pct = Math.max(-60, Math.min(60, Math.round(g * 10) / 10));
      }
    }
    return out;
  });

  const plannerStats = $derived(computeSegmentStats(plannerPoints));

  const isPlanningActive = $derived(activeTab === 'plan' || plannerNodes.length > 0 && !activeTrackDetail && !activeTripDetail);

  // Memoized 2-stage route composition: variant snapping/delta analysis only runs when tracks/points change;
  // toggling checkboxes only runs the fast splice & waypoint itinerary pass.
  const projectAnalysis = $derived.by<ProjectRouteAnalysis | null>(() => {
    if (!activeTripDetail) return null;
    return analyzeProjectRoute(activeTripDetail.tracks, projectTrackPoints);
  });

  const composedRoute = $derived.by<ComposedProjectRoute | null>(() => {
    if (!activeTripDetail || !projectAnalysis) return null;
    return composeFromAnalysis(projectAnalysis, activeTripDetail.waypoints, activeVariantIds);
  });

  const showingSingleProjectTrackProfile = $derived(
    Boolean(
      composedRoute &&
        editingTrackId !== null &&
        projectProfileMode === 'track' &&
        activeTrackDetail &&
        activeTrackDetail.track.id === editingTrackId,
    ),
  );

  const activePoints = $derived.by<DetailPoint[]>(() => {
    if (activeTab === 'plan' && plannerPoints.length >= 2) return plannerPoints;
    if (composedRoute && !showingSingleProjectTrackProfile && composedRoute.composedPoints.length >= 2) {
      return composedRoute.composedPoints;
    }
    if (activeTrackDetail) return activeTrackDetail.points;
    if (plannerPoints.length >= 2) return plannerPoints;
    return [];
  });

  const activeTitle = $derived.by(() => {
    if (activeTab === 'plan' && plannerPoints.length >= 2) return 'Planned Route';
    if (composedRoute && !showingSingleProjectTrackProfile && activeTripDetail) {
      return activeTripDetail.trip.name;
    }
    if (activeTrackDetail) return activeTrackDetail.track.name;
    if (plannerPoints.length >= 2) return 'Planned Route';
    return '';
  });

  const activeWaypoints = $derived.by<Waypoint[]>(() => {
    if (activeTab === 'plan') return plannerWaypoints;
    if (activeTripDetail) return activeTripDetail.waypoints;
    if (activeTrackDetail) return activeTrackDetail.waypoints;
    return plannerWaypoints;
  });

  const elevationWaypoints = $derived.by<Waypoint[]>(() => {
    if (activeTab === 'plan') return plannerWaypoints;
    if (composedRoute && !showingSingleProjectTrackProfile) {
      return composedRoute.onRouteWaypoints;
    }
    if (activeTrackDetail) return activeTrackDetail.waypoints;
    return activeWaypoints;
  });

  const elevationComposedSpans = $derived.by(() => {
    if (overlays.routeGradeEnabled && activePoints.length >= 2) {
      const spans: {
        startIdx: number;
        endIdx: number;
        color: string;
        role: TrackRole;
        name: string;
      }[] = [];
      let start = 0;
      let curColor = gradeColorForPct(activePoints[1].grade_pct);
      for (let i = 1; i < activePoints.length; i++) {
        const col = gradeColorForPct(activePoints[i].grade_pct);
        if (col !== curColor) {
          spans.push({ startIdx: start, endIdx: i - 1, color: curColor, role: 'main', name: '' });
          start = i - 1;
          curColor = col;
        }
      }
      spans.push({
        startIdx: start,
        endIdx: activePoints.length - 1,
        color: curColor,
        role: 'main',
        name: '',
      });
      return spans;
    }
    if (activeTab === 'plan' || showingSingleProjectTrackProfile || !composedRoute) return [];
    return composedRoute.activeSpans.map((sp) => ({
      startIdx: sp.startIdx,
      endIdx: sp.endIdx,
      color: sp.color,
      role: sp.role,
      name: sp.name,
    }));
  });

  const elevationDeltaBadge = $derived.by(() => {
    if (activeTab === 'plan' || showingSingleProjectTrackProfile || !composedRoute?.hasActiveVariants) {
      return null;
    }
    return {
      distM: composedRoute.deltaDistM,
      ascentM: composedRoute.deltaAscentM,
    };
  });

  const elevationProfileToggle = $derived.by(() => {
    if (
      activeTab === 'plan' ||
      !composedRoute ||
      editingTrackId === null ||
      !activeTrackDetail ||
      activeTrackDetail.track.id !== editingTrackId
    ) {
      return null;
    }
    return {
      mode: projectProfileMode,
      trackName: activeTrackDetail.track.name,
      onChange: (m: 'composed' | 'track') => {
        projectProfileMode = m;
        selectionRange = null;
        hoverIndex = null;
        splitIndices = [];
      },
    };
  });

  const activeElevationStats = $derived(
    activePoints.length >= 2 ? computeSegmentStats(activePoints) : null,
  );

  const interactionMode = $derived.by<'browse' | 'plan' | 'waypoint' | 'split'>(() => {
    if (addingWaypointMode) return 'waypoint';
    if (splitMode) return 'split';
    if (activeTab === 'plan') return 'plan';
    return 'browse';
  });

  const hasTargetForImport = $derived(
    Boolean(activeTrackDetail || activeTripDetail || activeTab === 'plan'),
  );

  const targetLabel = $derived.by(() => {
    if (activeTab === 'plan') return 'Planned Route';
    if (activeTrackDetail) return activeTrackDetail.track.name;
    if (activeTripDetail) return activeTripDetail.trip.name;
    return 'Project';
  });

  async function refreshAll() {
    try {
      const [h, fc, tp, tr, gj] = await Promise.all([
        api.health(),
        api.facets(),
        api.listTrips(),
        api.listTracks(filters),
        api.tracksGeoJSON(filters),
      ]);
      health = h;
      if (!shareDir && h.share_dir) {
        shareDir = h.share_dir;
      }
      facets = fc;
      trips = tp;
      tracks = tr;
      allTracksGeoJSON = gj;
    } catch (err) {
      notify(`Failed loading archive: ${(err as Error).message}`);
    }
  }

  async function refreshFilteredTracks() {
    try {
      const [tr, gj] = await Promise.all([api.listTracks(filters), api.tracksGeoJSON(filters)]);
      tracks = tr;
      allTracksGeoJSON = gj;
    } catch (err) {
      notify(`Filter error: ${(err as Error).message}`);
    }
  }

  async function refreshPOIs() {
    if (!currentBBox || overlays.poiCategories.length === 0) {
      discoveredPOIs = [];
      poiNotice = '';
      return;
    }
    try {
      const res = await api.queryPOIs({
        categories: overlays.poiCategories,
        bbox: currentBBox,
        includeOSM: overlays.poiIncludeOSM,
        includeArchive: overlays.poiIncludeArchive,
      });
      discoveredPOIs = res.pois;
      poiNotice = res.notice ?? '';
    } catch (err) {
      poiNotice = (err as Error).message;
    }
  }

  // Re-fetch POIs when categories, sources, or bbox change
  $effect(() => {
    const _cats = overlays.poiCategories.join(',');
    const _osm = overlays.poiIncludeOSM;
    const _arc = overlays.poiIncludeArchive;
    const _bb = currentBBox?.join(',');
    if (_cats && _bb) {
      void refreshPOIs();
    } else {
      discoveredPOIs = [];
      poiNotice = '';
    }
  });

  onMount(() => {
    void refreshAll();
    const onKey = (e: KeyboardEvent) => {
      if (
        document.activeElement instanceof HTMLInputElement ||
        document.activeElement instanceof HTMLTextAreaElement ||
        document.activeElement instanceof HTMLSelectElement
      ) {
        return;
      }
      if (e.key === 'Escape') {
        addingWaypointMode = false;
        splitMode = false;
        selectionRange = null;
      } else if (activeTab === 'plan') {
        if (e.key === 'f' || e.key === 'F') routingMode = 'follow';
        else if (e.key === 'd' || e.key === 'D') routingMode = 'direct';
        else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z') {
          e.preventDefault();
          handleUndo();
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  // --- Track & Project selection ---

  function buildProjectTrackCoords(projectTracks: Track[]) {
    const featById = new Map<number, [number, number][][]>();
    for (const f of allTracksGeoJSON.features) {
      if (f.geometry.type === 'LineString') {
        featById.set(Number(f.id), [f.geometry.coordinates as [number, number][]]);
      } else if (f.geometry.type === 'MultiLineString') {
        featById.set(Number(f.id), f.geometry.coordinates as [number, number][][]);
      }
    }
    return projectTracks.map((tr) => ({
      id: tr.id,
      name: tr.name,
      color: roleColor(tr.track_role, tr.color),
      role: tr.track_role,
      lines: featById.get(tr.id) ?? [],
    }));
  }

  async function hydrateProjectPoints(
    proj: TripDetail,
    seq: number,
    preloaded?: TrackDetail | null,
  ): Promise<Map<number, TrackDetail>> {
    const map = new Map<number, TrackDetail>();
    if (preloaded) {
      map.set(preloaded.track.id, preloaded);
    }
    const toFetch = proj.tracks.filter((tr) => !map.has(tr.id));
    const fetched = await Promise.all(
      toFetch.map((tr) => api.getTrack(tr.id).catch(() => null)),
    );
    if (seq !== selectSeq) return map;
    for (const d of fetched) {
      if (d) map.set(d.track.id, d);
    }
    const ptsRec: Record<number, DetailPoint[]> = {};
    const updatedTracks = proj.tracks.map((tr) => {
      const det = map.get(tr.id);
      if (det) {
        ptsRec[tr.id] = det.points;
        return det.track;
      }
      return tr;
    });
    projectTrackPoints = ptsRec;
    if (activeTripDetail?.trip.id === proj.trip.id) {
      activeTripDetail = {
        ...activeTripDetail,
        tracks: updatedTracks,
      };
      activeTripDaysCoords = buildProjectTrackCoords(updatedTracks);
    }
    return map;
  }

  function pickDefaultProjectTrack(projectTracks: Track[]): Track | null {
    if (projectTracks.length === 0) return null;
    return projectTracks.find((tr) => !tr.track_role || tr.track_role === 'main') ?? projectTracks[0];
  }

  function fitTracksBounds(list: Track[]) {
    let minLon = Infinity,
      minLat = Infinity,
      maxLon = -Infinity,
      maxLat = -Infinity;
    for (const tr of list) {
      if (!tr.min_lon && !tr.max_lon && !tr.min_lat && !tr.max_lat) continue;
      if (tr.min_lon < minLon) minLon = tr.min_lon;
      if (tr.min_lat < minLat) minLat = tr.min_lat;
      if (tr.max_lon > maxLon) maxLon = tr.max_lon;
      if (tr.max_lat > maxLat) maxLat = tr.max_lat;
    }
    if (Number.isFinite(minLon)) {
      mapRef?.fitBounds(minLon, minLat, maxLon, maxLat);
    }
  }

  async function handleSelectTrack(
    id: number,
    opts: { fit?: boolean; manual?: boolean; openEditor?: boolean } = {},
  ) {
    const fit = opts.fit ?? true;
    const manual = opts.manual ?? true;
    const openEditor = opts.openEditor ?? manual;
    const seq = ++selectSeq;
    try {
      const detail = await api.getTrack(id);
      if (seq !== selectSeq) return;
      selectionIsManual = manual;
      if (manual) {
        lastAutoRequestedKey = '';
      }
      activeTrackDetail = detail;
      // Sync freshly auto-filled elevation stats back into sidebar track list only if changed
      const existing = tracks.find((t) => t.id === detail.track.id);
      if (
        existing &&
        (existing.has_ele !== detail.track.has_ele ||
          existing.ascent_m !== detail.track.ascent_m ||
          existing.descent_m !== detail.track.descent_m ||
          existing.distance_m !== detail.track.distance_m)
      ) {
        tracks = tracks.map((t) => (t.id === detail.track.id ? detail.track : t));
      }

      // If this track belongs to a Project, keep (or load) the entire Project active alongside the focused track!
      const parentTripId = detail.track.trip_id ?? null;
      if (parentTripId) {
        const switchingProject = activeTripDetail?.trip.id !== parentTripId;
        if (switchingProject) {
          activeVariantIds = [];
          hoveredVariantId = null;
          projectProfileMode = 'composed';
          try {
            const proj = await api.getTrip(parentTripId);
            if (seq !== selectSeq) return;
            activeTripDetail = proj;
            activeTripDaysCoords = buildProjectTrackCoords(proj.tracks);
            await hydrateProjectPoints(proj, seq, detail);
            if (seq !== selectSeq) return;
          } catch {
            // Keep focused track even if project fetch fails
          }
        } else if (activeTripDetail) {
          projectTrackPoints = { ...projectTrackPoints, [detail.track.id]: detail.points };
          activeTripDetail = {
            ...activeTripDetail,
            tracks: activeTripDetail.tracks.map((t) =>
              t.id === detail.track.id ? detail.track : t,
            ),
          };
          activeTripDaysCoords = buildProjectTrackCoords(activeTripDetail.tracks);
        }
        editingTrackId = openEditor ? detail.track.id : null;
      } else {
        activeTripDetail = null;
        activeTripDaysCoords = [];
        projectTrackPoints = {};
        activeVariantIds = [];
        editingTrackId = null;
        hoveredVariantId = null;
        projectProfileMode = 'composed';
      }

      splitMode = false;
      splitIndices = [];
      selectionRange = null;
      hoverIndex = null;
      const tr = detail.track;
      if (fit && (tr.min_lon || tr.max_lon)) {
        mapRef?.fitBounds(tr.min_lon, tr.min_lat, tr.max_lon, tr.max_lat);
      }
    } catch (err) {
      if (seq === selectSeq) {
        if (!manual) lastAutoRequestedKey = '';
        notify(`Could not open track: ${(err as Error).message}`);
      }
    }
  }

  async function handleSelectTrip(
    id: number,
    opts: {
      fit?: boolean;
      manual?: boolean;
      focusTrackId?: number | null;
      openEditor?: boolean;
    } = {},
  ) {
    const fit = opts.fit ?? true;
    const manual = opts.manual ?? true;
    const seq = ++selectSeq;
    const switchingProject = activeTripDetail?.trip.id !== id;
    try {
      const detail = await api.getTrip(id);
      if (seq !== selectSeq) return;
      selectionIsManual = manual;
      if (manual) {
        lastAutoRequestedKey = '';
      }
      if (switchingProject) {
        activeVariantIds = [];
        editingTrackId = opts.openEditor && opts.focusTrackId ? opts.focusTrackId : null;
        hoveredVariantId = null;
        projectProfileMode = 'composed';
      } else {
        // Keep still-valid active variant toggles when refreshing the same project
        const validIds = new Set(
          detail.tracks.filter((t) => t.track_role && t.track_role !== 'main').map((t) => t.id),
        );
        activeVariantIds = activeVariantIds.filter((vid) => validIds.has(vid));
        if (opts.openEditor && opts.focusTrackId) {
          editingTrackId = opts.focusTrackId;
        } else if (editingTrackId && !detail.tracks.some((t) => t.id === editingTrackId)) {
          editingTrackId = null;
        }
      }

      activeTripDetail = detail;
      activeTripDaysCoords = buildProjectTrackCoords(detail.tracks);
      splitMode = false;
      splitIndices = [];
      selectionRange = null;
      hoverIndex = null;

      // Fit to full project bounds first when explicitly opened
      if (fit) {
        fitTracksBounds(detail.tracks);
      }

      // Hydrate all project track geometries in parallel for live Route Composer splicing, deltas, and elevation
      const detailsMap = await hydrateProjectPoints(detail, seq);
      if (seq !== selectSeq) return;

      const focusTarget =
        (opts.focusTrackId
          ? detail.tracks.find((tr) => tr.id === opts.focusTrackId)
          : null) ?? pickDefaultProjectTrack(detail.tracks);
      if (focusTarget) {
        activeTrackDetail = detailsMap.get(focusTarget.id) ?? null;
      } else {
        activeTrackDetail = null;
      }
    } catch (err) {
      if (seq === selectSeq) {
        if (!manual) lastAutoRequestedKey = '';
        notify(`Could not open project: ${(err as Error).message}`);
      }
    }
  }

  function handleToggleVariant(trackId: number) {
    if (!composedRoute) return;
    const res = toggleVariantSelection(activeVariantIds, trackId, composedRoute.variants);
    activeVariantIds = res.nextIds;
    projectProfileMode = 'composed';
    selectionRange = null;
    hoverIndex = null;
    splitIndices = [];
    if (res.replacedNames.length > 0) {
      const target = composedRoute.variants.find((v) => v.track.id === trackId);
      notify(
        `Switched to ${target?.track.name ?? 'variant'} (replaced ${res.replacedNames.join(', ')})`,
      );
    }
  }

  function handleResetVariants() {
    activeVariantIds = [];
    projectProfileMode = 'composed';
    selectionRange = null;
    hoverIndex = null;
    splitIndices = [];
  }

  async function handleEditProjectTrack(trackId: number | null) {
    if (trackId === null) {
      editingTrackId = null;
      projectProfileMode = 'composed';
      return;
    }
    editingTrackId = trackId;
    if (activeTrackDetail?.track.id !== trackId) {
      await handleSelectTrack(trackId, { fit: false, manual: true, openEditor: true });
    }
  }

  function handleDownloadComposed() {
    if (!composedRoute || !activeTripDetail || composedRoute.composedPoints.length < 2) return;
    const baseName = activeTripDetail.trip.name || 'route';
    const suffix = composedRoute.hasActiveVariants ? '-active' : '';
    const gpx = buildComposedGPX({
      name: composedRoute.hasActiveVariants ? `${baseName} (Active Route)` : baseName,
      activityType: activeTripDetail.trip.activity_type || 'hiking',
      points: composedRoute.composedPoints,
      waypoints: composedRoute.onRouteWaypoints,
    });
    const filename = `${slugifyFilename(baseName)}${suffix}.gpx`;
    downloadTextFile(filename, gpx);
    notify(
      `Downloaded ${filename} (${(composedRoute.composedStats.distanceM / 1000).toFixed(1)} km, ${composedRoute.onRouteWaypoints.length} wpts)`,
    );
  }

  function handleSplitComposed() {
    if (!composedRoute || composedRoute.composedPoints.length < 2) return;
    projectProfileMode = 'composed';
    elevationOpen = true;
    splitMode = true;
    splitIndices = [];
  }

  function handleAutoSelectCandidate(
    top: { kind: 'trip' | 'track'; id: number } | null,
    activeVisible: boolean,
  ) {
    if (!top) {
      lastAutoRequestedKey = '';
      return;
    }
    if (activeTab === 'plan' || addingWaypointMode || splitMode) return;

    const topKey = `${top.kind}:${top.id}`;
    const currentTripKey = activeTripDetail ? `trip:${activeTripDetail.trip.id}` : '';
    const currentTrackKey = activeTrackDetail ? `track:${activeTrackDetail.track.id}` : '';
    const hasCurrent = Boolean(currentTripKey || currentTrackKey);

    // Respect an explicit user click while that item remains visible in the list
    if (selectionIsManual && hasCurrent && activeVisible) {
      return;
    }

    if (currentTripKey === topKey || currentTrackKey === topKey || lastAutoRequestedKey === topKey) {
      return;
    }

    lastAutoRequestedKey = topKey;
    if (top.kind === 'track') {
      void handleSelectTrack(top.id, { fit: false, manual: false });
    } else {
      void handleSelectTrip(top.id, { fit: false, manual: false });
    }
  }

  async function handleDeleteTrack(id: number) {
    if (!confirm('Delete this GPX track from disk and archive?')) return;
    const parentTripId =
      activeTrackDetail?.track.id === id
        ? (activeTrackDetail.track.trip_id ?? activeTripDetail?.trip.id ?? null)
        : (activeTripDetail?.trip.id ?? null);
    try {
      await api.deleteTrack(id);
      if (activeTrackDetail?.track.id === id) {
        activeTrackDetail = null;
      }
      notify('Track deleted');
      await refreshAll();
      // If deleted track belonged to an open project that still has tracks, stay inside that project
      if (parentTripId && trips.some((tp) => tp.id === parentTripId)) {
        await handleSelectTrip(parentTripId, { fit: false, manual: true });
      } else if (!activeTrackDetail) {
        activeTripDetail = null;
        activeTripDaysCoords = [];
        projectTrackPoints = {};
        activeVariantIds = [];
        editingTrackId = null;
        hoveredVariantId = null;
        projectProfileMode = 'composed';
        selectionIsManual = false;
        lastAutoRequestedKey = '';
      }
    } catch (err) {
      notify(`Delete failed: ${(err as Error).message}`);
    }
  }

  async function handleReverseTrack(id: number) {
    try {
      await api.reverseTrack(id);
      notify('Track reversed');
      await refreshAll();
      await handleSelectTrack(id, { fit: false, manual: true });
    } catch (err) {
      notify(`Reverse failed: ${(err as Error).message}`);
    }
  }

  async function handleSimplifyTrack(id: number) {
    try {
      const res = await api.simplifyTrack(id);
      notify(`Simplified: ${res.points_before} → ${res.points_after} pts`);
      await refreshAll();
      await handleSelectTrack(id, { fit: false, manual: true });
    } catch (err) {
      notify(`Simplify failed: ${(err as Error).message}`);
    }
  }

  async function handleDeleteTrip(id: number) {
    if (!confirm('Delete this project and all its GPX tracks from disk?')) return;
    try {
      await api.deleteTrip(id);
      if (activeTripDetail?.trip.id === id) {
        activeTripDetail = null;
        activeTripDaysCoords = [];
        projectTrackPoints = {};
        activeVariantIds = [];
        editingTrackId = null;
        hoveredVariantId = null;
        projectProfileMode = 'composed';
        activeTrackDetail = null;
        selectionIsManual = false;
        lastAutoRequestedKey = '';
      }
      notify('Project deleted');
      await refreshAll();
    } catch (err) {
      notify(`Delete project failed: ${(err as Error).message}`);
    }
  }

  // --- Route Planner (Follow Path vs Direct Line) ---

  function pushUndo() {
    undoStack = [
      ...undoStack.slice(-29),
      {
        nodes: plannerNodes.map((n) => ({ ...n })),
        segments: plannerSegments.map((s) => ({ ...s, points: [...s.points] })),
      },
    ];
    redoStack = [];
  }

  async function handleMapClickPlan(lat: number, lon: number) {
    if (routingBusy) return;
    const newNode: RouteNode = { id: crypto.randomUUID(), lat, lon };
    if (plannerNodes.length === 0) {
      pushUndo();
      plannerNodes = [newNode];
      return;
    }
    const prev = plannerNodes[plannerNodes.length - 1];
    routingBusy = true;
    try {
      const res = await api.routeSegment({
        from_lat: prev.lat,
        from_lon: prev.lon,
        to_lat: lat,
        to_lon: lon,
        mode: routingMode,
        profile: routingProfile,
      });
      if (res.notice) notify(res.notice);
      pushUndo();
      plannerNodes = [...plannerNodes, newNode];
      plannerSegments = [
        ...plannerSegments,
        { mode: res.mode, profile: routingProfile, points: res.points },
      ];
    } catch (err) {
      notify(`Routing error: ${(err as Error).message}`);
    } finally {
      routingBusy = false;
    }
  }

  async function handleMovePlannerNode(index: number, lat: number, lon: number) {
    if (routingBusy || index < 0 || index >= plannerNodes.length) return;
    pushUndo();
    const updatedNodes = plannerNodes.map((n, i) => (i === index ? { ...n, lat, lon } : n));
    const updatedSegs = [...plannerSegments];
    routingBusy = true;
    try {
      // Reroute incoming segment
      if (index > 0) {
        const segPrev = updatedSegs[index - 1];
        const from = updatedNodes[index - 1];
        const res = await api.routeSegment({
          from_lat: from.lat,
          from_lon: from.lon,
          to_lat: lat,
          to_lon: lon,
          mode: segPrev.mode,
          profile: segPrev.profile,
        });
        updatedSegs[index - 1] = { ...segPrev, mode: res.mode, points: res.points };
      }
      // Reroute outgoing segment
      if (index < updatedNodes.length - 1) {
        const segNext = updatedSegs[index];
        const to = updatedNodes[index + 1];
        const res = await api.routeSegment({
          from_lat: lat,
          from_lon: lon,
          to_lat: to.lat,
          to_lon: to.lon,
          mode: segNext.mode,
          profile: segNext.profile,
        });
        updatedSegs[index] = { ...segNext, mode: res.mode, points: res.points };
      }
      plannerNodes = updatedNodes;
      plannerSegments = updatedSegs;
    } catch (err) {
      notify(`Reroute failed: ${(err as Error).message}`);
    } finally {
      routingBusy = false;
    }
  }

  function handleUndo() {
    if (undoStack.length === 0) return;
    const prev = undoStack[undoStack.length - 1];
    redoStack = [
      ...redoStack,
      {
        nodes: plannerNodes.map((n) => ({ ...n })),
        segments: plannerSegments.map((s) => ({ ...s, points: [...s.points] })),
      },
    ];
    undoStack = undoStack.slice(0, -1);
    plannerNodes = prev.nodes;
    plannerSegments = prev.segments;
  }

  function handleRedo() {
    if (redoStack.length === 0) return;
    const next = redoStack[redoStack.length - 1];
    undoStack = [
      ...undoStack,
      {
        nodes: plannerNodes.map((n) => ({ ...n })),
        segments: plannerSegments.map((s) => ({ ...s, points: [...s.points] })),
      },
    ];
    redoStack = redoStack.slice(0, -1);
    plannerNodes = next.nodes;
    plannerSegments = next.segments;
  }

  function handleReversePlanned() {
    if (plannerNodes.length < 2) return;
    pushUndo();
    plannerNodes = [...plannerNodes].reverse();
    plannerSegments = [...plannerSegments]
      .reverse()
      .map((s) => ({ ...s, points: [...s.points].reverse() }));
  }

  function handleSelectPlace(place: GeocodeResult) {
    searchPlace = place;
    if (place.extent && place.extent.length === 4) {
      // Photon extent is [minLon, maxLat, maxLon, minLat]
      const [minLon, maxLat, maxLon, minLat] = place.extent;
      if (Math.abs(maxLon - minLon) > 0.002 && Math.abs(maxLat - minLat) > 0.002) {
        mapRef?.fitBounds(minLon, minLat, maxLon, maxLat);
        return;
      }
    }
    mapRef?.flyTo(place.lon, place.lat, 13);
  }

  function handleEditTrackInPlanner() {
    if (!activeTrackDetail || activeTrackDetail.points.length < 2) return;
    const pts = activeTrackDetail.points;
    const tr = activeTrackDetail.track;

    // Pick ~10–16 evenly-spaced editable anchor nodes along distance (preserving exact original geometry in each segment!)
    const totalDist = pts[pts.length - 1].cum_dist_m;
    const targetAnchors = Math.min(16, Math.max(4, Math.round(totalDist / 4000) + 2));
    const anchorIdx: number[] = [0];
    if (pts.length > 2 && totalDist > 0) {
      for (let k = 1; k < targetAnchors - 1; k++) {
        const targetD = (totalDist * k) / (targetAnchors - 1);
        let lo = anchorIdx[anchorIdx.length - 1] + 1;
        let hi = pts.length - 2;
        while (lo < hi) {
          const mid = (lo + hi) >> 1;
          if (pts[mid].cum_dist_m < targetD) lo = mid + 1;
          else hi = mid;
        }
        if (lo > anchorIdx[anchorIdx.length - 1] && lo < pts.length - 1) {
          anchorIdx.push(lo);
        }
      }
    }
    anchorIdx.push(pts.length - 1);

    const nodes: RouteNode[] = anchorIdx.map((idx) => ({
      id: crypto.randomUUID(),
      lat: pts[idx].lat,
      lon: pts[idx].lon,
    }));

    const profile: RoutingProfile =
      tr.activity_type === 'cycling' || tr.activity_type === 'gravel' || tr.activity_type === 'mtb'
        ? tr.activity_type
        : 'hiking';

    const segs: RouteSegmentData[] = [];
    for (let i = 0; i < anchorIdx.length - 1; i++) {
      const slice = pts.slice(anchorIdx[i], anchorIdx[i + 1] + 1);
      segs.push({
        mode: 'follow',
        profile,
        points: slice.map((p) => ({ ...p })),
      });
    }

    pushUndo();
    routingProfile = profile;
    plannerNodes = nodes;
    plannerSegments = segs;
    plannerWaypoints = activeTrackDetail.waypoints.map((w, i) => ({
      ...w,
      id: -(Date.now() + i),
    }));
    planEditingSource = tr.name;
    planRole = tr.track_role || 'main';
    planTripId = tr.trip_id ?? null;
    planDraftSeed = {
      key: Date.now(),
      name: `${tr.name} (Edited)`,
      country: tr.country === '_drafts' ? '' : tr.country,
      activity: tr.activity_type || 'hiking',
    };
    activeTrackDetail = null;
    if (!tr.trip_id) {
      activeTripDetail = null;
      activeTripDaysCoords = [];
    }
    splitMode = false;
    splitIndices = [];
    activeTab = 'plan';
    notify(`Loaded "${tr.name}" into Planner — edits will save as a new copy`);
  }

  async function handleRemovePlannerNode(index: number) {
    if (routingBusy || index < 0 || index >= plannerNodes.length) return;
    pushUndo();
    if (plannerNodes.length === 1) {
      plannerNodes = [];
      plannerSegments = [];
      return;
    }
    if (index === 0) {
      plannerNodes = plannerNodes.slice(1);
      plannerSegments = plannerSegments.slice(1);
      return;
    }
    if (index === plannerNodes.length - 1) {
      plannerNodes = plannerNodes.slice(0, -1);
      plannerSegments = plannerSegments.slice(0, -1);
      return;
    }
    // Middle node removed: bridge prev -> next with current mode/profile
    const prev = plannerNodes[index - 1];
    const next = plannerNodes[index + 1];
    routingBusy = true;
    try {
      const res = await api.routeSegment({
        from_lat: prev.lat,
        from_lon: prev.lon,
        to_lat: next.lat,
        to_lon: next.lon,
        mode: routingMode,
        profile: routingProfile,
      });
      plannerNodes = [...plannerNodes.slice(0, index), ...plannerNodes.slice(index + 1)];
      plannerSegments = [
        ...plannerSegments.slice(0, index - 1),
        { mode: res.mode, profile: routingProfile, points: res.points },
        ...plannerSegments.slice(index + 1),
      ];
    } catch (err) {
      notify(`Reroute failed: ${(err as Error).message}`);
    } finally {
      routingBusy = false;
    }
  }

  function handleClearPlanned() {
    pushUndo();
    plannerNodes = [];
    plannerSegments = [];
    plannerWaypoints = [];
    planEditingSource = '';
    splitIndices = [];
    splitMode = false;
  }

  function handleShareDirChange(dir: string) {
    shareDir = dir;
    if (typeof window !== 'undefined') {
      window.localStorage.setItem('gpx-atlas-share-dir', dir);
    }
  }

  async function handleUpdateTrackMeta(
    id: number,
    patch: { name?: string; activity_type?: string; track_role?: TrackRole },
  ) {
    try {
      const updated = await api.updateTrack(id, patch);
      notify('Track updated');
      // Patch local state in-place without re-reading every GPX file in the project from disk
      tracks = tracks.map((t) => (t.id === id ? updated : t));
      if (activeTrackDetail?.track.id === id) {
        activeTrackDetail = { ...activeTrackDetail, track: updated };
      }
      if (activeTripDetail && activeTripDetail.tracks.some((t) => t.id === id)) {
        const nextTracks = activeTripDetail.tracks.map((t) => (t.id === id ? updated : t));
        if (updated.track_role === 'main') {
          activeVariantIds = activeVariantIds.filter((vid) => vid !== id);
        }
        activeTripDetail = { ...activeTripDetail, tracks: nextTracks };
        activeTripDaysCoords = buildProjectTrackCoords(nextTracks);
        const [gj, tp] = await Promise.all([api.tracksGeoJSON(filters), api.listTrips()]);
        allTracksGeoJSON = gj;
        trips = tp;
        const refreshedTrip = tp.find((x) => x.id === activeTripDetail?.trip.id);
        if (refreshedTrip && activeTripDetail) {
          activeTripDetail = { ...activeTripDetail, trip: refreshedTrip };
        }
      } else {
        allTracksGeoJSON = await api.tracksGeoJSON(filters);
      }
    } catch (err) {
      notify(`Update failed: ${(err as Error).message}`);
    }
  }

  async function handleCopyTrackShare(id: number) {
    const dest = prompt('Save a GPX copy to folder (for sharing):', shareDir || './data/shared');
    if (dest === null) return;
    handleShareDirChange(dest.trim());
    try {
      const res = await api.copyTrack(id, dest.trim());
      notify(`Copied GPX to ${res.saved_path}`);
    } catch (err) {
      notify(`Copy failed: ${(err as Error).message}`);
    }
  }

  async function handleCopyTripShare(id: number) {
    const dest = prompt('Save trip GPX copies to folder (for sharing):', shareDir || './data/shared');
    if (dest === null) return;
    handleShareDirChange(dest.trim());
    try {
      const res = await api.copyTrip(id, dest.trim());
      notify(`Copied ${res.files.length} GPX file(s) to ${res.saved_dir}`);
    } catch (err) {
      notify(`Copy failed: ${(err as Error).message}`);
    }
  }

  async function handlePlanTripIdChange(tid: number | null) {
    planTripId = tid;
    if (!tid) {
      activeTripDetail = null;
      activeTripDaysCoords = [];
      return;
    }
    if (activeTripDetail?.trip.id !== tid) {
      try {
        const detail = await api.getTrip(tid);
        activeTripDetail = detail;
        activeTripDaysCoords = buildProjectTrackCoords(detail.tracks);
      } catch {
        // ignore
      }
    }
  }

  function handleAddVariantToTrip(tripId: number, role: TrackRole) {
    planTripId = tripId;
    planRole = role;
    activeTab = 'plan';
    activeTrackDetail = null;
    notify(`Drawing ${role} for project — click map to build route`);
  }

  async function handleSavePlanned(opts: {
    name: string;
    date: string;
    country: string;
    activityType: string;
    trackRole: TrackRole;
    tripId: number | null;
    isDraft: boolean;
    extraSaveDir?: string;
    downloadAfter?: boolean;
  }) {
    if (plannerPoints.length < 2) return;
    try {
      const saved = await api.createTrack({
        name: opts.name,
        date: opts.date,
        country: opts.country,
        activity_type: opts.activityType,
        track_role: opts.trackRole,
        trip_id: opts.tripId,
        is_draft: opts.isDraft,
        status: opts.isDraft ? 'draft' : 'planned',
        extra_save_dir: opts.extraSaveDir,
        points: plannerPoints.map((p) => ({
          lat: p.lat,
          lon: p.lon,
          ele: p.ele,
          has_ele: p.has_ele,
        })),
        waypoints: plannerWaypoints,
      });
      const extraNote = saved.extra_saved_path ? ` + copied to ${saved.extra_saved_path}` : '';
      notify(`Saved to ${saved.file_relpath}${extraNote}`);
      if (opts.downloadAfter) {
        window.open(`/api/tracks/${saved.id}/download`, '_blank');
      }
      const savedTripId = opts.tripId;
      plannerNodes = [];
      plannerSegments = [];
      plannerWaypoints = [];
      planEditingSource = '';
      planRole = 'main';
      planTripId = null;
      activeTab = 'archive';
      await refreshAll();
      if (savedTripId) {
        await handleSelectTrip(savedTripId, { fit: false, manual: true, focusTrackId: saved.id });
      } else {
        await handleSelectTrack(saved.id);
      }
    } catch (err) {
      notify(`Save failed: ${(err as Error).message}`);
    }
  }

  // --- Multi-Day Split Save ---

  async function handleSaveSplitTrip(payload: {
    tripName: string;
    tripDate: string;
    country: string;
    activityType: string;
    dayNames: string[];
    extraSaveDir?: string;
  }) {
    if (activePoints.length < 2) return;
    savingSplit = true;
    try {
      const isFromPlanned = activeTab === 'plan' && plannerPoints.length >= 2;
      const isFromComposed =
        !isFromPlanned &&
        Boolean(composedRoute && !showingSingleProjectTrackProfile && composedRoute.composedPoints.length >= 2);
      const customPoints = isFromPlanned
        ? plannerPoints
        : isFromComposed
          ? composedRoute!.composedPoints
          : null;
      const customWaypoints = isFromPlanned
        ? plannerWaypoints
        : isFromComposed
          ? composedRoute!.onRouteWaypoints
          : undefined;
      const res = await api.splitTrip({
        track_id: !customPoints ? activeTrackDetail?.track.id : undefined,
        points: customPoints
          ? customPoints.map((p) => ({
              lat: p.lat,
              lon: p.lon,
              ele: p.ele,
              has_ele: p.has_ele,
            }))
          : undefined,
        waypoints: customWaypoints,
        split_indices: splitIndices,
        trip_name: payload.tripName,
        trip_date: payload.tripDate,
        country: payload.country,
        activity_type: payload.activityType,
        day_names: payload.dayNames,
        extra_save_dir: payload.extraSaveDir,
      });
      const extraNote = res.extra_saved_paths?.length
        ? ` + copied ${res.extra_saved_paths.length} GPX to share folder`
        : '';
      notify(`Saved ${res.tracks.length}-day trip to ${res.trip.folder_relpath}${extraNote}`);
      splitMode = false;
      splitIndices = [];
      if (isFromPlanned) {
        plannerNodes = [];
        plannerSegments = [];
        plannerWaypoints = [];
      }
      activeTab = 'archive';
      await refreshAll();
      await handleSelectTrip(res.trip.id);
    } catch (err) {
      notify(`Split save failed: ${(err as Error).message}`);
    } finally {
      savingSplit = false;
    }
  }

  // --- Waypoints & POI Import ---

  async function addWaypointToActive(w: {
    name: string;
    desc?: string;
    category?: WaypointCategory;
    icon?: WaypointIconId;
    lat: number;
    lon: number;
    ele?: number;
    has_ele?: boolean;
    source?: string;
  }) {
    const resolvedIcon = resolveWaypointIcon(w.icon, w.category);
    const resolvedCat = categoryForIcon(resolvedIcon.id);

    if (activeTab === 'plan') {
      plannerWaypoints = [
        ...plannerWaypoints,
        {
          id: -Date.now(),
          name: w.name,
          desc: w.desc ?? '',
          category: resolvedCat,
          icon: resolvedIcon.id,
          lat: w.lat,
          lon: w.lon,
          ele: w.ele ?? 0,
          has_ele: Boolean(w.has_ele),
          source: w.source ?? 'user',
        },
      ];
      notify(`Added waypoint "${w.name}" to planned route`);
      return;
    }
    const trackID = activeTrackDetail?.track.id ?? null;
    const tripID = activeTripDetail?.trip.id ?? activeTrackDetail?.track.trip_id ?? null;
    if (!trackID && !tripID) {
      notify('Open a track/trip or switch to Plan before importing waypoints');
      return;
    }
    try {
      const created = await api.createWaypoint({
        track_id: trackID,
        trip_id: tripID,
        name: w.name,
        desc: w.desc,
        category: resolvedCat,
        icon: resolvedIcon.id,
        lat: w.lat,
        lon: w.lon,
        ele: w.ele,
        has_ele: w.has_ele,
        source: w.source ?? 'user',
      });
      if (activeTrackDetail) {
        activeTrackDetail = {
          ...activeTrackDetail,
          waypoints: [...activeTrackDetail.waypoints, created],
        };
      }
      if (activeTripDetail) {
        activeTripDetail = {
          ...activeTripDetail,
          waypoints: [...activeTripDetail.waypoints, created],
        };
      }
      notify(`Added "${created.name}" into GPX`);
    } catch (err) {
      notify(`Waypoint failed: ${(err as Error).message}`);
    }
  }

  async function handleCreateWaypointFromMap(data: {
    name: string;
    desc: string;
    icon: WaypointIconId;
    category: WaypointCategory;
    lat: number;
    lon: number;
    ele?: number;
    has_ele?: boolean;
  }) {
    addingWaypointMode = false;
    await addWaypointToActive({
      name: data.name,
      desc: data.desc,
      category: data.category,
      icon: data.icon,
      lat: data.lat,
      lon: data.lon,
      ele: data.ele,
      has_ele: data.has_ele,
      source: 'user',
    });
    newWptName = '';
    newWptDesc = '';
  }

  async function handleImportPOI(p: POI) {
    await addWaypointToActive({
      name: p.name,
      desc: p.desc,
      category: p.category,
      icon: p.icon,
      lat: p.lat,
      lon: p.lon,
      ele: p.ele,
      has_ele: p.has_ele,
      source: p.source,
    });
  }

  async function handleUpdateWaypoint(
    w: Waypoint,
    patch: {
      name: string;
      desc: string;
      category: WaypointCategory;
      icon: WaypointIconId;
      lat?: number;
      lon?: number;
      ele?: number;
      has_ele?: boolean;
    },
  ) {
    const resolvedIcon = resolveWaypointIcon(patch.icon, patch.category);
    const normalizedPatch = {
      ...patch,
      icon: resolvedIcon.id,
      category: categoryForIcon(resolvedIcon.id),
    };

    if (activeTab === 'plan' || !w.id || w.id < 0) {
      plannerWaypoints = plannerWaypoints.map((x) =>
        x === w
          ? {
              ...x,
              name: normalizedPatch.name,
              desc: normalizedPatch.desc,
              icon: normalizedPatch.icon,
              category: normalizedPatch.category,
              lat: normalizedPatch.lat ?? x.lat,
              lon: normalizedPatch.lon ?? x.lon,
              ele: normalizedPatch.ele ?? x.ele,
              has_ele: normalizedPatch.has_ele ?? x.has_ele,
            }
          : x,
      );
      notify('Updated draft waypoint');
      return;
    }
    try {
      const updated = await api.updateWaypoint(w.id, normalizedPatch);
      if (activeTrackDetail) {
        activeTrackDetail = {
          ...activeTrackDetail,
          waypoints: activeTrackDetail.waypoints.map((x) => (x.id === updated.id ? updated : x)),
        };
      }
      if (activeTripDetail) {
        activeTripDetail = {
          ...activeTripDetail,
          waypoints: activeTripDetail.waypoints.map((x) => (x.id === updated.id ? updated : x)),
        };
      }
      notify(`Updated waypoint "${updated.name || '(unnamed)'}" in GPX`);
    } catch (err) {
      notify(`Update waypoint failed: ${(err as Error).message}`);
    }
  }

  async function handleDeleteWaypoint(w: Waypoint) {
    if (activeTab === 'plan' || !w.id || w.id < 0) {
      plannerWaypoints = plannerWaypoints.filter((x) => x !== w);
      notify('Removed waypoint from draft');
      return;
    }
    try {
      await api.deleteWaypoint(w.id);
      if (activeTrackDetail) {
        activeTrackDetail = {
          ...activeTrackDetail,
          waypoints: activeTrackDetail.waypoints.filter((x) => x.id !== w.id),
        };
      }
      if (activeTripDetail) {
        activeTripDetail = {
          ...activeTripDetail,
          waypoints: activeTripDetail.waypoints.filter((x) => x.id !== w.id),
        };
      }
      notify('Waypoint removed from GPX');
    } catch (err) {
      notify(`Remove failed: ${(err as Error).message}`);
    }
  }

  function handleTogglePOICategory(cat: WaypointCategory) {
    const exists = overlays.poiCategories.includes(cat);
    overlays = {
      ...overlays,
      poiCategories: exists
        ? overlays.poiCategories.filter((c) => c !== cat)
        : [...overlays.poiCategories, cat],
    };
  }

  // --- Importers ---

  async function handleUploadFiles(files: FileList | File[]) {
    importBusy = true;
    try {
      const rep = await api.importUpload(files);
      importReport = rep;
      notify(`Imported ${rep.imported_tracks} track(s), ${rep.duplicates} duplicates skipped`);
      await refreshAll();
    } catch (err) {
      notify(`Import failed: ${(err as Error).message}`);
    } finally {
      importBusy = false;
    }
  }

  async function handleScanFolder(path: string) {
    importBusy = true;
    try {
      const rep = await api.importFolder(path);
      importReport = rep;
      notify(
        `Folder scan done: ${rep.imported_tracks} tracks, ${rep.duplicates} duplicates skipped`,
      );
      await refreshAll();
    } catch (err) {
      notify(`Folder import failed: ${(err as Error).message}`);
    } finally {
      importBusy = false;
    }
  }

  async function handleRescanArchive() {
    importBusy = true;
    try {
      const rep = await api.rescanArchive();
      importReport = rep;
      notify(`Archive re-scanned (${rep.imported_tracks} updated)`);
      await refreshAll();
    } catch (err) {
      notify(`Rescan failed: ${(err as Error).message}`);
    } finally {
      importBusy = false;
    }
  }
</script>

<main class="viewport">
  <MapCanvas
    bind:this={mapRef}
    {overlays}
    {allTracksGeoJSON}
    {activePoints}
    {activeWaypoints}
    activeTripDays={activeTripDaysCoords}
    {composedRoute}
    activeTrackId={activeTrackDetail?.track.id ?? null}
    {editingTrackId}
    {hoveredVariantId}
    pois={discoveredPOIs}
    {interactionMode}
    {plannerNodes}
    {plannerSegments}
    {splitIndices}
    {hoverIndex}
    {selectionRange}
    {hasTargetForImport}
    {targetLabel}
    {searchPlace}
    {newWptIcon}
    {newWptName}
    {newWptDesc}
    onSelectTrack={handleSelectTrack}
    onFocusProjectTrack={(id) => handleEditProjectTrack(id)}
    onToggleVariant={handleToggleVariant}
    onHoverVariant={(id) => (hoveredVariantId = id)}
    onMapClickPlan={handleMapClickPlan}
    onMovePlannerNode={handleMovePlannerNode}
    onRemovePlannerNode={handleRemovePlannerNode}
    onCreateWaypoint={handleCreateWaypointFromMap}
    onAddSplitIndex={(idx) => (splitIndices = [...splitIndices, idx].sort((a, b) => a - b))}
    onRemoveSplitIndex={(idx) => (splitIndices = splitIndices.filter((x) => x !== idx))}
    onImportPOI={handleImportPOI}
    onUpdateWaypoint={handleUpdateWaypoint}
    onDeleteWaypoint={handleDeleteWaypoint}
    onBBoxChange={(bbox) => (currentBBox = bbox)}
  />

  <Sidebar
    open={sidebarOpen}
    tab={activeTab}
    {health}
    {facets}
    {filters}
    {trips}
    {tracks}
    {currentBBox}
    {shareDir}
    activeTrack={activeTrackDetail?.track ?? null}
    activeTrip={activeTripDetail}
    {composedRoute}
    {editingTrackId}
    {hoveredVariantId}
    {activeWaypoints}
    {discoveredPOIs}
    {poiNotice}
    selectedPOICategories={overlays.poiCategories}
    {routingMode}
    {routingProfile}
    {planRole}
    {planTripId}
    {planEditingSource}
    {planDraftSeed}
    plannerNodeCount={plannerNodes.length}
    plannerDistM={plannerStats.distanceM}
    plannerAscentM={plannerStats.ascentM}
    plannerDescentM={plannerStats.descentM}
    canUndo={undoStack.length > 0}
    canRedo={redoStack.length > 0}
    {routingBusy}
    {addingWaypointMode}
    {newWptIcon}
    {newWptName}
    {newWptDesc}
    {importBusy}
    {importReport}
    onToggleOpen={() => (sidebarOpen = !sidebarOpen)}
    onTabChange={(t) => {
      activeTab = t;
      addingWaypointMode = false;
      if (t === 'plan') {
        activeTrackDetail = null;
        lastAutoRequestedKey = '';
        selectionIsManual = false;
        if (!planTripId) {
          activeTripDetail = null;
          activeTripDaysCoords = [];
        }
      }
    }}
    onFilterChange={(f) => {
      filters = f;
      selectionIsManual = false;
      lastAutoRequestedKey = '';
      void refreshFilteredTracks();
    }}
    onSelectTrack={handleSelectTrack}
    onFocusProjectTrack={(id) => handleEditProjectTrack(id)}
    onEditProjectTrack={handleEditProjectTrack}
    onToggleVariant={handleToggleVariant}
    onResetVariants={handleResetVariants}
    onHoverVariant={(id) => (hoveredVariantId = id)}
    onDownloadComposed={handleDownloadComposed}
    onSplitComposed={handleSplitComposed}
    onSelectTrip={handleSelectTrip}
    onAutoSelectCandidate={handleAutoSelectCandidate}
    onUpdateTrackMeta={handleUpdateTrackMeta}
    onDeleteTrack={handleDeleteTrack}
    onEditTrackInPlanner={handleEditTrackInPlanner}
    onReverseTrack={handleReverseTrack}
    onSimplifyTrack={handleSimplifyTrack}
    onCopyTrackShare={handleCopyTrackShare}
    onDeleteTrip={handleDeleteTrip}
    onCopyTripShare={handleCopyTripShare}
    onAddVariantToTrip={handleAddVariantToTrip}
    onStartSplitActive={() => {
      elevationOpen = true;
      splitMode = true;
      splitIndices = [];
    }}
    onShareDirChange={handleShareDirChange}
    onRoutingModeChange={(m) => (routingMode = m)}
    onRoutingProfileChange={(p) => (routingProfile = p)}
    onPlanRoleChange={(r) => (planRole = r)}
    onPlanTripIdChange={handlePlanTripIdChange}
    onUndo={handleUndo}
    onRedo={handleRedo}
    onReversePlanned={handleReversePlanned}
    onClearPlanned={handleClearPlanned}
    onSavePlanned={handleSavePlanned}
    onSplitPlanned={() => {
      elevationOpen = true;
      splitMode = true;
      splitIndices = [];
    }}
    onToggleAddWaypoint={(on) => (addingWaypointMode = on)}
    onNewWptChange={(name, icon, desc) => {
      newWptName = name;
      newWptIcon = icon;
      newWptDesc = desc;
    }}
    onUpdateWaypoint={handleUpdateWaypoint}
    onDeleteWaypoint={handleDeleteWaypoint}
    onFocusCoord={(lon, lat) => mapRef?.flyTo(lon, lat, 14)}
    onTogglePOICategory={handleTogglePOICategory}
    onImportPOI={handleImportPOI}
    onUploadFiles={handleUploadFiles}
    onScanFolder={handleScanFolder}
    onRescanArchive={handleRescanArchive}
  />

  <PlaceSearch {mapCenter} {sidebarOpen} onSelectPlace={handleSelectPlace} />

  <OverlayDrawer
    {overlays}
    {poiNotice}
    poiCount={discoveredPOIs.length}
    hasFinlandTopo={Boolean(health?.has_finland_topo)}
    onchange={(next) => (overlays = next)}
  />

  {#if activePoints.length >= 2 && elevationOpen}
    <ElevationBar
      title={activeTitle}
      points={activePoints}
      waypoints={elevationWaypoints}
      composedSpans={elevationComposedSpans}
      deltaBadge={elevationDeltaBadge}
      profileModeToggle={elevationProfileToggle}
      {splitMode}
      {splitIndices}
      {hoverIndex}
      {selectionRange}
      defaultCountry={activeTripDetail?.trip.country ?? activeTrackDetail?.track.country ?? ''}
      defaultActivity={activeTripDetail?.trip.activity_type ?? activeTrackDetail?.track.activity_type ?? routingProfile}
      {shareDir}
      {savingSplit}
      onHoverIndex={(i) => (hoverIndex = i)}
      onSelectionRange={(r) => (selectionRange = r)}
      onToggleSplitMode={(on) => {
        splitMode = on;
        if (!on) splitIndices = [];
      }}
      onUpdateSplitIndices={(arr) => (splitIndices = arr)}
      onSaveSplitTrip={handleSaveSplitTrip}
      onShareDirChange={handleShareDirChange}
      onClose={() => {
        splitMode = false;
        splitIndices = [];
        selectionRange = null;
        hoverIndex = null;
        elevationOpen = false;
      }}
    />
  {:else if activePoints.length >= 2 && !elevationOpen}
    <button
      class="ele-reopen-pill"
      onclick={() => (elevationOpen = true)}
      title="Show elevation profile"
    >
      <span>📈 Elevation</span>
      {#if activeElevationStats}
        <span class="muted small">
          {Math.round(activeElevationStats.distanceM / 100) / 10} km
          {#if activeElevationStats.hasEle}
            · +{Math.round(activeElevationStats.ascentM)} m
          {/if}
        </span>
      {/if}
    </button>
  {/if}

  <!-- Floating mode banner when clicking map does something special -->
  {#if interactionMode !== 'browse'}
    <div class="mode-banner">
      {#if interactionMode === 'waypoint'}
        {@const iconMeta = resolveWaypointIcon(newWptIcon)}
        Click map to place <strong>{iconMeta.label}</strong> waypoint (suggests POIs ≤500 m)
        <button class="small" onclick={() => (addingWaypointMode = false)}>Cancel</button>
      {:else if interactionMode === 'split'}
        ✂ Click elevation chart or track on map to place day splits · Drag yellow handles to adjust
        <button class="small" onclick={() => (splitMode = false)}>Done</button>
      {:else if interactionMode === 'plan'}
        <span class="row-inline">
          Mode:
          <button
            class="small"
            class:active={routingMode === 'follow'}
            onclick={() => (routingMode = 'follow')}
          >
            〰 Follow ({routingProfile})
          </button>
          <button
            class="small"
            class:active={routingMode === 'direct'}
            onclick={() => (routingMode = 'direct')}
          >
            ⟋ Direct
          </button>
        </span>
      {/if}
    </div>
  {/if}

  {#if toast}
    <div class="toast">{toast}</div>
  {/if}
</main>

<style>
  .viewport {
    position: relative;
    width: 100%;
    height: 100%;
    overflow: hidden;
  }

  .mode-banner {
    position: absolute;
    top: 56px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 23;
    background: var(--panel);
    backdrop-filter: blur(8px);
    border: 1px solid rgba(56, 189, 248, 0.5);
    border-radius: 999px;
    padding: 5px 12px;
    box-shadow: var(--shadow);
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    max-width: calc(100vw - 40px);
    white-space: nowrap;
  }

  .row-inline {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }

  .toast {
    position: absolute;
    top: 98px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 40;
    background: #0f172a;
    border: 1px solid var(--accent);
    color: #e0f2fe;
    padding: 8px 14px;
    border-radius: 8px;
    box-shadow: var(--shadow);
    font-weight: 500;
    max-width: min(92vw, 460px);
    text-align: center;
  }

  .ele-reopen-pill {
    position: absolute;
    left: 50%;
    transform: translateX(-50%);
    bottom: 14px;
    z-index: 21;
    background: var(--panel);
    backdrop-filter: blur(8px);
    border: 1px solid rgba(56, 189, 248, 0.45);
    border-radius: 999px;
    padding: 6px 13px;
    box-shadow: var(--shadow);
    font-weight: 600;
    font-size: 12px;
  }

  .ele-reopen-pill:hover {
    border-color: var(--accent);
    background: rgba(15, 23, 42, 0.98);
  }

  @media (max-width: 900px) {
    .mode-banner {
      top: 54px;
      font-size: 11px;
      padding: 4px 10px;
    }
  }
</style>
