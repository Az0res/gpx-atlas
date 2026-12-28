<script lang="ts">
  import IconPicker from './IconPicker.svelte';
  import NearbyPOIDropdown from './NearbyPOIDropdown.svelte';
  import {
    ACTIVITY_OPTIONS,
    TRACK_ROLES,
    WAYPOINT_CATEGORIES,
    formatActivityLabel,
    formatDist,
    formatEle,
    formatSignedDist,
    formatSignedEle,
    roleColor,
    type Facets,
    type HealthInfo,
    type ImportReport,
    type POI,
    type RoutingMode,
    type RoutingProfile,
    type Track,
    type TrackFilters,
    type TrackRole,
    type Trip,
    type TripDetail,
    type Waypoint,
    type WaypointCategory,
    type WaypointIconId,
  } from '../types';
  import type { ComposedProjectRoute, ItineraryWaypoint } from '../routeComposer';
  import { categoryForIcon, resolveWaypointIcon } from '../waypointIcons';

  export type SidebarTab = 'archive' | 'plan' | 'waypoints' | 'import';

  interface Props {
    open: boolean;
    tab: SidebarTab;
    health: HealthInfo | null;
    facets: Facets;
    filters: TrackFilters;
    trips: Trip[];
    tracks: Track[];
    currentBBox: [number, number, number, number] | null;
    shareDir: string;
    activeTrack: Track | null;
    activeTrip: TripDetail | null;
    composedRoute?: ComposedProjectRoute | null;
    editingTrackId?: number | null;
    hoveredVariantId?: number | null;
    activeWaypoints: Waypoint[];
    discoveredPOIs: POI[];
    poiNotice: string;
    selectedPOICategories: WaypointCategory[];
    // Planner props
    routingMode: RoutingMode;
    routingProfile: RoutingProfile;
    planRole: TrackRole;
    planTripId: number | null;
    planEditingSource: string;
    planDraftSeed: { key: number; name: string; country: string; activity: string } | null;
    plannerNodeCount: number;
    plannerDistM: number;
    plannerAscentM: number;
    plannerDescentM: number;
    canUndo: boolean;
    canRedo: boolean;
    routingBusy: boolean;
    addingWaypointMode: boolean;
    newWptIcon: WaypointIconId;
    newWptName: string;
    newWptDesc: string;
    // Import state
    importBusy: boolean;
    importReport: ImportReport | null;
    // Callbacks
    onToggleOpen: () => void;
    onTabChange: (t: SidebarTab) => void;
    onFilterChange: (f: TrackFilters) => void;
    onSelectTrack: (id: number) => void;
    onFocusProjectTrack?: (id: number) => void;
    onEditProjectTrack?: (id: number | null) => void;
    onToggleVariant?: (id: number) => void;
    onResetVariants?: () => void;
    onHoverVariant?: (id: number | null) => void;
    onDownloadComposed?: () => void;
    onSplitComposed?: () => void;
    onSelectTrip: (id: number) => void;
    onAutoSelectCandidate?: (
      top: { kind: 'trip' | 'track'; id: number } | null,
      activeVisible: boolean,
    ) => void;
    onUpdateTrackMeta: (
      id: number,
      patch: { name?: string; activity_type?: string; track_role?: TrackRole },
    ) => void;
    onDeleteTrack: (id: number) => void;
    onEditTrackInPlanner: () => void;
    onReverseTrack: (id: number) => void;
    onSimplifyTrack: (id: number) => void;
    onCopyTrackShare: (id: number) => void;
    onDeleteTrip: (id: number) => void;
    onCopyTripShare: (id: number) => void;
    onAddVariantToTrip: (tripId: number, role: TrackRole) => void;
    onStartSplitActive: () => void;
    onShareDirChange: (dir: string) => void;
    // Planner callbacks
    onRoutingModeChange: (m: RoutingMode) => void;
    onRoutingProfileChange: (p: RoutingProfile) => void;
    onPlanRoleChange: (r: TrackRole) => void;
    onPlanTripIdChange: (tripId: number | null) => void;
    onUndo: () => void;
    onRedo: () => void;
    onReversePlanned: () => void;
    onClearPlanned: () => void;
    onSavePlanned: (opts: {
      name: string;
      date: string;
      country: string;
      activityType: string;
      trackRole: TrackRole;
      tripId: number | null;
      isDraft: boolean;
      extraSaveDir?: string;
      downloadAfter?: boolean;
    }) => void;
    onSplitPlanned: () => void;
    // Waypoint callbacks
    onToggleAddWaypoint: (on: boolean) => void;
    onNewWptChange: (name: string, icon: WaypointIconId, desc: string) => void;
    onUpdateWaypoint: (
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
    ) => void;
    onDeleteWaypoint: (w: Waypoint) => void;
    onFocusCoord: (lon: number, lat: number) => void;
    onTogglePOICategory: (cat: WaypointCategory) => void;
    onImportPOI: (p: POI) => void;
    // Import callbacks
    onUploadFiles: (files: FileList | File[]) => void;
    onScanFolder: (path: string) => void;
    onRescanArchive: () => void;
    onClearTimeline: () => void;
  }

  let {
    open,
    tab,
    health,
    facets,
    filters,
    trips,
    tracks,
    currentBBox,
    shareDir,
    activeTrack,
    activeTrip,
    composedRoute = null,
    editingTrackId = null,
    hoveredVariantId = null,
    activeWaypoints,
    discoveredPOIs,
    poiNotice,
    selectedPOICategories,
    routingMode,
    routingProfile,
    planRole,
    planTripId,
    planEditingSource,
    planDraftSeed,
    plannerNodeCount,
    plannerDistM,
    plannerAscentM,
    plannerDescentM,
    canUndo,
    canRedo,
    routingBusy,
    addingWaypointMode,
    newWptIcon,
    newWptName,
    newWptDesc,
    importBusy,
    importReport,
    onToggleOpen,
    onTabChange,
    onFilterChange,
    onSelectTrack,
    onFocusProjectTrack,
    onEditProjectTrack,
    onToggleVariant,
    onResetVariants,
    onHoverVariant,
    onDownloadComposed,
    onSplitComposed,
    onSelectTrip,
    onAutoSelectCandidate,
    onUpdateTrackMeta,
    onDeleteTrack,
    onEditTrackInPlanner,
    onReverseTrack,
    onSimplifyTrack,
    onCopyTrackShare,
    onDeleteTrip,
    onCopyTripShare,
    onAddVariantToTrip,
    onStartSplitActive,
    onShareDirChange,
    onRoutingModeChange,
    onRoutingProfileChange,
    onPlanRoleChange,
    onPlanTripIdChange,
    onUndo,
    onRedo,
    onReversePlanned,
    onClearPlanned,
    onSavePlanned,
    onSplitPlanned,
    onToggleAddWaypoint,
    onNewWptChange,
    onUpdateWaypoint,
    onDeleteWaypoint,
    onFocusCoord,
    onTogglePOICategory,
    onImportPOI,
    onUploadFiles,
    onScanFolder,
    onRescanArchive,
    onClearTimeline,
  }: Props = $props();

  // Plan save form state
  let planName = $state('');
  let planDate = $state('');
  let planCountry = $state('');
  let planActivity = $state('hiking');
  let alsoSaveToShare = $state(false);
  let inViewOnly = $state(true);

  // Import folder state
  let folderPath = $state('');
  let dragOver = $state(false);
  let expandedTrips = $state<Record<number, boolean>>({});
  let expandedCountries = $state<Record<string, boolean>>({});
  let itineraryOpen = $state(true);

  const itineraryByWptId = $derived.by(() => {
    const m = new Map<number, ItineraryWaypoint>();
    if (!composedRoute) return m;
    for (const item of composedRoute.itinerary) {
      if (item.waypoint.id) m.set(item.waypoint.id, item);
    }
    return m;
  });

  const projectMainTracks = $derived.by(() => {
    if (!activeTrip) return [];
    return activeTrip.tracks
      .filter((t) => !t.track_role || t.track_role === 'main')
      .sort((a, b) => (a.day_order ?? 999999) - (b.day_order ?? 999999) || a.id - b.id);
  });

  // Inline track rename state
  let trackNameDraft = $state('');
  let trackNameDirty = $state(false);
  let lastTrackRenameId: number | null = null;

  $effect(() => {
    const id = activeTrack?.id ?? null;
    const name = activeTrack?.name ?? '';
    if (id !== lastTrackRenameId) {
      lastTrackRenameId = id;
      trackNameDraft = name;
      trackNameDirty = false;
    } else if (!trackNameDirty) {
      trackNameDraft = name;
    }
  });

  function commitTrackRename() {
    if (!activeTrack) return;
    const trimmed = trackNameDraft.trim();
    trackNameDirty = false;
    if (trimmed && trimmed !== activeTrack.name) {
      onUpdateTrackMeta(activeTrack.id, { name: trimmed });
    } else {
      trackNameDraft = activeTrack.name;
    }
  }

  // Auto-expand the active project in the archive tree
  $effect(() => {
    const tid = activeTrip?.trip.id;
    if (tid && !expandedTrips[tid]) {
      expandedTrips = { ...expandedTrips, [tid]: true };
    }
  });

  // Inline waypoint edit state
  let editingWptIdx = $state<number | null>(null);
  let editWptName = $state('');
  let editWptIcon = $state<WaypointIconId>('flag');
  let editWptDesc = $state('');
  let editWptLat = $state(0);
  let editWptLon = $state(0);
  let editWptEle = $state<number | undefined>(undefined);
  let editWptHasEle = $state<boolean | undefined>(undefined);
  let editSnappedPoi = $state<POI | null>(null);

  $effect(() => {
    const _trackId = activeTrack?.id;
    const _tripId = activeTrip?.trip.id;
    editingWptIdx = null;
    editSnappedPoi = null;
  });

  function startEditWpt(idx: number, w: Waypoint) {
    editingWptIdx = idx;
    editWptName = w.name || '';
    editWptIcon = resolveWaypointIcon(w.icon, w.category).id;
    editWptDesc = w.desc || '';
    editWptLat = w.lat;
    editWptLon = w.lon;
    editWptEle = w.has_ele ? w.ele : undefined;
    editWptHasEle = w.has_ele ? true : undefined;
    editSnappedPoi = null;
  }

  function handleEditPickPOI(p: POI) {
    const resolved = resolveWaypointIcon(p.icon, p.category);
    editWptName = p.name;
    editWptIcon = resolved.id;
    editWptLat = p.lat;
    editWptLon = p.lon;
    if (p.has_ele && p.ele !== undefined) {
      editWptEle = p.ele;
      editWptHasEle = true;
    } else {
      editWptEle = undefined;
      editWptHasEle = undefined;
    }
    if (!editWptDesc.trim() && p.desc) {
      editWptDesc = p.desc;
    }
    editSnappedPoi = p;
  }

  function handleEditUnsnap(w: Waypoint) {
    editWptLat = w.lat;
    editWptLon = w.lon;
    editWptEle = w.has_ele ? w.ele : undefined;
    editWptHasEle = w.has_ele ? true : undefined;
    editSnappedPoi = null;
  }

  function saveEditWpt(w: Waypoint) {
    const resolved = resolveWaypointIcon(editWptIcon);
    const patch: {
      name: string;
      desc: string;
      category: WaypointCategory;
      icon: WaypointIconId;
      lat?: number;
      lon?: number;
      ele?: number;
      has_ele?: boolean;
    } = {
      name: editWptName.trim(),
      desc: editWptDesc.trim(),
      icon: resolved.id,
      category: categoryForIcon(resolved.id),
    };
    if (editSnappedPoi) {
      patch.lat = editWptLat;
      patch.lon = editWptLon;
      if (editWptHasEle && editWptEle !== undefined) {
        patch.ele = editWptEle;
        patch.has_ele = true;
      }
    }
    onUpdateWaypoint(w, patch);
    editingWptIdx = null;
    editSnappedPoi = null;
  }

  $effect(() => {
    if (health?.import_dir && !folderPath) {
      folderPath = health.import_dir;
    }
  });

  // Pre-fill Plan form when user clicks "Edit in Planner" on an existing track
  let lastSeedKey = 0;
  $effect(() => {
    if (planDraftSeed && planDraftSeed.key !== lastSeedKey) {
      lastSeedKey = planDraftSeed.key;
      planName = planDraftSeed.name;
      planCountry = planDraftSeed.country;
      planActivity = planDraftSeed.activity || 'hiking';
    }
  });

  function trackInBBox(tr: Track, bbox: [number, number, number, number]): boolean {
    const [minLon, minLat, maxLon, maxLat] = bbox;
    return tr.max_lon >= minLon && tr.min_lon <= maxLon && tr.max_lat >= minLat && tr.min_lat <= maxLat;
  }

  // Strictly filter sidebar tracks to those visible in the current map viewport by default
  const visibleTracks = $derived.by(() => {
    if (!inViewOnly || !currentBBox) return tracks;
    return tracks.filter((tr) => trackInBBox(tr, currentBBox));
  });

  // Group standalone tracks & trips by country
  const groupedArchive = $derived.by(() => {
    const map = new Map<string, { trips: Trip[]; tracks: Track[] }>();
    const ensure = (c: string) => {
      const k = c || 'Unknown';
      if (!map.has(k)) map.set(k, { trips: [], tracks: [] });
      return map.get(k)!;
    };

    const visibleTripIds = new Set<number>();
    for (const tr of visibleTracks) {
      if (tr.trip_id) {
        visibleTripIds.add(tr.trip_id);
      } else {
        ensure(tr.country).tracks.push(tr);
      }
    }

    const restrictTrips =
      (inViewOnly && Boolean(currentBBox)) ||
      Boolean(
        filters.country ||
          filters.activity_type ||
          filters.year ||
          filters.source ||
          filters.status ||
          filters.q,
      );

    for (const tp of trips) {
      if (!restrictTrips || visibleTripIds.has(tp.id)) {
        ensure(tp.country).trips.push(tp);
      }
    }

    return Array.from(map.entries()).sort(([a], [b]) => {
      if (a === '_drafts') return -1;
      if (b === '_drafts') return 1;
      return a.localeCompare(b);
    });
  });

  const tracksByTrip = $derived.by(() => {
    const m = new Map<number, Track[]>();
    for (const tr of visibleTracks) {
      if (!tr.trip_id) continue;
      if (!m.has(tr.trip_id)) m.set(tr.trip_id, []);
      m.get(tr.trip_id)!.push(tr);
    }
    return m;
  });

  const topArchiveItem = $derived.by<{ kind: 'trip' | 'track'; id: number } | null>(() => {
    for (const [, group] of groupedArchive) {
      if (group.trips.length > 0) {
        return { kind: 'trip', id: group.trips[0].id };
      }
      if (group.tracks.length > 0) {
        return { kind: 'track', id: group.tracks[0].id };
      }
    }
    return null;
  });

  const activeItemVisible = $derived.by(() => {
    if (activeTrack) {
      return visibleTracks.some((tr) => tr.id === activeTrack.id);
    }
    if (activeTrip) {
      return groupedArchive.some(([, g]) => g.trips.some((tp) => tp.id === activeTrip.trip.id));
    }
    return false;
  });

  // Always auto-select the top item in the sidebar list once viewport/tracks are ready
  $effect(() => {
    const _tab = tab;
    const _adding = addingWaypointMode;
    if (inViewOnly && !currentBBox) return;
    onAutoSelectCandidate?.(topArchiveItem, activeItemVisible);
  });

  const filterActivityChoices = $derived.by(() => {
    const set = new Set<string>(ACTIVITY_OPTIONS.map((a) => a.id));
    for (const a of facets.activities) set.add(a);
    return Array.from(set);
  });

  function roleMeta(role?: string) {
    return TRACK_ROLES.find((r) => r.id === role) ?? TRACK_ROLES[0];
  }

  function patchFilter(partial: Partial<TrackFilters>) {
    onFilterChange({ ...filters, ...partial });
  }

  function resetFilters() {
    onFilterChange({ country: '', activity_type: '', year: '', source: '', status: '', q: '' });
  }

  function isCountryExpanded(c: string): boolean {
    if (c in expandedCountries) return expandedCountries[c];
    return true;
  }

  function toggleCountry(c: string) {
    expandedCountries = { ...expandedCountries, [c]: !isCountryExpanded(c) };
  }

  function toggleTripExpand(id: number) {
    expandedTrips = { ...expandedTrips, [id]: !expandedTrips[id] };
  }

  function handleDrop(e: DragEvent) {
    e.preventDefault();
    dragOver = false;
    if (e.dataTransfer?.files?.length) {
      onUploadFiles(e.dataTransfer.files);
    }
  }

  function iconMeta(icon?: string, cat?: string) {
    return resolveWaypointIcon(icon, cat);
  }

  const hasWaypointTarget = $derived(Boolean(activeTrack || activeTrip || tab === 'plan'));
</script>

<!-- Collapsed floating toggle button -->
{#if !open}
  <button class="open-pill" onclick={onToggleOpen} title="Open sidebar">
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <line x1="3" y1="6" x2="21" y2="6" />
      <line x1="3" y1="12" x2="21" y2="12" />
      <line x1="3" y1="18" x2="21" y2="18" />
    </svg>
    <span>gpx-atlas</span>
  </button>
{/if}

{#if open}
  <aside class="sidebar">
    <header class="sb-head">
      <div class="brand">
        <span class="logo">⛰</span>
        <div>
          <div class="brand-title">gpx-atlas</div>
          {#if health}
            <div class="muted" style="font-size:10.5px">
              {health.tracks} tracks · {health.trips} projects
            </div>
          {/if}
        </div>
      </div>
      <button class="icon-btn" onclick={onToggleOpen} title="Collapse sidebar">✕</button>
    </header>

    <nav class="tabs">
      <button class:active={tab === 'archive'} onclick={() => onTabChange('archive')}>Archive</button>
      <button class:active={tab === 'plan'} onclick={() => onTabChange('plan')}>Plan</button>
      <button class:active={tab === 'waypoints'} onclick={() => onTabChange('waypoints')}>
        Waypoints
      </button>
      <button class:active={tab === 'import'} onclick={() => onTabChange('import')}>Import</button>
    </nav>

    <div class="sb-body">
      <!-- TAB 1: ARCHIVE -->
      {#if tab === 'archive'}
        <div class="filter-box">
          <input
            type="search"
            placeholder="Search tracks or countries…"
            value={filters.q}
            oninput={(e) => patchFilter({ q: e.currentTarget.value })}
          />
          <div class="filter-grid">
            <select
              value={filters.country}
              onchange={(e) => patchFilter({ country: e.currentTarget.value })}
            >
              <option value="">All Countries</option>
              {#each facets.countries as c}
                <option value={c}>{c}</option>
              {/each}
            </select>
            <select
              value={filters.activity_type}
              onchange={(e) => patchFilter({ activity_type: e.currentTarget.value })}
            >
              <option value="">All Activities</option>
              {#each filterActivityChoices as a}
                <option value={a}>{formatActivityLabel(a)}</option>
              {/each}
            </select>
            <select
              value={filters.year}
              onchange={(e) => patchFilter({ year: e.currentTarget.value })}
            >
              <option value="">All Years</option>
              {#each facets.years as y}
                <option value={String(y)}>{y}</option>
              {/each}
            </select>
            <select
              value={filters.source}
              onchange={(e) => patchFilter({ source: e.currentTarget.value })}
            >
              <option value="">All Sources</option>
              {#each facets.sources as s}
                <option value={s}>{s}</option>
              {/each}
            </select>
          </div>
          <div class="row-between view-bar">
            <span class="small muted">
              {inViewOnly ? `On screen: ${visibleTracks.length} / ${tracks.length}` : `All: ${tracks.length}`}
            </span>
            <div class="row-inline">
              {#if filters.country || filters.activity_type || filters.year || filters.source || filters.q}
                <button class="link-btn small" onclick={resetFilters}>Reset</button>
              {/if}
              <button
                class="small"
                class:active={inViewOnly}
                onclick={() => (inViewOnly = !inViewOnly)}
                title="Only list tracks visible inside the current map screen"
              >
                {inViewOnly ? 'In View Only' : 'Show All'}
              </button>
            </div>
          </div>
        </div>

        <!-- Active Project Route Composer card -->
        {#if activeTrip}
          {@const cStats = composedRoute?.composedStats}
          {@const distM = cStats ? cStats.distanceM : activeTrip.trip.total_distance_m}
          {@const ascM = cStats ? cStats.ascentM : activeTrip.trip.total_ascent_m}
          {@const descM = cStats ? cStats.descentM : activeTrip.trip.total_descent_m}
          {@const hasActiveVars = Boolean(composedRoute?.hasActiveVariants)}
          {@const activeVarSet = new Set(composedRoute?.activeVariantIds ?? [])}
          {@const onRouteCount = composedRoute?.onRouteWaypoints.length ?? 0}
          {@const bypassedCount = composedRoute?.bypassedWaypointIds.size ?? 0}

          <div class="card active-card">
            <div class="row-between">
              <strong class="ellipsis" title={activeTrip.trip.name}>🗺 {activeTrip.trip.name}</strong>
              <div class="row-inline">
                {#if hasActiveVars && onResetVariants}
                  <button
                    class="link-btn small"
                    onclick={onResetVariants}
                    title="Reset back to pure Main route"
                  >
                    Reset
                  </button>
                {/if}
                <span class="chip">{activeTrip.tracks.length} tracks</span>
              </div>
            </div>

            <!-- Live Composed Route Totals -->
            <div class="proj-stats-grid">
              <div class="proj-stat">
                <div class="muted" style="font-size:10px">Distance</div>
                <strong>{formatDist(distM)}</strong>
                {#if hasActiveVars && composedRoute}
                  <div
                    class="delta-mini"
                    class:shorter={composedRoute.deltaDistM < -50}
                    class:longer={composedRoute.deltaDistM > 50}
                  >
                    {formatSignedDist(composedRoute.deltaDistM)}
                  </div>
                {/if}
              </div>
              <div class="proj-stat">
                <div class="muted" style="font-size:10px">Ascent</div>
                <strong style="color:#4ade80">+{formatEle(ascM)}</strong>
                {#if hasActiveVars && composedRoute && Math.abs(composedRoute.deltaAscentM) >= 5}
                  <div
                    class="delta-mini"
                    class:shorter={composedRoute.deltaAscentM < 0}
                    class:longer={composedRoute.deltaAscentM > 0}
                  >
                    {formatSignedEle(composedRoute.deltaAscentM)}
                  </div>
                {/if}
              </div>
              <div class="proj-stat">
                <div class="muted" style="font-size:10px">Descent</div>
                <strong style="color:#fb923c">-{formatEle(descM)}</strong>
                {#if hasActiveVars && composedRoute && Math.abs(composedRoute.deltaDescentM) >= 5}
                  <div
                    class="delta-mini"
                    class:shorter={composedRoute.deltaDescentM < 0}
                    class:longer={composedRoute.deltaDescentM > 0}
                  >
                    {formatSignedEle(composedRoute.deltaDescentM)}
                  </div>
                {/if}
              </div>
            </div>

            <!-- Main route row(s) -->
            <div class="proj-track-list">
              {#each projectMainTracks as ptr}
                <div class="proj-main-row" class:editing={editingTrackId === ptr.id}>
                  <span class="swatch" style="background:{roleColor('main', ptr.color)}"></span>
                  <span class="ellipsis" style="flex:1;font-weight:600">{ptr.name}</span>
                  <span class="muted small">{formatDist(ptr.distance_m)}</span>
                  <button
                    class="icon-btn tiny"
                    class:active={editingTrackId === ptr.id}
                    onclick={() => onEditProjectTrack?.(editingTrackId === ptr.id ? null : ptr.id)}
                    title={editingTrackId === ptr.id ? 'Close track editor' : 'Edit this track'}
                  >
                    ✎
                  </button>
                </div>
              {/each}
            </div>

            <!-- Variants (Shortcuts / Alternatives / Bailouts) with toggle checkboxes + net deltas -->
            {#if composedRoute && composedRoute.variants.length > 0}
              <div class="proj-subhead">
                <span class="sec-label" style="margin:0">Shortcuts & Alternatives</span>
                <span class="muted" style="font-size:10px">click to toggle</span>
              </div>
              <div class="variant-list">
                {#each composedRoute.variants as v}
                  {@const checked = activeVarSet.has(v.track.id)}
                  {@const rm = roleMeta(v.role)}
                  <div
                    class="variant-row"
                    class:checked
                    class:hovered={hoveredVariantId === v.track.id}
                    class:editing={editingTrackId === v.track.id}
                    style="--var-color:{v.color}"
                    role="presentation"
                    onmouseenter={() => onHoverVariant?.(v.track.id)}
                    onmouseleave={() => onHoverVariant?.(null)}
                  >
                    <button
                      type="button"
                      class="variant-toggle-btn"
                      onclick={() =>
                        v.mode !== 'detached'
                          ? onToggleVariant?.(v.track.id)
                          : onEditProjectTrack?.(editingTrackId === v.track.id ? null : v.track.id)}
                      title={v.mode === 'detached'
                        ? 'Detached from main route — click to edit'
                        : checked
                          ? 'Click to remove from active route'
                          : 'Click to take this variant on active route'}
                    >
                      <span class="var-check" class:checked class:detached={v.mode === 'detached'}>
                        {#if v.mode === 'detached'}
                          •
                        {:else if checked}
                          ✓
                        {/if}
                      </span>
                      <div class="var-body">
                        <div class="var-top">
                          <span class="ellipsis var-name">{v.track.name}</span>
                          {#if v.mode !== 'detached'}
                            <span
                              class="var-delta"
                              class:shorter={v.deltaDistM < -50}
                              class:longer={v.deltaDistM > 50}
                            >
                              {formatSignedDist(v.deltaDistM)}
                            </span>
                          {:else}
                            <span class="muted" style="font-size:10px">detached</span>
                          {/if}
                        </div>
                        <div class="var-meta muted">
                          <span class="role-badge" style="border-color:{rm.color};color:{rm.color}">
                            {rm.short}
                          </span>
                          <span>{formatDist(v.variantDistM)}</span>
                          {#if v.mode !== 'detached' && Math.abs(v.deltaAscentM) >= 5}
                            <span>· {formatSignedEle(v.deltaAscentM)}</span>
                          {/if}
                          {#if v.mode === 'splice'}
                            <span>· km {v.startKmOnMain.toFixed(0)}–{v.endKmOnMain.toFixed(0)}</span>
                          {:else if v.mode === 'bailout'}
                            <span>· exit @ km {v.startKmOnMain.toFixed(0)}</span>
                          {/if}
                        </div>
                      </div>
                    </button>
                    <button
                      type="button"
                      class="icon-btn tiny"
                      class:active={editingTrackId === v.track.id}
                      onclick={() =>
                        onEditProjectTrack?.(editingTrackId === v.track.id ? null : v.track.id)}
                      title={editingTrackId === v.track.id ? 'Close track editor' : 'Edit this track'}
                    >
                      ✎
                    </button>
                  </div>
                {/each}
              </div>
            {:else if activeTrip.tracks.length > projectMainTracks.length}
              <div class="muted small">Calculating shortcuts & deltas…</div>
            {/if}

            <!-- Collapsible Waypoint Itinerary along Composed Route -->
            {#if composedRoute && composedRoute.itinerary.length > 0}
              <div class="itinerary-box">
                <button
                  type="button"
                  class="itinerary-head"
                  onclick={() => (itineraryOpen = !itineraryOpen)}
                >
                  <span>
                    {itineraryOpen ? '▾' : '▸'} <strong>Itinerary</strong> · {onRouteCount} on route
                  </span>
                  {#if bypassedCount > 0}
                    <span class="chip muted-chip">{bypassedCount} bypassed</span>
                  {/if}
                </button>
                {#if itineraryOpen}
                  <div class="itinerary-list">
                    {#each composedRoute.itinerary as item}
                      {@const w = item.waypoint}
                      {@const meta = iconMeta(w.icon, w.category)}
                      <button
                        type="button"
                        class="itin-row"
                        class:bypassed={item.status === 'bypassed'}
                        onclick={() => onFocusCoord(w.lon, w.lat)}
                        title={item.status === 'on-route'
                          ? `${w.name || meta.label} @ ${formatDist(item.cumDistM)} (leg ${formatDist(item.legDistM)}, +${formatEle(item.legAscentM)})`
                          : `${w.name || meta.label} — bypassed by active route`}
                      >
                        <span class="itin-dot" style="background:{meta.color}">
                          <svg
                            width="10"
                            height="10"
                            viewBox="0 0 24 24"
                            fill="none"
                            stroke="currentColor"
                            stroke-width="2.2"
                            stroke-linecap="round"
                            stroke-linejoin="round"
                            aria-hidden="true"
                          >
                            {@html meta.svgInner}
                          </svg>
                        </span>
                        <span class="ellipsis itin-name">{w.name || meta.label}</span>
                        {#if item.status === 'on-route'}
                          <span class="itin-km">
                            {formatDist(item.cumDistM)}
                            <span class="muted"> (+{formatDist(item.legDistM)})</span>
                          </span>
                        {:else}
                          <span class="bypass-tag">Bypassed</span>
                        {/if}
                      </button>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}

            <div class="btn-wrap">
              {#if composedRoute && onDownloadComposed}
                <button
                  class="small"
                  class:success={hasActiveVars}
                  class:primary={!hasActiveVars}
                  onclick={onDownloadComposed}
                  title="Download the active composed route + on-route waypoints as a single GPX"
                >
                  ⬇ Active GPX
                </button>
              {/if}
              {#if composedRoute && onSplitComposed}
                <button
                  class="small"
                  onclick={onSplitComposed}
                  title="Split the currently active route combination into multi-day tracks"
                >
                  ✂ Split Active
                </button>
              {/if}
              <button
                class="small"
                onclick={() => onAddVariantToTrip(activeTrip.trip.id, 'shortcut')}
              >
                + Shortcut / Alt
              </button>
              <a class="btn-link small" href="/api/trips/{activeTrip.trip.id}/download?mode=zip">
                ⬇ ZIP
              </a>
              <button
                class="small"
                onclick={() => onCopyTripShare(activeTrip.trip.id)}
                title="Copy all project GPX files into {shareDir}"
              >
                📤 Share
              </button>
              <button class="small danger" onclick={() => onDeleteTrip(activeTrip.trip.id)}>
                Delete
              </button>
            </div>
          </div>
        {/if}

        <!-- Active / Focused Track editor card (hidden in Project mode until user clicks ✎ on a track) -->
        {#if activeTrack && (!activeTrip || editingTrackId === activeTrack.id)}
          <div class="card" class:active-card={!activeTrip} class:focused-track-card={Boolean(activeTrip)}>
            <div class="row-between">
              <span class="sec-label" style="margin:0">
                {activeTrip ? 'Editing Track' : 'Selected Track'}
              </span>
              <div class="row-inline">
                <span class="chip">{activeTrack.status}</span>
                {#if activeTrip && onEditProjectTrack}
                  <button
                    class="icon-btn tiny"
                    onclick={() => onEditProjectTrack(null)}
                    title="Close track editor"
                  >
                    ✕
                  </button>
                {/if}
              </div>
            </div>
            <div class="rename-row">
              <input
                type="text"
                class="rename-input"
                value={trackNameDraft}
                oninput={(e) => {
                  trackNameDraft = e.currentTarget.value;
                  trackNameDirty = true;
                }}
                onblur={commitTrackRename}
                onkeydown={(e) => {
                  if (e.key === 'Enter') {
                    e.currentTarget.blur();
                  } else if (e.key === 'Escape') {
                    trackNameDraft = activeTrack.name;
                    trackNameDirty = false;
                    e.currentTarget.blur();
                  }
                }}
                title="Rename track"
              />
              {#if trackNameDirty && trackNameDraft.trim() && trackNameDraft.trim() !== activeTrack.name}
                <button class="small primary" onclick={commitTrackRename}>Save</button>
              {/if}
            </div>
            <div class="muted small">
              {activeTrack.country} · {formatDist(activeTrack.distance_m)}
              {#if activeTrack.has_ele}
                · +{formatEle(activeTrack.ascent_m)} / -{formatEle(activeTrack.descent_m)}
              {/if}
            </div>
            <div class="two-col">
              <select
                value={activeTrack.activity_type}
                onchange={(e) =>
                  onUpdateTrackMeta(activeTrack.id, { activity_type: e.currentTarget.value })}
              >
                {#each ACTIVITY_OPTIONS as a}
                  <option value={a.id}>{a.label}</option>
                {/each}
              </select>
              <select
                value={activeTrack.track_role || 'main'}
                onchange={(e) =>
                  onUpdateTrackMeta(activeTrack.id, {
                    track_role: e.currentTarget.value as TrackRole,
                  })}
              >
                {#each TRACK_ROLES as r}
                  <option value={r.id}>{r.label}</option>
                {/each}
              </select>
            </div>
            <div class="btn-wrap">
              <button class="small primary" onclick={onEditTrackInPlanner}>✎ Edit in Planner</button>
              <button class="small" onclick={onStartSplitActive}>✂ Split Days</button>
              <a class="btn-link small" href="/api/tracks/{activeTrack.id}/download">⬇ GPX</a>
              <button
                class="small"
                onclick={() => onCopyTrackShare(activeTrack.id)}
                title="Copy GPX to share folder ({shareDir})"
              >
                📤 Share Copy
              </button>
              <button class="small" onclick={() => onReverseTrack(activeTrack.id)}>⇄ Reverse</button>
              <button class="small" onclick={() => onSimplifyTrack(activeTrack.id)}>≈ Simplify</button>
              <button class="small danger" onclick={() => onDeleteTrack(activeTrack.id)}>Delete</button>
            </div>
          </div>
        {/if}

        <!-- Country tree -->
        {#if groupedArchive.length === 0}
          <div class="empty-box muted">
            {#if tracks.length > 0 && inViewOnly}
              No tracks visible in this map area ({tracks.length} exist elsewhere). Pan/zoom out or
              click <strong>In View Only</strong> to browse all.
            {:else}
              No GPX tracks yet. Switch to <strong>Plan</strong> to draw a route or
              <strong>Import</strong> to load GPX / Garmin / Strava / Google Timeline files.
            {/if}
          </div>
        {:else}
          <div class="tree">
            {#each groupedArchive as [country, group]}
              <div class="country-group">
                <button class="country-head" onclick={() => toggleCountry(country)}>
                  <span>
                    {isCountryExpanded(country) ? '▾' : '▸'}
                    <strong>{country === '_drafts' ? 'Drafts (_drafts)' : country}</strong>
                  </span>
                  <span class="chip">{group.trips.length + group.tracks.length}</span>
                </button>

                {#if isCountryExpanded(country)}
                  <div class="country-items">
                    {#each group.trips as tp}
                      {@const tripTracks = tracksByTrip.get(tp.id) ?? []}
                      <div class="trip-item" class:selected={activeTrip?.trip.id === tp.id}>
                        <div class="row-between">
                          <button class="item-main" onclick={() => onSelectTrip(tp.id)}>
                            <span class="ellipsis">
                              <strong>🗺 {tp.name}</strong>
                              {#if tp.trip_date}
                                <span class="muted small"> ({tp.trip_date})</span>
                              {/if}
                            </span>
                            <span class="muted small">
                              {tp.track_count}d · {formatDist(tp.total_distance_m)} · +{formatEle(
                                tp.total_ascent_m,
                              )}
                            </span>
                          </button>
                          <button
                            class="icon-btn small"
                            onclick={() => toggleTripExpand(tp.id)}
                            title="Expand days"
                          >
                            {expandedTrips[tp.id] ? '▾' : '▸'}
                          </button>
                        </div>

                        {#if expandedTrips[tp.id] && tripTracks.length > 0}
                          <div class="day-list">
                            {#each tripTracks as dtr}
                              {@const rm = roleMeta(dtr.track_role)}
                              <button
                                class="day-row"
                                class:selected={editingTrackId === dtr.id || (!activeTrip && activeTrack?.id === dtr.id)}
                                onclick={() =>
                                  activeTrip?.trip.id === tp.id && onEditProjectTrack
                                    ? onEditProjectTrack(dtr.id)
                                    : activeTrip?.trip.id === tp.id && onFocusProjectTrack
                                      ? onFocusProjectTrack(dtr.id)
                                      : onSelectTrack(dtr.id)}
                              >
                                <span class="swatch" style="background:{roleColor(dtr.track_role, dtr.color)}"></span>
                                <span class="ellipsis">{dtr.name}</span>
                                {#if dtr.track_role && dtr.track_role !== 'main'}
                                  <span
                                    class="role-badge"
                                    style="border-color:{rm.color};color:{rm.color}"
                                  >
                                    {rm.short}
                                  </span>
                                {/if}
                                <span class="muted small">{formatDist(dtr.distance_m)}</span>
                              </button>
                            {/each}
                          </div>
                        {/if}
                      </div>
                    {/each}

                    {#each group.tracks as tr}
                      {@const rm = roleMeta(tr.track_role)}
                      <button
                        class="track-row"
                        class:selected={activeTrack?.id === tr.id}
                        onclick={() => onSelectTrack(tr.id)}
                      >
                        <div class="row-between" style="width:100%">
                          <span class="row-inline ellipsis">
                            <span class="swatch" style="background:{roleColor(tr.track_role, tr.color)}"></span>
                            <span class="ellipsis">{tr.name}</span>
                            {#if tr.track_role && tr.track_role !== 'main'}
                              <span
                                class="role-badge"
                                style="border-color:{rm.color};color:{rm.color}"
                              >
                                {rm.short}
                              </span>
                            {/if}
                          </span>
                          <span class="small muted">{formatDist(tr.distance_m)}</span>
                        </div>
                        <div class="row-between small muted" style="width:100%">
                          <span>
                            {formatActivityLabel(tr.activity_type)}
                            {tr.start_time ? ` · ${tr.start_time.slice(0, 10)}` : ''}
                          </span>
                          <span>+{formatEle(tr.ascent_m)}</span>
                        </div>
                      </button>
                    {/each}
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        {/if}

      <!-- TAB 2: ROUTE PLANNER -->
      {:else if tab === 'plan'}
        <div class="stack">
          {#if planEditingSource}
            <div class="copy-banner small">
              ✎ Editing copy of <strong>{planEditingSource}</strong> — original GPX stays untouched.
              Drag nodes to reroute, right-click a node to remove/trim, or click map to extend.
            </div>
          {:else}
            <div class="hint small">
              Click map to add points · Drag any node to reroute · Right-click a node to remove ·
              Toggle <strong>Follow Path</strong> / <strong>Direct Line</strong> per segment.
            </div>
          {/if}

          <div class="sec-label">Segment Mode (shortcuts: F / D)</div>
          <div class="two-col">
            <button
              class:active={routingMode === 'follow'}
              onclick={() => onRoutingModeChange('follow')}
            >
              〰 Follow Path
            </button>
            <button
              class:active={routingMode === 'direct'}
              onclick={() => onRoutingModeChange('direct')}
            >
              ⟋ Direct Line
            </button>
          </div>

          {#if routingMode === 'follow'}
            <div class="sec-label">Routing Profile (BRouter)</div>
            <div class="four-col">
              {#each [['hiking', 'Hiking'], ['gravel', 'Gravel'], ['cycling', 'Road'], ['mtb', 'MTB']] as [id, label]}
                <button
                  class="small"
                  class:active={routingProfile === id}
                  onclick={() => onRoutingProfileChange(id as RoutingProfile)}
                >
                  {label}
                </button>
              {/each}
            </div>
          {/if}

          <div class="stats-card">
            <div>
              <div class="muted small">Distance</div>
              <strong>{formatDist(plannerDistM)}</strong>
            </div>
            <div>
              <div class="muted small">Ascent</div>
              <strong style="color:#4ade80">+{formatEle(plannerAscentM)}</strong>
            </div>
            <div>
              <div class="muted small">Descent</div>
              <strong style="color:#fb923c">-{formatEle(plannerDescentM)}</strong>
            </div>
            <div>
              <div class="muted small">Nodes</div>
              <strong>{plannerNodeCount}</strong>
            </div>
          </div>

          {#if routingBusy}
            <div class="small" style="color:var(--accent)">Calculating route & DEM elevation…</div>
          {/if}

          <div class="btn-wrap">
            <button class="small" disabled={!canUndo} onclick={onUndo}>↶ Undo</button>
            <button class="small" disabled={!canRedo} onclick={onRedo}>↷ Redo</button>
            <button class="small" disabled={plannerNodeCount < 2} onclick={onReversePlanned}>
              ⇄ Reverse
            </button>
            <button
              class="small"
              disabled={plannerNodeCount < 2}
              onclick={onSplitPlanned}
            >
              ✂ Split Days
            </button>
            <button class="small danger" disabled={plannerNodeCount === 0} onclick={onClearPlanned}>
              Clear
            </button>
          </div>

          <hr class="sep" />

          <div class="sec-label">Save Planned GPX / Shortcut / Alternative</div>
          <div class="four-col">
            {#each TRACK_ROLES as r}
              <button
                class="small"
                class:active={planRole === r.id}
                onclick={() => onPlanRoleChange(r.id)}
              >
                {r.short}
              </button>
            {/each}
          </div>

          <input
            type="text"
            placeholder={planRole === 'main' ? 'Route name' : `${roleMeta(planRole).label} name`}
            bind:value={planName}
          />

          <select
            value={planTripId ? String(planTripId) : ''}
            onchange={(e) => {
              const v = e.currentTarget.value;
              onPlanTripIdChange(v ? Number(v) : null);
            }}
          >
            <option value="">Standalone (auto country folder)</option>
            {#each trips as tp}
              <option value={String(tp.id)}>Attach to Project: {tp.name} ({tp.country})</option>
            {/each}
          </select>

          {#if !planTripId}
            <div class="two-col">
              <input type="text" placeholder="Date (YYYY-MM-DD / MM)" bind:value={planDate} />
              <input type="text" placeholder="Country (auto)" bind:value={planCountry} />
            </div>
          {/if}

          <select bind:value={planActivity}>
            {#each ACTIVITY_OPTIONS as a}
              <option value={a.id}>{a.label}</option>
            {/each}
          </select>

          <div class="share-box">
            <label class="check-inline small">
              <input type="checkbox" bind:checked={alsoSaveToShare} />
              <span>Also save copy to another folder (for sharing)</span>
            </label>
            {#if alsoSaveToShare}
              <input
                type="text"
                placeholder="/path/to/share/folder (e.g. ~/Desktop)"
                value={shareDir}
                oninput={(e) => onShareDirChange(e.currentTarget.value)}
              />
            {/if}
          </div>

          <div class="two-col">
            <button
              disabled={plannerNodeCount < 2 || routingBusy || Boolean(planTripId)}
              onclick={() =>
                onSavePlanned({
                  name: planName.trim() || 'Draft Route',
                  date: planDate.trim(),
                  country: planCountry.trim(),
                  activityType: planActivity,
                  trackRole: planRole,
                  tripId: null,
                  isDraft: true,
                  extraSaveDir: alsoSaveToShare ? shareDir.trim() : '',
                })}
            >
              Save to _drafts
            </button>
            <button
              class="primary"
              disabled={plannerNodeCount < 2 || routingBusy}
              onclick={() =>
                onSavePlanned({
                  name: planName.trim() || (planRole === 'main' ? 'Planned Route' : roleMeta(planRole).label),
                  date: planDate.trim(),
                  country: planCountry.trim(),
                  activityType: planActivity,
                  trackRole: planRole,
                  tripId: planTripId,
                  isDraft: false,
                  extraSaveDir: alsoSaveToShare ? shareDir.trim() : '',
                })}
            >
              {planTripId ? 'Save into Project' : 'Save to Archive'}
            </button>
          </div>
          <button
            class="success"
            disabled={plannerNodeCount < 2 || routingBusy}
            onclick={() =>
              onSavePlanned({
                name: planName.trim() || (planRole === 'main' ? 'Planned Route' : roleMeta(planRole).label),
                date: planDate.trim(),
                country: planCountry.trim(),
                activityType: planActivity,
                trackRole: planRole,
                tripId: planTripId,
                isDraft: false,
                extraSaveDir: alsoSaveToShare ? shareDir.trim() : '',
                downloadAfter: true,
              })}
          >
            ⬇ Save & Download GPX (for sharing)
          </button>
        </div>

      <!-- TAB 3: WAYPOINTS & CATEGORY POI IMPORT -->
      {:else if tab === 'waypoints'}
        <div class="stack">
          <div class="card">
            <div class="sec-label">Add Waypoint to Active Project / Track</div>
            {#if !hasWaypointTarget}
              <div class="muted small">
                Select a project/track in <strong>Archive</strong> or switch to <strong>Plan</strong> to
                attach waypoints.
              </div>
            {:else}
              <input
                type="text"
                placeholder="Default name (optional — or pick from nearby POIs)"
                value={newWptName}
                oninput={(e) => onNewWptChange(e.currentTarget.value, newWptIcon, newWptDesc)}
              />
              <IconPicker
                value={newWptIcon}
                onchange={(ic) => onNewWptChange(newWptName, ic, newWptDesc)}
              />
              <input
                type="text"
                placeholder="Optional note / description"
                value={newWptDesc}
                oninput={(e) => onNewWptChange(newWptName, newWptIcon, e.currentTarget.value)}
              />
              <button
                class:primary={!addingWaypointMode}
                class:active={addingWaypointMode}
                onclick={() => onToggleAddWaypoint(!addingWaypointMode)}
              >
                {addingWaypointMode
                  ? 'Click Map to Place Waypoint (Cancel)'
                  : '+ Click Map to Add Waypoint'}
              </button>
              <div class="muted" style="font-size:10.5px;line-height:1.35">
                Clicking the map opens a popup proposing the 3 closest POIs within 500 m.
              </div>
            {/if}
          </div>

          <!-- Active waypoints list -->
          <div class="sec-label">Project / Track Waypoints ({activeWaypoints.length})</div>
          {#if activeWaypoints.length === 0}
            <div class="muted small">No waypoints on current project/track yet.</div>
          {:else}
            <div class="wpt-list">
              {#each activeWaypoints as w, idx}
                {@const meta = iconMeta(w.icon, w.category)}
                {#if editingWptIdx === idx}
                  <div class="wpt-edit-card">
                    <NearbyPOIDropdown
                      lat={w.lat}
                      lon={w.lon}
                      excludeWptId={w.id && w.id > 0 ? w.id : 0}
                      autoOpen={!w.name?.trim()}
                      selectedPoiId={editSnappedPoi?.id ?? null}
                      onSelect={handleEditPickPOI}
                    />
                    {#if editSnappedPoi}
                      <div class="snap-row small">
                        <span>
                          Snapped to POI{editSnappedPoi.distance_m !== undefined
                            ? ` (${formatDist(editSnappedPoi.distance_m)})`
                            : ''}
                        </span>
                        <button
                          type="button"
                          class="link-btn small"
                          onclick={() => handleEditUnsnap(w)}
                        >
                          Keep original pos
                        </button>
                      </div>
                    {/if}
                    <input type="text" placeholder="Waypoint name" bind:value={editWptName} />
                    <IconPicker value={editWptIcon} onchange={(ic) => (editWptIcon = ic)} compact />
                    <input type="text" placeholder="Optional note" bind:value={editWptDesc} />
                    <div class="two-col">
                      <button class="small primary" onclick={() => saveEditWpt(w)}>Save</button>
                      <button
                        class="small"
                        onclick={() => {
                          editingWptIdx = null;
                          editSnappedPoi = null;
                        }}
                      >
                        Cancel
                      </button>
                    </div>
                  </div>
                {:else}
                  {@const itin = w.id ? itineraryByWptId.get(w.id) : undefined}
                  <div class="wpt-row" class:bypassed-wpt={itin?.status === 'bypassed'}>
                    <button class="wpt-focus" onclick={() => onFocusCoord(w.lon, w.lat)}>
                      <span class="dot" style="background:{meta.color}">
                        <svg
                          width="12"
                          height="12"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="2.1"
                          stroke-linecap="round"
                          stroke-linejoin="round"
                          aria-hidden="true"
                        >
                          {@html meta.svgInner}
                        </svg>
                      </span>
                      <div class="ellipsis" style="text-align:left">
                        <div class="ellipsis">
                          <strong>{w.name || '(unnamed)'}</strong>
                        </div>
                        <div class="muted" style="font-size:10.5px">
                          {meta.label}{w.has_ele ? ` · ${formatEle(w.ele)}` : ''}
                          {#if itin?.status === 'on-route'}
                            · km {(itin.cumDistM / 1000).toFixed(1)} (+{formatDist(itin.legDistM)})
                          {:else if itin?.status === 'bypassed'}
                            · Bypassed
                          {/if}
                        </div>
                      </div>
                    </button>
                    <button
                      class="icon-btn small"
                      title="Edit waypoint"
                      onclick={() => startEditWpt(idx, w)}
                    >
                      ✎
                    </button>
                    <button class="icon-btn small danger" onclick={() => onDeleteWaypoint(w)}>
                      ✕
                    </button>
                  </div>
                {/if}
              {/each}
            </div>
          {/if}

          <hr class="sep" />

          <!-- Category POI discovery & 1-click import -->
          <div class="sec-label">Browse & Import POIs by Category</div>
          <div class="cat-grid">
            {#each WAYPOINT_CATEGORIES as c}
              {@const cm = iconMeta(c.icon, c.id)}
              <button
                class="cat-pill small"
                class:active={selectedPOICategories.includes(c.id)}
                onclick={() => onTogglePOICategory(c.id)}
              >
                <span class="dot" style="background:{cm.color}">
                  <svg
                    width="11"
                    height="11"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2.1"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    aria-hidden="true"
                  >
                    {@html cm.svgInner}
                  </svg>
                </span>
                <span>{c.label}</span>
              </button>
            {/each}
          </div>

          {#if poiNotice}
            <div class="notice small">{poiNotice}</div>
          {/if}

          {#if selectedPOICategories.length > 0}
            <div class="small muted">
              Showing {discoveredPOIs.length} in current map view (click on map or list to import):
            </div>
            <div class="wpt-list">
              {#each discoveredPOIs.slice(0, 60) as p}
                {@const meta = iconMeta(p.icon, p.category)}
                <div class="wpt-row">
                  <button class="wpt-focus" onclick={() => onFocusCoord(p.lon, p.lat)}>
                    <span class="dot" style="background:{meta.color}">
                      <svg
                        width="12"
                        height="12"
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="2.1"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                        aria-hidden="true"
                      >
                        {@html meta.svgInner}
                      </svg>
                    </span>
                    <div class="ellipsis" style="text-align:left">
                      <div class="ellipsis">{p.name}</div>
                      <div class="muted" style="font-size:10.5px">
                        {p.source === 'osm' ? 'OSM' : 'Saved'} · {p.poi_type || meta.label}
                        {p.has_ele && p.ele ? ` · ${formatEle(p.ele)}` : ''}
                      </div>
                    </div>
                  </button>
                  <button
                    class="small primary"
                    disabled={!hasWaypointTarget}
                    onclick={() => onImportPOI(p)}
                    title="Import this waypoint into active trip/track"
                  >
                    + Import
                  </button>
                </div>
              {/each}
            </div>
          {/if}
        </div>

      <!-- TAB 4: MANUAL RECURSIVE IMPORTERS -->
      {:else if tab === 'import'}
        <div class="stack">
          <div
            class="dropzone"
            class:dragover={dragOver}
            role="region"
            aria-label="Upload files"
            ondragover={(e) => {
              e.preventDefault();
              dragOver = true;
            }}
            ondragleave={() => (dragOver = false)}
            ondrop={handleDrop}
          >
            <div style="font-size:20px">📥</div>
            <strong>Drop GPX, Garmin FIT/TCX, Strava ZIP, or Google Timeline JSON</strong>
            <label class="file-btn">
              Choose Files
              <input
                type="file"
                multiple
                accept=".gpx,.fit,.tcx,.gz,.zip,.json"
                onchange={(e) => {
                  if (e.currentTarget.files?.length) onUploadFiles(e.currentTarget.files);
                  e.currentTarget.value = '';
                }}
              />
            </label>
          </div>

          <div class="card">
            <div class="sec-label">Recursive Local Folder Import</div>
            <div class="muted small">
              Recursively imports `.gpx`, `.fit`, `.tcx`, `.zip`, and Timeline `.json` from a local
              folder, auto-converting FIT/TCX to GPX under country folders and deduplicating.
            </div>
            <input type="text" placeholder="/path/to/folder" bind:value={folderPath} />
            <button
              class="primary"
              disabled={importBusy}
              onclick={() => onScanFolder(folderPath)}
            >
              {importBusy ? 'Importing…' : 'Scan Folder Recursively'}
            </button>
          </div>

          <div class="card">
            <div class="sec-label">Archive Maintenance</div>
            <div class="two-col">
              <button disabled={importBusy} onclick={onRescanArchive}>↻ Re-scan GPX Dir</button>
              <button class="danger" disabled={importBusy} onclick={onClearTimeline}>
                Clear Timeline
              </button>
            </div>
          </div>

          {#if importReport}
            <div class="card report-card">
              <strong>Last Import Report</strong>
              <div class="report-grid small">
                <span>Tracks imported: <strong>{importReport.imported_tracks}</strong></span>
                <span>Replaced (richer): <strong>{importReport.replaced_tracks}</strong></span>
                <span>Duplicates skipped: <strong>{importReport.duplicates}</strong></span>
                <span>Timeline segs: <strong>{importReport.timeline_segments.toLocaleString()}</strong></span>
                <span>Teleports dropped: <strong>{importReport.teleports_dropped.toLocaleString()}</strong></span>
              </div>
              {#if importReport.countries && Object.keys(importReport.countries).length > 0}
                <div class="btn-wrap">
                  {#each Object.entries(importReport.countries) as [c, cnt]}
                    <span class="chip">{c}: {cnt}</span>
                  {/each}
                </div>
              {/if}
              {#if importReport.warnings?.length}
                <details class="small">
                  <summary style="color:#fde047;cursor:pointer">
                    {importReport.warnings.length} warning(s)
                  </summary>
                  <ul class="warn-list">
                    {#each importReport.warnings.slice(0, 30) as w}
                      <li>{w}</li>
                    {/each}
                  </ul>
                </details>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
    </div>
  </aside>
{/if}

<style>
  .open-pill {
    position: absolute;
    top: 12px;
    left: 12px;
    z-index: 25;
    background: var(--panel);
    box-shadow: var(--shadow);
    padding: 8px 12px;
    font-weight: 700;
  }

  .sidebar {
    position: absolute;
    top: 12px;
    left: 12px;
    bottom: 12px;
    width: 336px;
    max-width: calc(100vw - 24px);
    z-index: 24;
    background: var(--panel);
    backdrop-filter: blur(10px);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .sb-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 12px;
    border-bottom: 1px solid var(--border);
  }

  .brand {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .logo {
    font-size: 19px;
  }

  .brand-title {
    font-weight: 800;
    font-size: 14.5px;
    letter-spacing: -0.01em;
  }

  .tabs {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 4px;
    padding: 8px 10px;
    border-bottom: 1px solid var(--border);
  }

  .tabs button {
    padding: 6px 4px;
    font-size: 12px;
    font-weight: 600;
  }

  .sb-body {
    flex: 1;
    overflow-y: auto;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .stack {
    display: flex;
    flex-direction: column;
    gap: 9px;
  }

  .filter-box {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .filter-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 5px;
  }

  .card {
    background: rgba(30, 41, 59, 0.55);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 9px;
    display: flex;
    flex-direction: column;
    gap: 7px;
  }

  .active-card {
    border-color: rgba(56, 189, 248, 0.5);
    background: rgba(2, 132, 199, 0.14);
  }

  .focused-track-card {
    border-color: rgba(148, 163, 184, 0.35);
    background: rgba(15, 23, 42, 0.72);
  }

  .proj-track-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 155px;
    overflow-y: auto;
    padding: 4px;
    border-radius: 7px;
    background: rgba(15, 23, 42, 0.52);
    border: 1px solid var(--border);
  }

  .rename-row {
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .rename-input {
    font-weight: 600;
    padding: 4px 7px !important;
  }

  .sec-label {
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
    font-weight: 600;
  }

  .tree {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .country-group {
    border: 1px solid var(--border);
    border-radius: 8px;
    overflow: hidden;
    background: rgba(15, 23, 42, 0.45);
  }

  .country-head {
    width: 100%;
    border: none;
    border-radius: 0;
    justify-content: space-between;
    padding: 7px 9px;
    background: rgba(30, 41, 59, 0.7);
  }

  .country-items {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 4px;
  }

  .trip-item {
    border: 1px solid transparent;
    border-radius: 7px;
    padding: 4px;
    background: rgba(30, 41, 59, 0.35);
  }

  .trip-item.selected,
  .track-row.selected,
  .day-row.selected {
    border-color: var(--accent);
    background: rgba(56, 189, 248, 0.16);
  }

  .item-main {
    flex: 1;
    min-width: 0;
    border: none;
    background: transparent;
    flex-direction: column;
    align-items: flex-start;
    padding: 3px 5px;
    gap: 2px;
  }

  .item-main:hover {
    background: rgba(148, 163, 184, 0.1);
  }

  .day-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 4px 0 2px 12px;
  }

  .day-row {
    width: 100%;
    justify-content: flex-start;
    border: 1px solid transparent;
    background: transparent;
    padding: 4px 6px;
    gap: 6px;
    font-size: 12px;
  }

  .track-row {
    width: 100%;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
    padding: 6px 8px;
    border: 1px solid transparent;
    background: transparent;
  }

  .swatch {
    width: 9px;
    height: 9px;
    border-radius: 999px;
    flex-shrink: 0;
  }

  .row-between {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .row-inline {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }

  .ellipsis {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .two-col {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 6px;
  }

  .four-col {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 4px;
  }

  .btn-wrap {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .btn-link {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    padding: 5px 8px;
    border-radius: 7px;
    border: 1px solid var(--border);
    background: var(--panel-2);
    color: var(--text);
    text-decoration: none;
  }

  .btn-link:hover {
    background: #29384e;
  }

  .stats-card {
    display: grid;
    grid-template-columns: repeat(4, 1fr);
    gap: 6px;
    background: #0b1222;
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 8px;
    text-align: center;
  }

  .hint {
    color: var(--muted);
    background: rgba(56, 189, 248, 0.08);
    border: 1px solid rgba(56, 189, 248, 0.2);
    border-radius: 7px;
    padding: 7px 8px;
    line-height: 1.4;
  }

  .copy-banner {
    color: #fef08a;
    background: rgba(250, 204, 21, 0.12);
    border: 1px solid rgba(250, 204, 21, 0.4);
    border-radius: 7px;
    padding: 7px 8px;
    line-height: 1.4;
  }

  .sep {
    border: none;
    border-top: 1px solid var(--border);
    margin: 2px 0;
  }

  .cat-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 4px;
  }

  .cat-pill {
    justify-content: flex-start;
    padding: 5px 6px;
  }

  .dot {
    width: 22px;
    height: 22px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    font-size: 10px;
    flex-shrink: 0;
  }

  .wpt-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
    max-height: 280px;
    overflow-y: auto;
  }

  .snap-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    font-size: 11px;
    color: #86efac;
    background: rgba(22, 163, 74, 0.14);
    border: 1px solid rgba(74, 222, 128, 0.35);
    border-radius: 6px;
    padding: 3px 7px;
  }

  .wpt-row {
    display: flex;
    align-items: center;
    gap: 5px;
    background: rgba(15, 23, 42, 0.5);
    border: 1px solid var(--border);
    border-radius: 7px;
    padding: 4px 6px;
  }

  .wpt-edit-card {
    display: flex;
    flex-direction: column;
    gap: 5px;
    background: rgba(2, 132, 199, 0.14);
    border: 1px solid rgba(56, 189, 248, 0.5);
    border-radius: 7px;
    padding: 7px;
  }

  .wpt-focus {
    flex: 1;
    min-width: 0;
    justify-content: flex-start;
    border: none;
    background: transparent;
    padding: 2px;
    gap: 7px;
  }

  .dropzone {
    border: 2px dashed rgba(148, 163, 184, 0.35);
    border-radius: 10px;
    padding: 16px 12px;
    text-align: center;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 8px;
    background: rgba(15, 23, 42, 0.45);
  }

  .dropzone.dragover {
    border-color: var(--accent);
    background: rgba(56, 189, 248, 0.14);
  }

  .file-btn {
    background: var(--accent-strong);
    color: #fff;
    padding: 6px 12px;
    border-radius: 7px;
    cursor: pointer;
    font-weight: 600;
  }

  .file-btn input {
    display: none;
  }

  .report-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 3px;
  }

  .warn-list {
    margin: 5px 0 0;
    padding-left: 16px;
    color: #fca5a5;
  }

  .empty-box {
    text-align: center;
    padding: 20px 10px;
    line-height: 1.5;
  }

  .notice {
    color: #fde047;
    background: rgba(250, 204, 21, 0.1);
    border: 1px solid rgba(250, 204, 21, 0.25);
    border-radius: 6px;
    padding: 5px 7px;
  }

  .view-bar {
    padding-top: 2px;
  }

  .link-btn {
    background: transparent;
    border: none;
    color: var(--accent);
    padding: 2px 4px;
  }

  .role-badge {
    font-size: 9.5px;
    font-weight: 700;
    padding: 0 5px;
    border-radius: 999px;
    border: 1px solid;
    flex-shrink: 0;
  }

  .proj-stats-grid {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 5px;
    background: rgba(11, 18, 34, 0.78);
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 6px 5px;
    text-align: center;
  }

  .proj-stat {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 1px;
  }

  .delta-mini {
    font-size: 10px;
    font-weight: 700;
    color: #cbd5e1;
  }

  .delta-mini.shorter {
    color: #4ade80;
  }

  .delta-mini.longer {
    color: #fb923c;
  }

  .proj-main-row {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 4px 6px;
    border-radius: 7px;
    background: rgba(15, 23, 42, 0.55);
    border: 1px solid rgba(59, 130, 246, 0.25);
    font-size: 12px;
  }

  .proj-main-row.editing {
    border-color: var(--accent);
    background: rgba(56, 189, 248, 0.14);
  }

  .proj-subhead {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-top: 2px;
  }

  .variant-list {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .variant-row {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 3px 4px 3px 4px;
    border-radius: 8px;
    background: rgba(15, 23, 42, 0.52);
    border: 1px solid var(--border);
    transition: border-color 0.12s ease, background 0.12s ease;
  }

  .variant-row.hovered {
    border-color: var(--var-color, #22c55e);
    background: rgba(30, 41, 59, 0.88);
  }

  .variant-row.checked {
    border-color: var(--var-color, #22c55e);
    background: rgba(15, 23, 42, 0.85);
    box-shadow: inset 3px 0 0 var(--var-color, #22c55e);
  }

  .variant-row.editing {
    outline: 1px solid var(--accent);
  }

  .variant-toggle-btn {
    flex: 1;
    min-width: 0;
    border: none;
    background: transparent;
    padding: 2px 3px;
    justify-content: flex-start;
    align-items: center;
    gap: 7px;
    text-align: left;
  }

  .variant-toggle-btn:hover {
    background: transparent;
  }

  .var-check {
    width: 17px;
    height: 17px;
    border-radius: 5px;
    border: 1.8px solid var(--var-color, #22c55e);
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 11px;
    font-weight: 800;
    color: #0f172a;
    flex-shrink: 0;
    background: rgba(15, 23, 42, 0.7);
  }

  .var-check.checked {
    background: var(--var-color, #22c55e);
    color: #0f172a;
  }

  .var-check.detached {
    border-style: dashed;
    color: var(--muted);
  }

  .var-body {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .var-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .var-name {
    font-size: 12px;
    font-weight: 600;
  }

  .var-delta {
    font-size: 11px;
    font-weight: 700;
    flex-shrink: 0;
    color: #cbd5e1;
  }

  .var-delta.shorter {
    color: #4ade80;
  }

  .var-delta.longer {
    color: #fb923c;
  }

  .var-meta {
    display: flex;
    align-items: center;
    gap: 4px;
    font-size: 10.5px;
    flex-wrap: wrap;
  }

  button.tiny {
    padding: 3px 5px;
    font-size: 11px;
    flex-shrink: 0;
  }

  .itinerary-box {
    border-top: 1px solid var(--border);
    padding-top: 5px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  .itinerary-head {
    width: 100%;
    border: none;
    background: transparent;
    padding: 2px 3px;
    justify-content: space-between;
    font-size: 11.5px;
  }

  .itinerary-head:hover {
    background: rgba(148, 163, 184, 0.08);
  }

  .muted-chip {
    font-size: 10px;
    color: var(--muted);
  }

  .itinerary-list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 155px;
    overflow-y: auto;
  }

  .itin-row {
    width: 100%;
    border: none;
    background: rgba(15, 23, 42, 0.42);
    padding: 3px 6px;
    justify-content: flex-start;
    gap: 6px;
    font-size: 11.5px;
  }

  .itin-row:hover {
    background: rgba(56, 189, 248, 0.14);
  }

  .itin-row.bypassed {
    opacity: 0.48;
  }

  .itin-row.bypassed .itin-name {
    text-decoration: line-through;
  }

  .itin-dot {
    width: 17px;
    height: 17px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    flex-shrink: 0;
  }

  .itin-name {
    flex: 1;
    text-align: left;
  }

  .itin-km {
    font-size: 10.5px;
    font-weight: 600;
    flex-shrink: 0;
    white-space: nowrap;
  }

  .bypass-tag {
    font-size: 9.5px;
    padding: 0 5px;
    border-radius: 999px;
    border: 1px solid rgba(148, 163, 184, 0.35);
    color: var(--muted);
    flex-shrink: 0;
  }

  .wpt-row.bypassed-wpt {
    opacity: 0.55;
  }

  .share-box {
    display: flex;
    flex-direction: column;
    gap: 6px;
    background: rgba(15, 23, 42, 0.5);
    border: 1px solid var(--border);
    border-radius: 7px;
    padding: 7px 8px;
  }

  .check-inline {
    display: flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    color: var(--text);
  }

  @media (max-width: 900px) {
    .sidebar {
      top: auto;
      left: 8px;
      right: 8px;
      bottom: 8px;
      width: auto;
      height: 54vh;
      max-height: 70vh;
    }
  }
</style>
