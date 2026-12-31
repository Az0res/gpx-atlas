<script lang="ts">
  import { mount, onDestroy, onMount, unmount } from 'svelte';
  import maplibregl from 'maplibre-gl';
  import { registerSlopeProtocol } from '../slopeProtocol';
  import WaypointEditorPopup from './WaypointEditorPopup.svelte';
  import {
    ACTIVITY_COLORS,
    DAY_PALETTE,
    formatDist,
    formatEle,
    formatSignedDist,
    formatSignedEle,
    gradeColorForPct,
    haversineM,
    roleColor,
    TRACK_ROLES,
    type BaseMapId,
    type DetailPoint,
    type GeocodeResult,
    type OverlayState,
    type POI,
    type RouteNode,
    type RouteSegmentData,
    type Waypoint,
    type WaypointCategory,
    type WaypointIconId,
  } from '../types';
  import {
    getVariantHoverPreview,
    type ComposedProjectRoute,
  } from '../routeComposer';
  import { renderWaypointIconSvg, resolveWaypointIcon } from '../waypointIcons';

  interface Props {
    overlays: OverlayState;
    allTracksGeoJSON: GeoJSON.FeatureCollection;
    activePoints: DetailPoint[];
    activeWaypoints: Waypoint[];
    activeTripDays?: {
      id: number;
      name: string;
      color: string;
      role?: string;
      lines: [number, number][][];
    }[];
    composedRoute?: ComposedProjectRoute | null;
    activeTrackId?: number | null;
    editingTrackId?: number | null;
    hoveredVariantId?: number | null;
    pois: POI[];
    interactionMode: 'browse' | 'plan' | 'waypoint' | 'split';
    plannerNodes: RouteNode[];
    plannerSegments: RouteSegmentData[];
    splitIndices: number[];
    hoverIndex: number | null;
    selectionRange: [number, number] | null;
    hasTargetForImport: boolean;
    targetLabel: string;
    searchPlace?: GeocodeResult | null;
    newWptIcon?: WaypointIconId;
    newWptName?: string;
    newWptDesc?: string;
    onSelectTrack: (trackId: number) => void;
    onFocusProjectTrack?: (trackId: number) => void;
    onToggleVariant?: (trackId: number) => void;
    onHoverVariant?: (trackId: number | null) => void;
    onMapClickPlan: (lat: number, lon: number) => void;
    onMovePlannerNode: (index: number, lat: number, lon: number) => void;
    onRemovePlannerNode?: (index: number) => void;
    onCreateWaypoint: (data: {
      name: string;
      desc: string;
      icon: WaypointIconId;
      category: WaypointCategory;
      lat: number;
      lon: number;
      ele?: number;
      has_ele?: boolean;
    }) => void;
    onAddSplitIndex: (pointIndex: number) => void;
    onRemoveSplitIndex: (pointIndex: number) => void;
    onImportPOI: (poi: POI) => void;
    onUpdateWaypoint: (
      wpt: Waypoint,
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
    onDeleteWaypoint: (wpt: Waypoint) => void;
    onBBoxChange: (bbox: [number, number, number, number], zoom: number) => void;
  }

  let {
    overlays,
    allTracksGeoJSON,
    activePoints,
    activeWaypoints,
    activeTripDays = [],
    composedRoute = null,
    activeTrackId = null,
    editingTrackId = null,
    hoveredVariantId = null,
    pois,
    interactionMode,
    plannerNodes,
    plannerSegments,
    splitIndices,
    hoverIndex,
    selectionRange,
    hasTargetForImport,
    targetLabel,
    searchPlace = null,
    newWptIcon = 'camp',
    newWptName = '',
    newWptDesc = '',
    onSelectTrack,
    onFocusProjectTrack,
    onToggleVariant,
    onHoverVariant,
    onMapClickPlan,
    onMovePlannerNode,
    onRemovePlannerNode,
    onCreateWaypoint,
    onAddSplitIndex,
    onRemoveSplitIndex,
    onImportPOI,
    onUpdateWaypoint,
    onDeleteWaypoint,
    onBBoxChange,
  }: Props = $props();

  let container: HTMLDivElement;
  let map: maplibregl.Map | null = null;
  let mapReady = $state(false);
  let currentZoom = $state(6);
  let activePopup: maplibregl.Popup | null = null;
  let activePopupCleanup: (() => void) | null = null;
  let pendingWptMarker: maplibregl.Marker | null = null;

  let nodeMarkers: maplibregl.Marker[] = [];
  let wptMarkers: { id: number; marker: maplibregl.Marker; el: HTMLElement; baseTitle: string }[] = [];
  let poiMarkers: maplibregl.Marker[] = [];
  let splitMarkers: maplibregl.Marker[] = [];
  let variantPillMarkers: { id: number; marker: maplibregl.Marker; el: HTMLElement }[] = [];
  let hoverMarker: maplibregl.Marker | null = null;
  let searchMarker: maplibregl.Marker | null = null;

  let bboxTimer: ReturnType<typeof setTimeout> | null = null;

  const ALL_BASE_IDS: BaseMapId[] = [
    'osm',
    'opentopo',
    'satellite',
    'norway-topo',
    'norway-raster',
    'sweden-topo',
    'finland-topo',
  ];

  const BASE_URLS: Record<BaseMapId, { tiles: string[]; attribution: string; maxzoom: number }> = {
    osm: {
      tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
      attribution: '© OpenStreetMap contributors',
      maxzoom: 19,
    },
    opentopo: {
      tiles: [
        'https://a.tile.opentopomap.org/{z}/{x}/{y}.png',
        'https://b.tile.opentopomap.org/{z}/{x}/{y}.png',
        'https://c.tile.opentopomap.org/{z}/{x}/{y}.png',
      ],
      attribution: '© OpenStreetMap, SRTM | © OpenTopoMap (CC-BY-SA)',
      maxzoom: 17,
    },
    satellite: {
      tiles: [
        'https://server.arcgisonline.com/ArcGIS/rest/services/World_Imagery/MapServer/tile/{z}/{y}/{x}',
      ],
      attribution: 'Tiles © Esri',
      maxzoom: 18,
    },
    'norway-topo': {
      tiles: ['/api/tiles/map/norway-topo/{z}/{x}/{y}'],
      attribution: '© Kartverket (CC BY 4.0)',
      maxzoom: 18,
    },
    'norway-raster': {
      tiles: ['/api/tiles/map/norway-raster/{z}/{x}/{y}'],
      attribution: '© Kartverket Turkart (CC BY 4.0)',
      maxzoom: 18,
    },
    'sweden-topo': {
      tiles: ['/api/tiles/map/sweden-topo/{z}/{x}/{y}'],
      attribution: '© Lantmäteriet (CC0)',
      maxzoom: 17,
    },
    'finland-topo': {
      tiles: ['/api/tiles/map/finland-topo/{z}/{x}/{y}'],
      attribution: '© Maanmittauslaitos (CC BY 4.0)',
      maxzoom: 16,
    },
  };

  function buildInitialStyle(): maplibregl.StyleSpecification {
    const sources: maplibregl.StyleSpecification['sources'] = {};
    const baseLayers: maplibregl.LayerSpecification[] = [];
    const overlayLayers: maplibregl.LayerSpecification[] = [];

    for (const id of ALL_BASE_IDS) {
      const cfg = BASE_URLS[id];
      sources[`base-${id}`] = {
        type: 'raster',
        tiles: cfg.tiles,
        tileSize: 256,
        maxzoom: cfg.maxzoom,
        attribution: cfg.attribution,
      };
      sources[`overlay-${id}`] = {
        type: 'raster',
        tiles: cfg.tiles,
        tileSize: 256,
        maxzoom: cfg.maxzoom,
      };
      baseLayers.push({
        id: `base-${id}`,
        type: 'raster',
        source: `base-${id}`,
        layout: { visibility: id === 'osm' ? 'visible' : 'none' },
      });
      overlayLayers.push({
        id: `overlay-${id}`,
        type: 'raster',
        source: `overlay-${id}`,
        layout: { visibility: 'none' },
        paint: { 'raster-opacity': 0.45 },
      });
    }

    return {
      version: 8,
      sources: {
        ...sources,
        'slope-dem': {
          type: 'raster',
          tiles: ['slope://{z}/{x}/{y}'],
          tileSize: 256,
          maxzoom: 14,
          attribution: 'Terrain © Mapzen / AWS Open Data',
        },
        'grade-dem': {
          type: 'raster',
          tiles: ['grade://{z}/{x}/{y}'],
          tileSize: 256,
          maxzoom: 14,
          attribution: 'Terrain © Mapzen / AWS Open Data',
        },
        'all-gpx': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
        'composed-bypassed': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
        'project-tracks': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
        'active-segments': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
        'composed-hover': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
        'selection-line': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
      },
      layers: [
        ...baseLayers,
        ...overlayLayers,
        {
          id: 'slope-dem',
          type: 'raster',
          source: 'slope-dem',
          layout: { visibility: 'none' },
          paint: { 'raster-opacity': 0.65 },
        },
        {
          id: 'grade-dem',
          type: 'raster',
          source: 'grade-dem',
          layout: { visibility: 'none' },
          paint: { 'raster-opacity': 0.62 },
        },
        {
          id: 'all-gpx-casing',
          type: 'line',
          source: 'all-gpx',
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#0f172a',
            'line-width': ['interpolate', ['linear'], ['zoom'], 5, 2.5, 13, 5.5],
            'line-opacity': 0.45,
          },
        },
        {
          id: 'all-gpx-solid',
          type: 'line',
          source: 'all-gpx',
          filter: [
            'all',
            ['!=', ['get', 'status'], 'planned'],
            ['==', ['coalesce', ['get', 'track_role'], 'main'], 'main'],
          ],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': colorExpression('activity'),
            'line-width': ['interpolate', ['linear'], ['zoom'], 5, 1.8, 13, 3.6],
            'line-opacity': 0.9,
          },
        },
        {
          id: 'all-gpx-planned',
          type: 'line',
          source: 'all-gpx',
          filter: [
            'all',
            ['==', ['get', 'status'], 'planned'],
            ['==', ['coalesce', ['get', 'track_role'], 'main'], 'main'],
          ],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': colorExpression('activity'),
            'line-width': ['interpolate', ['linear'], ['zoom'], 5, 1.8, 13, 3.6],
            'line-dasharray': [2.5, 1.6],
            'line-opacity': 0.95,
          },
        },
        {
          id: 'all-gpx-variants',
          type: 'line',
          source: 'all-gpx',
          filter: ['!=', ['coalesce', ['get', 'track_role'], 'main'], 'main'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': [
              'match',
              ['get', 'track_role'],
              'shortcut',
              '#22c55e',
              'alternative',
              '#f97316',
              'bailout',
              '#ef4444',
              '#22c55e',
            ],
            'line-width': ['interpolate', ['linear'], ['zoom'], 5, 1.8, 13, 3.4],
            'line-dasharray': [1.6, 1.6],
            'line-opacity': 0.95,
          },
        },
        {
          id: 'composed-bypassed-line',
          type: 'line',
          source: 'composed-bypassed',
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#475569',
            'line-width': 3.5,
            'line-dasharray': [2, 2.2],
            'line-opacity': 0.48,
          },
        },
        {
          id: 'project-tracks-casing',
          type: 'line',
          source: 'project-tracks',
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#0f172a',
            'line-width': 5.8,
            'line-opacity': 0.58,
          },
        },
        {
          id: 'project-tracks-solid',
          type: 'line',
          source: 'project-tracks',
          filter: ['!=', ['get', 'mode'], 'direct'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': ['coalesce', ['get', 'color'], '#2563eb'],
            'line-width': 4,
            'line-opacity': 0.88,
          },
        },
        {
          id: 'project-tracks-dashed',
          type: 'line',
          source: 'project-tracks',
          filter: ['==', ['get', 'mode'], 'direct'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': ['coalesce', ['get', 'color'], '#22c55e'],
            'line-width': 3.4,
            'line-dasharray': [1.8, 1.8],
            'line-opacity': 0.9,
          },
        },
        {
          id: 'active-segments-casing',
          type: 'line',
          source: 'active-segments',
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#ffffff',
            'line-width': 8.5,
            'line-opacity': 0.88,
          },
        },
        {
          id: 'active-segments-solid',
          type: 'line',
          source: 'active-segments',
          filter: ['!=', ['get', 'mode'], 'direct'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': ['coalesce', ['get', 'color'], '#2563eb'],
            'line-width': 4.8,
          },
        },
        {
          id: 'active-segments-direct',
          type: 'line',
          source: 'active-segments',
          filter: ['==', ['get', 'mode'], 'direct'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': ['coalesce', ['get', 'color'], '#f59e0b'],
            'line-width': 4,
            'line-dasharray': [2, 2],
          },
        },
        {
          id: 'composed-hover-replace',
          type: 'line',
          source: 'composed-hover',
          filter: ['==', ['get', 'kind'], 'replace'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#fbbf24',
            'line-width': 7.5,
            'line-dasharray': [1.4, 1.6],
            'line-opacity': 0.82,
          },
        },
        {
          id: 'composed-hover-variant-casing',
          type: 'line',
          source: 'composed-hover',
          filter: ['==', ['get', 'kind'], 'variant'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#ffffff',
            'line-width': 10,
            'line-opacity': 0.94,
          },
        },
        {
          id: 'composed-hover-variant',
          type: 'line',
          source: 'composed-hover',
          filter: ['==', ['get', 'kind'], 'variant'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': ['coalesce', ['get', 'color'], '#22c55e'],
            'line-width': 5.8,
            'line-opacity': 1,
          },
        },
        {
          id: 'selection-line',
          type: 'line',
          source: 'selection-line',
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#fde047',
            'line-width': 6.5,
            'line-opacity': 0.95,
          },
        },
      ],
    };
  }

  function colorExpression(mode: OverlayState['colorMode']): maplibregl.ExpressionSpecification {
    if (mode === 'track') {
      return ['coalesce', ['get', 'color'], '#38bdf8'];
    }
    if (mode === 'status') {
      return [
        'match',
        ['get', 'status'],
        'planned',
        '#a855f7',
        'draft',
        '#eab308',
        '#22c55e',
      ];
    }
    return [
      'match',
      ['get', 'activity_type'],
      'hiking',
      ACTIVITY_COLORS.hiking,
      'backcountry_skiing',
      ACTIVITY_COLORS.backcountry_skiing,
      'cycling',
      ACTIVITY_COLORS.cycling,
      'gravel',
      ACTIVITY_COLORS.gravel,
      'mtb',
      ACTIVITY_COLORS.mtb,
      'running',
      ACTIVITY_COLORS.running,
      'skiing',
      ACTIVITY_COLORS.skiing,
      ACTIVITY_COLORS.other,
    ];
  }

  export function fitBounds(minLon: number, minLat: number, maxLon: number, maxLat: number) {
    if (!map) return;
    if (minLon === maxLon && minLat === maxLat) {
      map.flyTo({ center: [minLon, minLat], zoom: 13, duration: 500 });
      return;
    }
    map.fitBounds(
      [
        [minLon, minLat],
        [maxLon, maxLat],
      ],
      { padding: { top: 60, bottom: 180, left: 60, right: 60 }, maxZoom: 15, duration: 500 },
    );
  }

  export function flyTo(lon: number, lat: number, zoom = 13) {
    map?.flyTo({ center: [lon, lat], zoom, duration: 450 });
  }

  function emitBBox() {
    if (!map) return;
    const b = map.getBounds();
    const z = map.getZoom();
    currentZoom = z;
    onBBoxChange([b.getWest(), b.getSouth(), b.getEast(), b.getNorth()], z);
  }

  function findClosestPointIndex(lat: number, lon: number, pts: DetailPoint[]): number {
    let bestIdx = -1;
    let bestDist = Infinity;
    for (let i = 0; i < pts.length; i++) {
      const d = haversineM(lat, lon, pts[i].lat, pts[i].lon);
      if (d < bestDist) {
        bestDist = d;
        bestIdx = i;
      }
    }
    return bestIdx;
  }

  onMount(() => {
    registerSlopeProtocol();

    map = new maplibregl.Map({
      container,
      style: buildInitialStyle(),
      center: [11.4, 47.27], // Innsbruck / Alps neutral starter
      zoom: 6,
      maxPitch: 0,
      pitchWithRotate: false,
      dragRotate: false,
      touchPitch: false,
    });
    map.touchZoomRotate.disableRotation();

    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'bottom-right');
    map.addControl(new maplibregl.ScaleControl({ maxWidth: 110, unit: 'metric' }), 'bottom-left');

    map.on('load', () => {
      mapReady = true;
      emitBBox();
    });

    map.on('moveend', () => {
      if (bboxTimer) clearTimeout(bboxTimer);
      bboxTimer = setTimeout(emitBBox, 260);
    });

    // Cursor hints on hover over GPX and open-project tracks
    for (const lid of [
      'all-gpx-solid',
      'all-gpx-planned',
      'all-gpx-variants',
      'project-tracks-solid',
      'project-tracks-dashed',
    ]) {
      map.on('mouseenter', lid, () => {
        if (map && interactionMode === 'browse') map.getCanvas().style.cursor = 'pointer';
      });
      map.on('mouseleave', lid, () => {
        if (map) {
          map.getCanvas().style.cursor =
            interactionMode === 'plan' || interactionMode === 'waypoint' || interactionMode === 'split'
              ? 'crosshair'
              : '';
        }
      });
    }

    map.on('click', (e) => {
      if (!map) return;

      if (interactionMode === 'plan') {
        onMapClickPlan(e.lngLat.lat, e.lngLat.lng);
        return;
      }

      if (interactionMode === 'waypoint') {
        openCreateWaypointPopup(e.lngLat.lat, e.lngLat.lng);
        return;
      }

      if (interactionMode === 'split' && activePoints.length > 2) {
        const idx = findClosestPointIndex(e.lngLat.lat, e.lngLat.lng, activePoints);
        if (idx > 0 && idx < activePoints.length - 1) {
          onAddSplitIndex(idx);
        }
        return;
      }

      // Browse mode: in composed Project view, clicking an active or inactive variant line toggles it directly
      if (composedRoute && onToggleVariant) {
        const varFeats = map.queryRenderedFeatures(e.point, {
          layers: ['project-tracks-dashed', 'active-segments-solid'],
        });
        const clickedVar = varFeats.find((f) => {
          const p = f.properties as Record<string, unknown> | undefined;
          const id = Number(p?.id);
          const role = String(p?.role || 'main');
          return Number.isFinite(id) && id > 0 && role !== 'main';
        });
        if (clickedVar) {
          const vid = Number((clickedVar.properties as Record<string, unknown>).id);
          closeActivePopup();
          onToggleVariant(vid);
          return;
        }
      }

      // Check if user clicked a sibling track inside the currently open Project -> focus it directly
      const projFeats = map.queryRenderedFeatures(e.point, {
        layers: ['project-tracks-solid', 'project-tracks-dashed'],
      });
      if (projFeats.length > 0 && onFocusProjectTrack) {
        const sibling = projFeats.find((f) => {
          const id = Number((f.properties as Record<string, unknown>)?.id);
          return Number.isFinite(id) && id > 0 && id !== activeTrackId;
        });
        if (sibling) {
          const pid = Number((sibling.properties as Record<string, unknown>).id);
          closeActivePopup();
          onFocusProjectTrack(pid);
          return;
        }
      }

      // Otherwise check if user clicked an archived/planned GPX line
      const feats = map.queryRenderedFeatures(e.point, {
        layers: ['all-gpx-solid', 'all-gpx-planned', 'all-gpx-variants'],
      });
      if (feats.length > 0) {
        const props = feats[0].properties as Record<string, unknown>;
        const id = Number(props.id);
        if (Number.isFinite(id) && id > 0) {
          showTrackPopup(e.lngLat, props);
        }
      }
    });
  });

  function closeActivePopup() {
    const cleanup = activePopupCleanup;
    activePopupCleanup = null;
    if (cleanup) cleanup();
    activePopup?.remove();
    activePopup = null;
    pendingWptMarker?.remove();
    pendingWptMarker = null;
  }

  function showTrackPopup(lngLat: maplibregl.LngLat, props: Record<string, unknown>) {
    if (!map) return;
    closeActivePopup();

    const id = Number(props.id);
    const role = String(props.track_role || 'main');
    const rCol = roleColor(role);
    const roleBadge =
      role !== 'main'
        ? ` <span class="chip" style="border-color:${rCol};color:${rCol}">${escapeHtml(role)}</span>`
        : '';
    const wrap = document.createElement('div');
    wrap.innerHTML = `
      <div style="font-weight:700;margin-bottom:3px">${escapeHtml(String(props.name || 'Track'))}${roleBadge}</div>
      <div style="font-size:11.5px;color:#94a3b8;margin-bottom:6px">
        ${escapeHtml(String(props.country || ''))} · ${escapeHtml(String(props.activity_type || '').replace('_', ' '))} · ${escapeHtml(String(props.source || ''))}
      </div>
      <div style="font-size:12px;margin-bottom:8px">
        <strong>${formatDist(Number(props.distance_m || 0))}</strong>
        &nbsp;·&nbsp; +${formatEle(Number(props.ascent_m || 0))} / -${formatEle(Number(props.descent_m || 0))}
      </div>
    `;
    const btn = document.createElement('button');
    btn.className = 'primary';
    btn.style.width = '100%';
    btn.textContent = 'Open Track & Elevation';
    btn.onclick = () => {
      activePopup?.remove();
      onSelectTrack(id);
    };
    wrap.appendChild(btn);

    activePopup = new maplibregl.Popup({ closeButton: true, maxWidth: '250px' })
      .setLngLat(lngLat)
      .setDOMContent(wrap)
      .addTo(map);
  }

  function escapeHtml(s: string): string {
    return s
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;');
  }

  // Update cursor when interactionMode changes; dismiss pending create popup if leaving waypoint mode
  $effect(() => {
    if (!map || !mapReady) return;
    map.getCanvas().style.cursor =
      interactionMode === 'plan' || interactionMode === 'waypoint' || interactionMode === 'split'
        ? 'crosshair'
        : '';
    if (interactionMode !== 'waypoint' && pendingWptMarker) {
      closeActivePopup();
    }
  });

  // Sync base maps, stacked overlays, terrain slope/inclination shading, GPX visibility/colors
  $effect(() => {
    if (!map || !mapReady) return;
    for (const b of ALL_BASE_IDS) {
      map.setLayoutProperty(`base-${b}`, 'visibility', overlays.baseMap === b ? 'visible' : 'none');
      const showSec = overlays.secondaryBase === b && overlays.baseMap !== b;
      map.setLayoutProperty(`overlay-${b}`, 'visibility', showSec ? 'visible' : 'none');
      if (showSec) {
        map.setPaintProperty(`overlay-${b}`, 'raster-opacity', overlays.secondaryBaseOpacity);
      }
    }

    map.setLayoutProperty('slope-dem', 'visibility', overlays.slopeEnabled ? 'visible' : 'none');
    map.setPaintProperty('slope-dem', 'raster-opacity', overlays.slopeOpacity);

    map.setLayoutProperty('grade-dem', 'visibility', overlays.gradeEnabled ? 'visible' : 'none');
    map.setPaintProperty('grade-dem', 'raster-opacity', overlays.gradeOpacity);

    map.setPaintProperty(
      'active-segments-casing',
      'line-color',
      overlays.routeGradeEnabled ? '#0f172a' : '#ffffff',
    );

    const gpxVis = overlays.showAllGpx ? 'visible' : 'none';
    for (const lid of ['all-gpx-casing', 'all-gpx-solid', 'all-gpx-planned', 'all-gpx-variants']) {
      map.setLayoutProperty(lid, 'visibility', gpxVis);
    }
    const expr = colorExpression(overlays.colorMode);
    map.setPaintProperty('all-gpx-solid', 'line-color', expr);
    map.setPaintProperty('all-gpx-planned', 'line-color', expr);
    map.setPaintProperty('all-gpx-solid', 'line-opacity', overlays.allGpxOpacity);
    map.setPaintProperty('all-gpx-planned', 'line-opacity', overlays.allGpxOpacity);
    map.setPaintProperty('all-gpx-variants', 'line-opacity', overlays.allGpxOpacity);
    map.setPaintProperty('all-gpx-casing', 'line-opacity', overlays.allGpxOpacity * 0.45);
  });

  // Sync All GPX GeoJSON (exclude tracks belonging to the active composed project so bypassed main segments dim cleanly)
  $effect(() => {
    if (!map || !mapReady) return;
    const src = map.getSource('all-gpx') as maplibregl.GeoJSONSource | undefined;
    if (!src) return;
    if (composedRoute && interactionMode !== 'plan' && activeTripDays.length > 0) {
      const hiddenIds = new Set(activeTripDays.map((d) => d.id));
      src.setData({
        type: 'FeatureCollection',
        features: allTracksGeoJSON.features.filter((f) => !hiddenIds.has(Number(f.id))),
      });
    } else {
      src.setData(allTracksGeoJSON);
    }
  });

  // Split a slice of DetailPoint[] into disjoint coordinate arrays at seg_idx boundaries
  function groupBySegment(pts: DetailPoint[]): { segIdx: number; coords: [number, number][] }[] {
    const groups: { segIdx: number; coords: [number, number][] }[] = [];
    for (const p of pts) {
      const s = p.seg_idx ?? 0;
      const last = groups[groups.length - 1];
      if (!last || last.segIdx !== s) {
        groups.push({ segIdx: s, coords: [[p.lon, p.lat]] });
      } else {
        last.coords.push([p.lon, p.lat]);
      }
    }
    return groups.filter((g) => g.coords.length >= 2);
  }

  // Sync bypassed main spans + inactive project variants (or fallback project tracks when planning)
  $effect(() => {
    if (!map || !mapReady) return;
    const bypassedSrc = map.getSource('composed-bypassed') as maplibregl.GeoJSONSource | undefined;
    const projSrc = map.getSource('project-tracks') as maplibregl.GeoJSONSource | undefined;

    if (composedRoute && interactionMode !== 'plan') {
      const bypassedFeats: GeoJSON.Feature[] = composedRoute.bypassedSpans
        .filter((b) => b.coords.length >= 2)
        .map((b) => ({
          type: 'Feature',
          properties: { variantTrackId: b.variantTrackId },
          geometry: { type: 'LineString', coordinates: b.coords },
        }));
      bypassedSrc?.setData({ type: 'FeatureCollection', features: bypassedFeats });

      const inactiveFeats: GeoJSON.Feature[] = composedRoute.inactiveVariants
        .filter((iv) => iv.coords.length >= 2)
        .map((iv) => ({
          type: 'Feature',
          properties: {
            id: iv.analysis.track.id,
            name: iv.analysis.track.name,
            role: iv.analysis.role,
            mode: 'direct',
            color: iv.analysis.color,
          },
          geometry: { type: 'LineString', coordinates: iv.coords },
        }));
      projSrc?.setData({ type: 'FeatureCollection', features: inactiveFeats });
      return;
    }

    bypassedSrc?.setData({ type: 'FeatureCollection', features: [] });
    const features: GeoJSON.Feature[] = [];
    for (const day of activeTripDays) {
      for (const coords of day.lines) {
        if (coords.length < 2) continue;
        features.push({
          type: 'Feature',
          properties: {
            id: day.id,
            name: day.name,
            role: day.role || 'main',
            mode: day.role && day.role !== 'main' ? 'direct' : 'follow',
            color: roleColor(day.role, day.color),
          },
          geometry: {
            type: 'LineString',
            coordinates: coords,
          },
        });
      }
    }
    projSrc?.setData({ type: 'FeatureCollection', features });
  });

  // Sync hover preview (variant highlight + main segment that would be replaced)
  $effect(() => {
    if (!map || !mapReady) return;
    const src = map.getSource('composed-hover') as maplibregl.GeoJSONSource | undefined;
    if (!src) return;
    const features: GeoJSON.Feature[] = [];

    if (composedRoute && interactionMode !== 'plan') {
      const preview = getVariantHoverPreview(composedRoute, hoveredVariantId);
      if (preview) {
        if (preview.replacedMainCoords.length >= 2) {
          features.push({
            type: 'Feature',
            properties: { kind: 'replace' },
            geometry: { type: 'LineString', coordinates: preview.replacedMainCoords },
          });
        }
        if (preview.variantCoords.length >= 2) {
          features.push({
            type: 'Feature',
            properties: { kind: 'variant', color: preview.color },
            geometry: { type: 'LineString', coordinates: preview.variantCoords },
          });
        }
      } else if (editingTrackId) {
        const ed = activeTripDays.find((d) => d.id === editingTrackId);
        if (ed) {
          for (const coords of ed.lines) {
            if (coords.length < 2) continue;
            features.push({
              type: 'Feature',
              properties: { kind: 'variant', color: roleColor(ed.role, ed.color) },
              geometry: { type: 'LineString', coordinates: coords },
            });
          }
        }
      }
    }
    src.setData({ type: 'FeatureCollection', features });
  });

  // Sync focused route / composed active route / planner / split preview segments
  $effect(() => {
    if (!map || !mapReady) return;
    const features: GeoJSON.Feature[] = [];

    if (interactionMode === 'plan' && plannerSegments.length > 0) {
      // Show each planned segment with Follow Path (solid) vs Direct Line (dashed)
      for (const seg of plannerSegments) {
        if (seg.points.length < 2) continue;
        features.push({
          type: 'Feature',
          properties: {
            mode: seg.mode,
            color: seg.mode === 'direct' ? '#f59e0b' : '#38bdf8',
          },
          geometry: {
            type: 'LineString',
            coordinates: seg.points.map((p) => [p.lon, p.lat]),
          },
        });
      }
    } else if (splitIndices.length > 0 && activePoints.length >= 2) {
      const sorted = [...splitIndices]
        .filter((i) => i > 0 && i < activePoints.length - 1)
        .sort((a, b) => a - b);
      let start = 0;
      let dayIdx = 0;
      for (const end of [...sorted, activePoints.length - 1]) {
        const slice = activePoints.slice(start, end + 1);
        const color = DAY_PALETTE[dayIdx % DAY_PALETTE.length];
        for (const g of groupBySegment(slice)) {
          features.push({
            type: 'Feature',
            properties: { mode: 'follow', color, role: 'main' },
            geometry: { type: 'LineString', coordinates: g.coords },
          });
        }
        start = end;
        dayIdx++;
      }
    } else if (overlays.routeGradeEnabled && activePoints.length >= 2) {
      // Group consecutive active route points into inclination % color buckets (flat blue -> extreme purple)
      let curColor = gradeColorForPct(activePoints[1].grade_pct);
      let curSeg = activePoints[0].seg_idx ?? 0;
      let curCoords: [number, number][] = [[activePoints[0].lon, activePoints[0].lat]];
      for (let i = 1; i < activePoints.length; i++) {
        const p = activePoints[i];
        const seg = p.seg_idx ?? 0;
        const col = gradeColorForPct(p.grade_pct);
        if (seg !== curSeg) {
          if (curCoords.length >= 2) {
            features.push({
              type: 'Feature',
              properties: { mode: 'follow', color: curColor, role: 'main' },
              geometry: { type: 'LineString', coordinates: curCoords },
            });
          }
          curSeg = seg;
          curColor = col;
          curCoords = [[p.lon, p.lat]];
          continue;
        }
        if (col !== curColor && curCoords.length >= 2) {
          features.push({
            type: 'Feature',
            properties: { mode: 'follow', color: curColor, role: 'main' },
            geometry: { type: 'LineString', coordinates: curCoords },
          });
          const prev = activePoints[i - 1];
          curColor = col;
          curCoords = [
            [prev.lon, prev.lat],
            [p.lon, p.lat],
          ];
        } else {
          curColor = col;
          curCoords.push([p.lon, p.lat]);
        }
      }
      if (curCoords.length >= 2) {
        features.push({
          type: 'Feature',
          properties: { mode: 'follow', color: curColor, role: 'main' },
          geometry: { type: 'LineString', coordinates: curCoords },
        });
      }
    } else if (composedRoute && composedRoute.activeSpans.length > 0) {
      // Render composed active route with role-colored spans (blue main, green shortcut, orange alternative, red bailout)
      for (const sp of composedRoute.activeSpans) {
        if (sp.coords.length < 2) continue;
        features.push({
          type: 'Feature',
          properties: {
            id: sp.trackId,
            name: sp.name,
            role: sp.role,
            mode: 'follow',
            color: sp.color,
          },
          geometry: { type: 'LineString', coordinates: sp.coords },
        });
      }
    } else if (activePoints.length >= 2) {
      const focusedMeta = activeTrackId
        ? activeTripDays.find((d) => d.id === activeTrackId)
        : undefined;
      const focusedMode =
        focusedMeta?.role && focusedMeta.role !== 'main' ? 'direct' : 'follow';
      const focusedColor = roleColor(focusedMeta?.role, focusedMeta?.color || '#2563eb');
      const groups = groupBySegment(activePoints);
      const multiSeg = groups.length > 1;
      groups.forEach((g, idx) => {
        features.push({
          type: 'Feature',
          properties: {
            mode: focusedMode,
            role: focusedMeta?.role || 'main',
            color: multiSeg ? DAY_PALETTE[idx % DAY_PALETTE.length] : focusedColor,
          },
          geometry: { type: 'LineString', coordinates: g.coords },
        });
      });
    }

    const src = map.getSource('active-segments') as maplibregl.GeoJSONSource | undefined;
    src?.setData({ type: 'FeatureCollection', features });
  });

  // Sync clickable on-map variant toggle pills
  $effect(() => {
    if (!map || !mapReady) return;
    for (const item of variantPillMarkers) item.marker.remove();
    variantPillMarkers = [];

    if (!composedRoute || interactionMode !== 'browse') return;

    const activeIds = new Set(composedRoute.activeVariantIds);
    for (const v of composedRoute.variants) {
      if (!v.midpoint) continue;
      const isActive = activeIds.has(v.track.id);
      const roleShort = TRACK_ROLES.find((r) => r.id === v.role)?.short ?? v.role;
      const el = document.createElement('button');
      el.type = 'button';
      el.className = 'variant-pill';
      if (isActive) el.classList.add('active');
      if (v.mode === 'detached') el.classList.add('detached');
      el.style.setProperty('--pill-color', v.color);

      const metricText =
        v.mode === 'detached' ? formatDist(v.variantDistM) : formatSignedDist(v.deltaDistM);
      const glyph = v.mode === 'detached' ? '•' : isActive ? '✓' : '+';
      el.innerHTML = `<span class="vp-glyph">${glyph}</span><span class="vp-role">${escapeHtml(roleShort)}</span><span class="vp-delta">${escapeHtml(metricText)}</span>`;
      el.title =
        v.mode === 'detached'
          ? `${v.track.name} (${formatDist(v.variantDistM)}) — detached from main · click to edit`
          : `${v.track.name} (${formatDist(v.variantDistM)}) · Net ${formatSignedDist(v.deltaDistM)}, ${formatSignedEle(v.deltaAscentM)} — click to ${isActive ? 'remove' : 'take'}`;

      el.onclick = (ev) => {
        ev.stopPropagation();
        if (v.mode !== 'detached' && onToggleVariant) {
          onToggleVariant(v.track.id);
        } else {
          onFocusProjectTrack?.(v.track.id);
        }
      };
      el.onmouseenter = () => onHoverVariant?.(v.track.id);
      el.onmouseleave = () => onHoverVariant?.(null);

      const marker = new maplibregl.Marker({ element: el })
        .setLngLat(v.midpoint)
        .addTo(map!);
      variantPillMarkers.push({ id: v.track.id, marker, el });
    }
  });

  // Update hovered pill class without rebuilding markers
  $effect(() => {
    const hid = hoveredVariantId;
    for (const item of variantPillMarkers) {
      item.el.classList.toggle('hovered', item.id === hid);
    }
  });

  // Sync elevation selection range highlight
  $effect(() => {
    if (!map || !mapReady) return;
    const src = map.getSource('selection-line') as maplibregl.GeoJSONSource | undefined;
    if (!src) return;
    if (!selectionRange || activePoints.length < 2) {
      src.setData({ type: 'FeatureCollection', features: [] });
      return;
    }
    const [a, b] = selectionRange;
    const lo = Math.max(0, Math.min(a, b));
    const hi = Math.min(activePoints.length - 1, Math.max(a, b));
    const slice = activePoints.slice(lo, hi + 1);
    const groups = groupBySegment(slice);
    src.setData({
      type: 'FeatureCollection',
      features: groups.map((g) => ({
        type: 'Feature',
        properties: {},
        geometry: {
          type: 'LineString',
          coordinates: g.coords,
        },
      })),
    });
  });

  // Sync elevation hover marker
  $effect(() => {
    if (!map || !mapReady) return;
    if (hoverIndex === null || hoverIndex < 0 || hoverIndex >= activePoints.length) {
      hoverMarker?.remove();
      hoverMarker = null;
      return;
    }
    const pt = activePoints[hoverIndex];
    if (!hoverMarker) {
      const el = document.createElement('div');
      el.style.width = '14px';
      el.style.height = '14px';
      el.style.borderRadius = '999px';
      el.style.background = '#fde047';
      el.style.border = '3px solid #0f172a';
      el.style.boxShadow = '0 0 0 3px rgba(253,224,71,0.4)';
      el.style.pointerEvents = 'none';
      hoverMarker = new maplibregl.Marker({ element: el }).setLngLat([pt.lon, pt.lat]).addTo(map);
    } else {
      hoverMarker.setLngLat([pt.lon, pt.lat]);
    }
  });

  // Sync draggable route planner nodes
  $effect(() => {
    if (!map || !mapReady) return;
    for (const m of nodeMarkers) m.remove();
    nodeMarkers = [];
    if (interactionMode !== 'plan') return;

    plannerNodes.forEach((node, idx) => {
      const el = document.createElement('div');
      el.className = 'route-node-marker';
      if (idx === 0) el.classList.add('start');
      else if (idx === plannerNodes.length - 1) el.classList.add('end');
      el.title = `Point ${idx + 1} (drag to reroute · right-click to remove)`;
      el.oncontextmenu = (ev) => {
        ev.preventDefault();
        ev.stopPropagation();
        onRemovePlannerNode?.(idx);
      };

      const mk = new maplibregl.Marker({ element: el, draggable: true })
        .setLngLat([node.lon, node.lat])
        .addTo(map!);
      mk.on('dragend', () => {
        const ll = mk.getLngLat();
        onMovePlannerNode(idx, ll.lat, ll.lng);
      });
      nodeMarkers.push(mk);
    });
  });

  // Sync split markers on map
  $effect(() => {
    if (!map || !mapReady) return;
    for (const m of splitMarkers) m.remove();
    splitMarkers = [];
    if (splitIndices.length === 0 || activePoints.length < 2) return;

    const sorted = [...splitIndices].sort((a, b) => a - b);
    sorted.forEach((ptIdx, n) => {
      const pt = activePoints[ptIdx];
      if (!pt) return;
      const el = document.createElement('div');
      el.className = 'split-handle-marker';
      el.textContent = `✂ Day ${n + 1}→${n + 2}`;
      el.title = 'Click to remove split point';
      el.onclick = (ev) => {
        ev.stopPropagation();
        onRemoveSplitIndex(ptIdx);
      };
      const mk = new maplibregl.Marker({ element: el })
        .setLngLat([pt.lon, pt.lat])
        .addTo(map!);
      splitMarkers.push(mk);
    });
  });

  function buildLabeledMarkerEl(opts: {
    kind: 'wpt' | 'poi';
    icon?: string | null;
    category?: string | null;
    name?: string;
    pending?: boolean;
    showLabelAlways?: boolean;
  }) {
    const meta = resolveWaypointIcon(opts.icon, opts.category);
    const wrap = document.createElement('div');
    wrap.className = opts.kind === 'wpt' ? 'wpt-marker-wrap' : 'poi-marker-wrap';
    if (opts.showLabelAlways) wrap.classList.add('show-label');

    const badge = document.createElement('div');
    badge.className = opts.kind === 'wpt' ? 'wpt-marker' : 'poi-marker';
    if (opts.pending) badge.classList.add('pending-wpt-marker');
    badge.style.background = meta.color;
    badge.innerHTML = renderWaypointIconSvg(meta.id, opts.category, opts.kind === 'wpt' ? 14 : 12);
    wrap.appendChild(badge);

    const label = document.createElement('span');
    label.className = opts.kind === 'wpt' ? 'wpt-label' : 'poi-label';
    const cleanName = (opts.name ?? '').trim();
    label.textContent = cleanName;
    label.style.display = cleanName ? '' : 'none';
    wrap.appendChild(label);

    wrap.title = `${cleanName || '(unnamed)'} (${meta.label})`;

    const update = (iconId: string | null | undefined, nameText: string) => {
      const m = resolveWaypointIcon(iconId, opts.category);
      badge.style.background = m.color;
      badge.innerHTML = renderWaypointIconSvg(m.id, null, opts.kind === 'wpt' ? 14 : 12);
      const cn = nameText.trim();
      label.textContent = cn;
      label.style.display = cn ? '' : 'none';
      wrap.title = `${cn || '(unnamed)'} (${m.label})`;
    };

    return { wrap, badge, label, update };
  }

  function openCreateWaypointPopup(lat: number, lon: number) {
    if (!map) return;
    closeActivePopup();

    const initMeta = resolveWaypointIcon(newWptIcon);
    const preview = buildLabeledMarkerEl({
      kind: 'wpt',
      icon: initMeta.id,
      name: newWptName,
      pending: true,
      showLabelAlways: true,
    });
    pendingWptMarker = new maplibregl.Marker({ element: preview.wrap })
      .setLngLat([lon, lat])
      .addTo(map);

    const wrap = document.createElement('div');
    const popup = new maplibregl.Popup({
      closeButton: true,
      closeOnClick: false,
      maxWidth: '280px',
      offset: 18,
    })
      .setLngLat([lon, lat])
      .setDOMContent(wrap)
      .addTo(map);

    let disposed = false;
    const comp = mount(WaypointEditorPopup, {
      target: wrap,
      props: {
        mode: 'create',
        initialLat: lat,
        initialLon: lon,
        initialName: newWptName,
        initialDesc: newWptDesc,
        initialIcon: initMeta.id,
        targetLabel,
        onPreviewChange: (pLat, pLon, pIcon, pName) => {
          preview.update(pIcon, pName);
          pendingWptMarker?.setLngLat([pLon, pLat]);
          popup.setLngLat([pLon, pLat]);
        },
        onSave: (data) => {
          closeActivePopup();
          onCreateWaypoint(data);
        },
        onCancel: () => {
          closeActivePopup();
        },
      },
    });

    const cleanup = () => {
      if (disposed) return;
      disposed = true;
      void unmount(comp);
      pendingWptMarker?.remove();
      pendingWptMarker = null;
    };
    activePopup = popup;
    activePopupCleanup = cleanup;
    popup.on('close', () => {
      if (activePopup === popup) {
        activePopup = null;
        activePopupCleanup = null;
      }
      cleanup();
    });
  }

  // Sync active trip/track waypoints (rebuilt only when activeWaypoints array changes)
  $effect(() => {
    if (!map || !mapReady) return;
    for (const item of wptMarkers) item.marker.remove();
    wptMarkers = [];

    for (const w of activeWaypoints) {
      const meta = resolveWaypointIcon(w.icon, w.category);
      const markerDom = buildLabeledMarkerEl({
        kind: 'wpt',
        icon: meta.id,
        category: w.category,
        name: w.name || '',
        showLabelAlways: true,
      });
      const baseTitle = markerDom.wrap.title;

      const mk = new maplibregl.Marker({ element: markerDom.wrap })
        .setLngLat([w.lon, w.lat])
        .addTo(map);

      markerDom.wrap.onclick = (ev) => {
        ev.stopPropagation();
        if (!map) return;
        closeActivePopup();

        let saved = false;
        const wrap = document.createElement('div');
        const popup = new maplibregl.Popup({
          closeButton: true,
          closeOnClick: true,
          maxWidth: '280px',
          offset: 18,
        })
          .setLngLat([w.lon, w.lat])
          .setDOMContent(wrap)
          .addTo(map);

        let disposed = false;
        const comp = mount(WaypointEditorPopup, {
          target: wrap,
          props: {
            mode: 'edit',
            initialLat: w.lat,
            initialLon: w.lon,
            initialEle: w.ele,
            initialHasEle: w.has_ele,
            initialName: w.name || '',
            initialDesc: w.desc || '',
            initialIcon: meta.id,
            excludeWptId: w.id && w.id > 0 ? w.id : 0,
            onPreviewChange: (pLat, pLon, pIcon, pName) => {
              markerDom.update(pIcon, pName);
              mk.setLngLat([pLon, pLat]);
              popup.setLngLat([pLon, pLat]);
            },
            onSave: (data) => {
              saved = true;
              closeActivePopup();
              onUpdateWaypoint(w, data);
            },
            onDelete: () => {
              saved = true;
              closeActivePopup();
              onDeleteWaypoint(w);
            },
            onCancel: () => {
              closeActivePopup();
            },
          },
        });

        const cleanup = () => {
          if (disposed) return;
          disposed = true;
          void unmount(comp);
          if (!saved) {
            markerDom.update(meta.id, w.name || '');
            mk.setLngLat([w.lon, w.lat]);
          }
        };
        activePopup = popup;
        activePopupCleanup = cleanup;
        popup.on('close', () => {
          if (activePopup === popup) {
            activePopup = null;
            activePopupCleanup = null;
          }
          cleanup();
        });
      };

      wptMarkers.push({ id: w.id ?? 0, marker: mk, el: markerDom.wrap, baseTitle });
    }
  });

  // Lightweight class toggle for bypassed waypoints when shortcuts/alternatives are toggled
  $effect(() => {
    const bypassedIds = composedRoute?.bypassedWaypointIds ?? null;
    for (const item of wptMarkers) {
      const isBypassed = Boolean(item.id > 0 && bypassedIds?.has(item.id));
      item.el.classList.toggle('bypassed', isBypassed);
      item.el.title = isBypassed ? `${item.baseTitle} · bypassed by active route` : item.baseTitle;
    }
  });

  // Sync discovered category POIs (OSM + personal archived waypoints) with 1-click "Import into Trip"
  $effect(() => {
    if (!map || !mapReady) return;
    for (const m of poiMarkers) m.remove();
    poiMarkers = [];

    const showPOIs = pois.slice(0, 300);
    const showAllLabels = map.getZoom() >= 12.5 || showPOIs.length <= 35;
    for (const p of showPOIs) {
      const meta = resolveWaypointIcon(p.icon, p.category);
      const markerDom = buildLabeledMarkerEl({
        kind: 'poi',
        icon: meta.id,
        category: p.category,
        name: p.name,
        showLabelAlways: showAllLabels,
      });
      markerDom.wrap.title = `${p.name} (${p.source === 'osm' ? 'OSM' : 'Archived'})`;

      markerDom.wrap.onclick = (ev) => {
        ev.stopPropagation();
        if (!map) return;
        closeActivePopup();
        const wrap = document.createElement('div');
        wrap.innerHTML = `
          <div style="display:flex;align-items:center;justify-content:space-between;gap:6px;margin-bottom:3px">
            <strong>${escapeHtml(p.name)}</strong>
            <span class="chip">${p.source === 'osm' ? 'OSM' : 'Saved'}</span>
          </div>
          <div style="font-size:11px;color:#94a3b8;margin-bottom:5px">
            ${escapeHtml(p.poi_type || meta.label)}${p.has_ele && p.ele ? ` · ${formatEle(p.ele)}` : ''}
          </div>
          ${p.desc ? `<div style="font-size:11.5px;color:#cbd5e1;margin-bottom:8px">${escapeHtml(p.desc)}</div>` : ''}
        `;
        const btn = document.createElement('button');
        btn.className = 'primary';
        btn.style.width = '100%';
        btn.disabled = !hasTargetForImport;
        btn.textContent = hasTargetForImport
          ? `+ Import into ${targetLabel}`
          : 'Open a track/trip or Plan to import';
        btn.onclick = () => {
          closeActivePopup();
          onImportPOI(p);
        };
        wrap.appendChild(btn);

        activePopup = new maplibregl.Popup({ closeButton: true, maxWidth: '250px' })
          .setLngLat([p.lon, p.lat])
          .setDOMContent(wrap)
          .addTo(map);
      };

      const mk = new maplibregl.Marker({ element: markerDom.wrap })
        .setLngLat([p.lon, p.lat])
        .addTo(map);
      poiMarkers.push(mk);
    }
  });

  // Toggle POI map labels smoothly on zoom changes without recreating DOM markers
  $effect(() => {
    const showAllLabels = currentZoom >= 12.5 || poiMarkers.length <= 35;
    for (const m of poiMarkers) {
      m.getElement().classList.toggle('show-label', showAllLabels);
    }
  });

  // Sync searched place pin
  $effect(() => {
    if (!map || !mapReady) return;
    searchMarker?.remove();
    searchMarker = null;
    if (!searchPlace) return;

    const p = searchPlace;
    const iconMeta = resolveWaypointIcon(p.type);
    const markerDom = buildLabeledMarkerEl({
      kind: 'wpt',
      icon: iconMeta.id,
      name: p.name,
      showLabelAlways: true,
    });
    markerDom.badge.style.background = '#f43f5e';

    markerDom.wrap.onclick = (ev) => {
      ev.stopPropagation();
      if (!map) return;
      closeActivePopup();
      const wrap = document.createElement('div');
      wrap.innerHTML = `
        <div style="font-weight:700;margin-bottom:2px">${escapeHtml(p.name)}</div>
        <div style="font-size:11px;color:#94a3b8;margin-bottom:6px">${escapeHtml(p.label || p.type)}</div>
      `;
      if (hasTargetForImport) {
        const btn = document.createElement('button');
        btn.className = 'primary';
        btn.style.width = '100%';
        btn.textContent = `+ Add to ${targetLabel}`;
        btn.onclick = () => {
          closeActivePopup();
          onImportPOI({
            id: `search-${p.lat}-${p.lon}`,
            name: p.name,
            desc: p.label,
            category: iconMeta.category,
            icon: iconMeta.id,
            lat: p.lat,
            lon: p.lon,
            source: 'osm',
          });
        };
        wrap.appendChild(btn);
      }
      activePopup = new maplibregl.Popup({ closeButton: true, maxWidth: '240px' })
        .setLngLat([p.lon, p.lat])
        .setDOMContent(wrap)
        .addTo(map);
    };

    searchMarker = new maplibregl.Marker({ element: markerDom.wrap })
      .setLngLat([searchPlace.lon, searchPlace.lat])
      .addTo(map);
  });

  onDestroy(() => {
    if (bboxTimer) clearTimeout(bboxTimer);
    closeActivePopup();
    hoverMarker?.remove();
    searchMarker?.remove();
    for (const m of [
      ...nodeMarkers,
      ...wptMarkers.map((x) => x.marker),
      ...poiMarkers,
      ...splitMarkers,
      ...variantPillMarkers.map((x) => x.marker),
    ]) {
      m.remove();
    }
    map?.remove();
  });
</script>

<div class="map-root" bind:this={container}></div>

<style>
  .map-root {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
  }
</style>
