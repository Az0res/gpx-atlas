<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import maplibregl from 'maplibre-gl';
  import { registerSlopeProtocol } from '../slopeProtocol';
  import {
    ACTIVITY_COLORS,
    DAY_PALETTE,
    WAYPOINT_CATEGORIES,
    formatDist,
    formatEle,
    haversineM,
    type BaseMapId,
    type DetailPoint,
    type GeocodeResult,
    type OverlayState,
    type POI,
    type RouteNode,
    type RouteSegmentData,
    type Waypoint,
    type WaypointCategory,
  } from '../types';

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
    pois: POI[];
    interactionMode: 'browse' | 'plan' | 'waypoint' | 'split';
    plannerNodes: RouteNode[];
    plannerSegments: RouteSegmentData[];
    splitIndices: number[];
    hoverIndex: number | null;
    selectionRange: [number, number] | null;
    timelineVersion: number;
    hasTargetForImport: boolean;
    targetLabel: string;
    searchPlace?: GeocodeResult | null;
    onSelectTrack: (trackId: number) => void;
    onMapClickPlan: (lat: number, lon: number) => void;
    onMovePlannerNode: (index: number, lat: number, lon: number) => void;
    onRemovePlannerNode?: (index: number) => void;
    onMapClickWaypoint: (lat: number, lon: number) => void;
    onAddSplitIndex: (pointIndex: number) => void;
    onRemoveSplitIndex: (pointIndex: number) => void;
    onImportPOI: (poi: POI) => void;
    onUpdateWaypoint: (
      wpt: Waypoint,
      patch: { name: string; desc: string; category: WaypointCategory },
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
    pois,
    interactionMode,
    plannerNodes,
    plannerSegments,
    splitIndices,
    hoverIndex,
    selectionRange,
    timelineVersion,
    hasTargetForImport,
    targetLabel,
    searchPlace = null,
    onSelectTrack,
    onMapClickPlan,
    onMovePlannerNode,
    onRemovePlannerNode,
    onMapClickWaypoint,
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
  let activePopup: maplibregl.Popup | null = null;

  let nodeMarkers: maplibregl.Marker[] = [];
  let wptMarkers: maplibregl.Marker[] = [];
  let poiMarkers: maplibregl.Marker[] = [];
  let splitMarkers: maplibregl.Marker[] = [];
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
        'timeline-heat': {
          type: 'raster',
          tiles: [`/api/tiles/timeline/{z}/{x}/{y}?v=${timelineVersion}`],
          tileSize: 256,
          maxzoom: 16,
        },
        'all-gpx': {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
        },
        'active-segments': {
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
          id: 'timeline-heat',
          type: 'raster',
          source: 'timeline-heat',
          layout: { visibility: 'none' },
          paint: { 'raster-opacity': 0.8 },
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
              '#f59e0b',
              'alternative',
              '#ec4899',
              'bailout',
              '#14b8a6',
              '#f59e0b',
            ],
            'line-width': ['interpolate', ['linear'], ['zoom'], 5, 1.6, 13, 3.2],
            'line-dasharray': [1.4, 1.8],
            'line-opacity': 0.95,
          },
        },
        {
          id: 'active-segments-casing',
          type: 'line',
          source: 'active-segments',
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': '#0f172a',
            'line-width': 7.5,
            'line-opacity': 0.82,
          },
        },
        {
          id: 'active-segments-solid',
          type: 'line',
          source: 'active-segments',
          filter: ['!=', ['get', 'mode'], 'direct'],
          layout: { 'line-join': 'round', 'line-cap': 'round' },
          paint: {
            'line-color': ['coalesce', ['get', 'color'], '#38bdf8'],
            'line-width': 4.5,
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
    onBBoxChange([b.getWest(), b.getSouth(), b.getEast(), b.getNorth()], map.getZoom());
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

    // Cursor hints on hover over GPX tracks
    for (const lid of ['all-gpx-solid', 'all-gpx-planned', 'all-gpx-variants']) {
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
        onMapClickWaypoint(e.lngLat.lat, e.lngLat.lng);
        return;
      }

      if (interactionMode === 'split' && activePoints.length > 2) {
        const idx = findClosestPointIndex(e.lngLat.lat, e.lngLat.lng, activePoints);
        if (idx > 0 && idx < activePoints.length - 1) {
          onAddSplitIndex(idx);
        }
        return;
      }

      // Browse mode: check if user clicked an archived/planned GPX line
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

  function showTrackPopup(lngLat: maplibregl.LngLat, props: Record<string, unknown>) {
    if (!map) return;
    activePopup?.remove();

    const id = Number(props.id);
    const role = String(props.track_role || 'main');
    const roleBadge =
      role !== 'main'
        ? ` <span class="chip" style="border-color:#f59e0b;color:#fde047">${escapeHtml(role)}</span>`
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

  // Update cursor when interactionMode changes
  $effect(() => {
    if (!map || !mapReady) return;
    map.getCanvas().style.cursor =
      interactionMode === 'plan' || interactionMode === 'waypoint' || interactionMode === 'split'
        ? 'crosshair'
        : '';
  });

  // Sync base maps, stacked overlays, slope shading, GPX visibility/colors, Timeline heatmap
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

    map.setLayoutProperty(
      'timeline-heat',
      'visibility',
      overlays.timelineEnabled ? 'visible' : 'none',
    );
    map.setPaintProperty('timeline-heat', 'raster-opacity', overlays.timelineOpacity);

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

  // Reload timeline tile source when timelineVersion bumps (after import or clear)
  $effect(() => {
    if (!map || !mapReady) return;
    const v = timelineVersion;
    const src = map.getSource('timeline-heat') as maplibregl.RasterTileSource | undefined;
    if (src && typeof src.setTiles === 'function') {
      src.setTiles([`/api/tiles/timeline/{z}/{x}/{y}?v=${v}`]);
    }
  });

  // Sync All GPX GeoJSON
  $effect(() => {
    if (!map || !mapReady) return;
    const src = map.getSource('all-gpx') as maplibregl.GeoJSONSource | undefined;
    src?.setData(allTracksGeoJSON);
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

  // Sync active route / trip / split preview segments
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
    } else if (activePoints.length >= 2) {
      if (splitIndices.length > 0) {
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
              properties: { mode: 'follow', color },
              geometry: { type: 'LineString', coordinates: g.coords },
            });
          }
          start = end;
          dayIdx++;
        }
      } else {
        const groups = groupBySegment(activePoints);
        const multiSeg = groups.length > 1;
        groups.forEach((g, idx) => {
          features.push({
            type: 'Feature',
            properties: {
              mode: 'follow',
              color: multiSeg ? DAY_PALETTE[idx % DAY_PALETTE.length] : '#38bdf8',
            },
            geometry: { type: 'LineString', coordinates: g.coords },
          });
        });
      }
    } else if (activeTripDays.length > 0) {
      for (const day of activeTripDays) {
        for (const coords of day.lines) {
          if (coords.length < 2) continue;
          features.push({
            type: 'Feature',
            properties: {
              mode: day.role && day.role !== 'main' ? 'direct' : 'follow',
              color: day.color,
            },
            geometry: {
              type: 'LineString',
              coordinates: coords,
            },
          });
        }
      }
    }

    const src = map.getSource('active-segments') as maplibregl.GeoJSONSource | undefined;
    src?.setData({ type: 'FeatureCollection', features });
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

  function categoryMeta(cat: string) {
    return WAYPOINT_CATEGORIES.find((c) => c.id === cat) ?? WAYPOINT_CATEGORIES[WAYPOINT_CATEGORIES.length - 1];
  }

  // Sync active trip/track waypoints
  $effect(() => {
    if (!map || !mapReady) return;
    for (const m of wptMarkers) m.remove();
    wptMarkers = [];

    for (const w of activeWaypoints) {
      const meta = categoryMeta(w.category);
      const el = document.createElement('div');
      el.className = 'wpt-marker';
      el.style.background = meta.color;
      el.textContent = meta.glyph;
      el.title = `${w.name || '(unnamed)'} (${meta.label})`;

      el.onclick = (ev) => {
        ev.stopPropagation();
        if (!map) return;
        activePopup?.remove();
        const wrap = document.createElement('div');
        wrap.style.display = 'flex';
        wrap.style.flexDirection = 'column';
        wrap.style.gap = '6px';

        const header = document.createElement('div');
        header.style.fontSize = '11px';
        header.style.color = '#94a3b8';
        header.textContent = w.has_ele ? `Edit Waypoint · ${formatEle(w.ele)}` : 'Edit Waypoint';
        wrap.appendChild(header);

        const nameInput = document.createElement('input');
        nameInput.type = 'text';
        nameInput.placeholder = 'Waypoint name';
        nameInput.value = w.name || '';
        wrap.appendChild(nameInput);

        const catSel = document.createElement('select');
        for (const c of WAYPOINT_CATEGORIES) {
          const opt = document.createElement('option');
          opt.value = c.id;
          opt.textContent = `${c.glyph} ${c.label}`;
          if (c.id === w.category) opt.selected = true;
          catSel.appendChild(opt);
        }
        wrap.appendChild(catSel);

        const descInput = document.createElement('input');
        descInput.type = 'text';
        descInput.placeholder = 'Optional note';
        descInput.value = w.desc || '';
        wrap.appendChild(descInput);

        const btnRow = document.createElement('div');
        btnRow.style.display = 'flex';
        btnRow.style.gap = '6px';

        const saveBtn = document.createElement('button');
        saveBtn.className = 'primary';
        saveBtn.style.flex = '1';
        saveBtn.textContent = 'Save';
        saveBtn.onclick = () => {
          activePopup?.remove();
          onUpdateWaypoint(w, {
            name: nameInput.value.trim(),
            desc: descInput.value.trim(),
            category: catSel.value as WaypointCategory,
          });
        };

        const delBtn = document.createElement('button');
        delBtn.className = 'danger';
        delBtn.textContent = 'Remove';
        delBtn.onclick = () => {
          activePopup?.remove();
          onDeleteWaypoint(w);
        };

        btnRow.appendChild(saveBtn);
        btnRow.appendChild(delBtn);
        wrap.appendChild(btnRow);

        activePopup = new maplibregl.Popup({ closeButton: true, maxWidth: '260px' })
          .setLngLat([w.lon, w.lat])
          .setDOMContent(wrap)
          .addTo(map);
      };

      const mk = new maplibregl.Marker({ element: el }).setLngLat([w.lon, w.lat]).addTo(map);
      wptMarkers.push(mk);
    }
  });

  // Sync discovered category POIs (OSM + personal archived waypoints) with 1-click "Import into Trip"
  $effect(() => {
    if (!map || !mapReady) return;
    for (const m of poiMarkers) m.remove();
    poiMarkers = [];

    const showPOIs = pois.slice(0, 300);
    for (const p of showPOIs) {
      const meta = categoryMeta(p.category);
      const el = document.createElement('div');
      el.className = 'poi-marker';
      el.style.background = meta.color;
      el.textContent = meta.glyph;
      el.title = `${p.name} (${p.source === 'osm' ? 'OSM' : 'Archived'})`;

      el.onclick = (ev) => {
        ev.stopPropagation();
        if (!map) return;
        activePopup?.remove();
        const wrap = document.createElement('div');
        wrap.innerHTML = `
          <div style="display:flex;align-items:center;justify-content:space-between;gap:6px;margin-bottom:3px">
            <strong>${escapeHtml(p.name)}</strong>
            <span class="chip">${p.source === 'osm' ? 'OSM' : 'Saved'}</span>
          </div>
          <div style="font-size:11px;color:#94a3b8;margin-bottom:5px">
            ${escapeHtml(meta.label)}${p.has_ele && p.ele ? ` · ${formatEle(p.ele)}` : ''}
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
          activePopup?.remove();
          onImportPOI(p);
        };
        wrap.appendChild(btn);

        activePopup = new maplibregl.Popup({ closeButton: true, maxWidth: '250px' })
          .setLngLat([p.lon, p.lat])
          .setDOMContent(wrap)
          .addTo(map);
      };

      const mk = new maplibregl.Marker({ element: el }).setLngLat([p.lon, p.lat]).addTo(map);
      poiMarkers.push(mk);
    }
  });

  // Sync searched place pin
  $effect(() => {
    if (!map || !mapReady) return;
    searchMarker?.remove();
    searchMarker = null;
    if (!searchPlace) return;

    const el = document.createElement('div');
    el.style.width = '18px';
    el.style.height = '18px';
    el.style.borderRadius = '999px';
    el.style.background = '#f43f5e';
    el.style.border = '3px solid #fff';
    el.style.boxShadow = '0 2px 10px rgba(0,0,0,0.6)';
    el.style.cursor = 'pointer';
    el.title = searchPlace.name;

    const p = searchPlace;
    el.onclick = (ev) => {
      ev.stopPropagation();
      if (!map) return;
      activePopup?.remove();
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
          activePopup?.remove();
          onImportPOI({
            id: `search-${p.lat}-${p.lon}`,
            name: p.name,
            desc: p.label,
            category: p.type === 'peak' || p.type === 'saddle' ? 'peak' : 'note',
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

    searchMarker = new maplibregl.Marker({ element: el })
      .setLngLat([searchPlace.lon, searchPlace.lat])
      .addTo(map);
  });

  onDestroy(() => {
    if (bboxTimer) clearTimeout(bboxTimer);
    activePopup?.remove();
    hoverMarker?.remove();
    searchMarker?.remove();
    for (const m of [...nodeMarkers, ...wptMarkers, ...poiMarkers, ...splitMarkers]) m.remove();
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
