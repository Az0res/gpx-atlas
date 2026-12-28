<script lang="ts">
  import { api } from '../api';
  import { formatDist, formatEle, type POI } from '../types';
  import { resolveWaypointIcon } from '../waypointIcons';

  interface Props {
    lat: number;
    lon: number;
    excludeWptId?: number;
    autoOpen?: boolean;
    selectedPoiId?: string | null;
    onSelect: (poi: POI) => void;
  }

  let {
    lat,
    lon,
    excludeWptId = 0,
    autoOpen = false,
    selectedPoiId = null,
    onSelect,
  }: Props = $props();

  const RADIUS_CHOICES = [500, 1000, 2000] as const;

  let requestedRadius = $state<number>(500);
  let manualRadius = $state(false);
  let effectiveRadius = $state<number>(500);
  let loading = $state(true);
  let pois = $state<POI[]>([]);
  let notice = $state('');
  let open = $state(false);
  let userToggled = $state(false);
  let reqSeq = 0;

  // Reset manual radius override when target coordinate changes
  let lastCoordKey = '';
  $effect(() => {
    const coordKey = `${lat.toFixed(6)},${lon.toFixed(6)},${excludeWptId}`;
    if (coordKey !== lastCoordKey) {
      lastCoordKey = coordKey;
      requestedRadius = 500;
      manualRadius = false;
      userToggled = false;
    }
  });

  $effect(() => {
    const qLat = lat;
    const qLon = lon;
    const qExcl = excludeWptId;
    const qRadius = requestedRadius;
    const qAutoExpand = !manualRadius;
    const shouldAutoOpen = autoOpen;
    const seq = ++reqSeq;
    loading = true;
    notice = '';
    pois = [];

    api
      .nearbyPOIs(qLat, qLon, {
        radius: qRadius,
        limit: 3,
        excludeWptId: qExcl,
        autoExpand: qAutoExpand,
      })
      .then((res) => {
        if (seq !== reqSeq) return;
        pois = res.pois ?? [];
        effectiveRadius = res.radius_m ?? qRadius;
        notice = res.notice ?? '';
        if (!userToggled) {
          open = shouldAutoOpen && pois.length > 0;
        }
      })
      .catch((err) => {
        if (seq !== reqSeq) return;
        pois = [];
        effectiveRadius = qRadius;
        notice = (err as Error).message || 'POI lookup failed';
      })
      .finally(() => {
        if (seq === reqSeq) loading = false;
      });
  });

  const selectedPoi = $derived(
    selectedPoiId ? (pois.find((p) => p.id === selectedPoiId) ?? null) : null,
  );

  function formatRadiusLabel(m: number): string {
    return m >= 1000 ? `${m / 1000} km` : `${m} m`;
  }

  function setRadius(r: number) {
    manualRadius = true;
    requestedRadius = r;
    userToggled = true;
    open = true;
  }

  function toggleOpen() {
    userToggled = true;
    open = !open;
  }

  function pick(p: POI) {
    userToggled = true;
    open = false;
    onSelect(p);
  }
</script>

<div class="nearby-wrap">
  <div class="radius-bar">
    <span class="muted" style="font-size:10px">Nearby POIs</span>
    <div class="radius-pills">
      {#each RADIUS_CHOICES as r}
        <button
          type="button"
          class="rad-pill"
          class:active={(manualRadius ? requestedRadius : effectiveRadius) === r}
          onclick={() => setRadius(r)}
        >
          {formatRadiusLabel(r)}
        </button>
      {/each}
    </div>
  </div>

  {#if loading}
    <div class="nearby-status small muted">
      Searching POIs within {formatRadiusLabel(requestedRadius)}…
    </div>
  {:else if pois.length === 0}
    <div class="nearby-status small muted">
      {notice
        ? `Nearby POIs: ${notice}`
        : `No POIs within ${formatRadiusLabel(effectiveRadius)}`}
    </div>
  {:else}
    <button
      type="button"
      class="nearby-trigger"
      class:has-selection={Boolean(selectedPoi)}
      aria-expanded={open}
      onclick={toggleOpen}
    >
      {#if selectedPoi}
        {@const sm = resolveWaypointIcon(selectedPoi.icon, selectedPoi.category)}
        <span class="poi-dot" style="background:{sm.color}">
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
            {@html sm.svgInner}
          </svg>
        </span>
        <span class="trigger-text ellipsis">{selectedPoi.name}</span>
        {#if selectedPoi.distance_m !== undefined}
          <span class="dist-chip">{formatDist(selectedPoi.distance_m)}</span>
        {/if}
      {:else}
        <span class="trigger-text ellipsis">
          Propose from nearby POI ({pois.length} ≤{formatRadiusLabel(effectiveRadius)})
        </span>
      {/if}
      <span class="chev">{open ? '▴' : '▾'}</span>
    </button>

    {#if open}
      <div class="nearby-menu" role="group" aria-label="Closest POIs">
        {#each pois as p}
          {@const meta = resolveWaypointIcon(p.icon, p.category)}
          <button
            type="button"
            class="nearby-item"
            class:selected={p.id === selectedPoiId}
            onclick={() => pick(p)}
          >
            <span class="poi-dot" style="background:{meta.color}">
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
            <div class="item-body">
              <div class="item-name ellipsis">{p.name}</div>
              <div class="item-sub ellipsis">
                {p.poi_type || meta.label}{p.has_ele && p.ele ? ` · ${formatEle(p.ele)}` : ''}{p.source === 'archive' ? ' · Saved' : ''}
              </div>
            </div>
            {#if p.distance_m !== undefined}
              <span class="dist-chip">{formatDist(p.distance_m)}</span>
            {/if}
          </button>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .nearby-wrap {
    display: flex;
    flex-direction: column;
    gap: 4px;
    width: 100%;
  }

  .radius-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .radius-pills {
    display: inline-flex;
    gap: 3px;
  }

  .rad-pill {
    padding: 1px 6px;
    font-size: 10px;
    border-radius: 999px;
    background: rgba(15, 23, 42, 0.7);
    border: 1px solid var(--border);
    color: var(--muted);
  }

  .rad-pill:hover {
    color: var(--text);
  }

  .rad-pill.active {
    background: rgba(56, 189, 248, 0.22);
    border-color: var(--accent);
    color: #e0f2fe;
    font-weight: 600;
  }

  .nearby-status {
    background: rgba(15, 23, 42, 0.55);
    border: 1px dashed var(--border);
    border-radius: 7px;
    padding: 5px 8px;
    font-size: 11px;
  }

  .nearby-trigger {
    width: 100%;
    justify-content: flex-start;
    background: rgba(56, 189, 248, 0.12);
    border: 1px solid rgba(56, 189, 248, 0.4);
    color: #e0f2fe;
    padding: 5px 8px;
    gap: 6px;
    font-size: 12px;
  }

  .nearby-trigger:hover {
    background: rgba(56, 189, 248, 0.2);
    border-color: var(--accent);
  }

  .nearby-trigger.has-selection {
    background: rgba(22, 163, 74, 0.16);
    border-color: rgba(74, 222, 128, 0.5);
  }

  .trigger-text {
    flex: 1;
    text-align: left;
    font-weight: 600;
  }

  .chev {
    color: var(--muted);
    font-size: 11px;
    flex-shrink: 0;
  }

  .nearby-menu {
    background: #0b1222;
    border: 1px solid rgba(56, 189, 248, 0.35);
    border-radius: 8px;
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .nearby-item {
    width: 100%;
    border: none;
    border-bottom: 1px solid var(--border);
    border-radius: 0;
    background: transparent;
    padding: 6px 7px;
    justify-content: flex-start;
    gap: 7px;
    text-align: left;
  }

  .nearby-item:last-child {
    border-bottom: none;
  }

  .nearby-item:hover,
  .nearby-item.selected {
    background: rgba(56, 189, 248, 0.18);
  }

  .poi-dot {
    width: 22px;
    height: 22px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    flex-shrink: 0;
  }

  .item-body {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .item-name {
    font-size: 12px;
    font-weight: 600;
    color: var(--text);
  }

  .item-sub {
    font-size: 10.5px;
    color: var(--muted);
  }

  .dist-chip {
    font-size: 10.5px;
    color: #bae6fd;
    background: rgba(56, 189, 248, 0.14);
    border: 1px solid rgba(56, 189, 248, 0.3);
    border-radius: 999px;
    padding: 1px 6px;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .ellipsis {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
</style>
