<script lang="ts">
  import {
    GRADE_BANDS,
    WAYPOINT_CATEGORIES,
    type BaseMapId,
    type OverlayState,
    type TrackColorMode,
    type WaypointCategory,
  } from '../types';
  import { resolveWaypointIcon } from '../waypointIcons';

  interface Props {
    overlays: OverlayState;
    poiNotice: string;
    poiCount: number;
    hasFinlandTopo?: boolean;
    onchange: (next: OverlayState) => void;
  }

  let {
    overlays,
    poiNotice,
    poiCount,
    hasFinlandTopo = false,
    onchange,
  }: Props = $props();
  let open = $state(false);

  const globalMaps: { id: BaseMapId; label: string }[] = [
    { id: 'osm', label: 'OSM' },
    { id: 'opentopo', label: 'OpenTopo' },
    { id: 'satellite', label: 'Satellite' },
  ];

  const scandiMaps = $derived<{ id: BaseMapId; label: string; disabled?: boolean }[]>([
    { id: 'norway-topo', label: 'NO Kartverket' },
    { id: 'norway-raster', label: 'NO Turkart' },
    { id: 'sweden-topo', label: 'SE Lantmäteriet' },
    { id: 'finland-topo', label: 'FI MML Topo', disabled: !hasFinlandTopo },
  ]);

  const allMaps = $derived([
    ...globalMaps,
    ...scandiMaps.filter((m) => !m.disabled),
  ]);

  function patch(partial: Partial<OverlayState>) {
    onchange({ ...overlays, ...partial });
  }

  function toggleCategory(cat: WaypointCategory) {
    const exists = overlays.poiCategories.includes(cat);
    const next = exists
      ? overlays.poiCategories.filter((c) => c !== cat)
      : [...overlays.poiCategories, cat];
    patch({ poiCategories: next });
  }

  function clearCategories() {
    patch({ poiCategories: [] });
  }

  const activeBadgeCount = $derived(
    (overlays.slopeEnabled ? 1 : 0) +
      (overlays.gradeEnabled ? 1 : 0) +
      (overlays.routeGradeEnabled ? 1 : 0) +
      (overlays.secondaryBase ? 1 : 0) +
      overlays.poiCategories.length,
  );
</script>

<div class="overlay-wrap">
  <button
    class="toggle-btn"
    class:active={open || activeBadgeCount > 0}
    onclick={() => (open = !open)}
    title="Map layers & overlays"
  >
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <polygon points="12 2 2 7 12 12 22 7 12 2" />
      <polyline points="2 17 12 22 22 17" />
      <polyline points="2 12 12 17 22 12" />
    </svg>
    <span>Layers</span>
    {#if activeBadgeCount > 0}
      <span class="badge">{activeBadgeCount}</span>
    {/if}
  </button>

  {#if open}
    <div class="drawer">
      <div class="drawer-head">
        <strong>Map & Overlays</strong>
        <button class="icon-btn small" onclick={() => (open = false)}>✕</button>
      </div>

      <section>
        <div class="sec-label">Base Map (Global)</div>
        <div class="seg-row">
          {#each globalMaps as bm}
            <button
              class="seg-btn"
              class:active={overlays.baseMap === bm.id}
              onclick={() => patch({ baseMap: bm.id })}
            >
              {bm.label}
            </button>
          {/each}
        </div>
        <div class="sec-label" style="margin-top:4px">Scandinavia High-Res Topo (Cached)</div>
        <div class="two-grid">
          {#each scandiMaps as bm}
            <button
              class="seg-btn"
              class:active={overlays.baseMap === bm.id}
              disabled={bm.disabled}
              title={bm.disabled ? 'Set free MML_API_KEY env var to enable official Finland Maastokartta' : bm.label}
              onclick={() => patch({ baseMap: bm.id })}
            >
              {bm.label}{bm.disabled ? ' (key)' : ''}
            </button>
          {/each}
        </div>
      </section>

      <section>
        <div class="sec-label">Stack Second Map Overlay</div>
        <div class="row-between">
          <select
            value={overlays.secondaryBase}
            onchange={(e) =>
              patch({ secondaryBase: (e.currentTarget.value as '' | BaseMapId) || '' })}
          >
            <option value="">None</option>
            {#each allMaps as bm}
              {#if bm.id !== overlays.baseMap}
                <option value={bm.id}>{bm.label}</option>
              {/if}
            {/each}
          </select>
        </div>
        {#if overlays.secondaryBase}
          <div class="slider-row">
            <span class="small muted">Opacity</span>
            <input
              type="range"
              min="0.1"
              max="1"
              step="0.05"
              value={overlays.secondaryBaseOpacity}
              oninput={(e) =>
                patch({ secondaryBaseOpacity: parseFloat(e.currentTarget.value) })}
            />
            <span class="small val">{Math.round(overlays.secondaryBaseOpacity * 100)}%</span>
          </div>
        {/if}
      </section>

      <section>
        <div class="sec-label">Inclination % (Flat vs Steep)</div>
        <label class="check-row">
          <input
            type="checkbox"
            checked={overlays.gradeEnabled}
            onchange={(e) => {
              const on = e.currentTarget.checked;
              patch({ gradeEnabled: on, slopeEnabled: on ? false : overlays.slopeEnabled });
            }}
          />
          <span><strong>Terrain Inclination (%)</strong></span>
        </label>
        {#if overlays.gradeEnabled}
          <div class="slider-row">
            <span class="small muted">Opacity</span>
            <input
              type="range"
              min="0.15"
              max="1"
              step="0.05"
              value={overlays.gradeOpacity}
              oninput={(e) => patch({ gradeOpacity: parseFloat(e.currentTarget.value) })}
            />
            <span class="small val">{Math.round(overlays.gradeOpacity * 100)}%</span>
          </div>
        {/if}
        <label class="check-row">
          <input
            type="checkbox"
            checked={overlays.routeGradeEnabled}
            onchange={(e) => patch({ routeGradeEnabled: e.currentTarget.checked })}
          />
          <span><strong>Color Active Route by Grade %</strong></span>
        </label>
        {#if overlays.gradeEnabled || overlays.routeGradeEnabled}
          <div class="grade-legend" title="Inclination percentage: blue flat (<5%) to purple too steep (35%+)">
            {#each GRADE_BANDS as b}
              <span style="background:{b.color};color:{b.textColor}">{b.label}</span>
            {/each}
          </div>
          <div class="row-between muted" style="font-size:10px">
            <span>Flat</span>
            <span>Moderate</span>
            <span>Too steep</span>
          </div>
        {/if}
      </section>

      <section>
        <label class="check-row">
          <input
            type="checkbox"
            checked={overlays.slopeEnabled}
            onchange={(e) => {
              const on = e.currentTarget.checked;
              patch({ slopeEnabled: on, gradeEnabled: on ? false : overlays.gradeEnabled });
            }}
          />
          <span><strong>Avalanche Slope Angle (27°–45°+)</strong></span>
        </label>
        {#if overlays.slopeEnabled}
          <div class="slider-row">
            <span class="small muted">Opacity</span>
            <input
              type="range"
              min="0.15"
              max="1"
              step="0.05"
              value={overlays.slopeOpacity}
              oninput={(e) => patch({ slopeOpacity: parseFloat(e.currentTarget.value) })}
            />
            <span class="small val">{Math.round(overlays.slopeOpacity * 100)}%</span>
          </div>
          <div class="slope-legend">
            <span style="background:#facc15;color:#111">27°</span>
            <span style="background:#f97316;color:#fff">30°</span>
            <span style="background:#ef4444;color:#fff">35°</span>
            <span style="background:#be123c;color:#fff">40°</span>
            <span style="background:#9333ea;color:#fff">45°+</span>
          </div>
        {/if}
      </section>

      <section>
        <label class="check-row">
          <input
            type="checkbox"
            checked={overlays.showAllGpx}
            onchange={(e) => patch({ showAllGpx: e.currentTarget.checked })}
          />
          <span><strong>All GPX Tracks on Map</strong></span>
        </label>
        {#if overlays.showAllGpx}
          <div class="slider-row">
            <span class="small muted">Opacity</span>
            <input
              type="range"
              min="0.15"
              max="1"
              step="0.05"
              value={overlays.allGpxOpacity}
              oninput={(e) => patch({ allGpxOpacity: parseFloat(e.currentTarget.value) })}
            />
            <span class="small val">{Math.round(overlays.allGpxOpacity * 100)}%</span>
          </div>
          <div class="seg-row" style="margin-top:6px">
            {#each [['activity', 'By Activity'], ['track', 'By Track/Day'], ['status', 'Plan vs Done']] as [mode, label]}
              <button
                class="seg-btn"
                class:active={overlays.colorMode === mode}
                onclick={() => patch({ colorMode: mode as TrackColorMode })}
              >
                {label}
              </button>
            {/each}
          </div>
        {/if}
      </section>

      <section>
        <div class="row-between">
          <div class="sec-label" style="margin:0">
            Waypoints / POIs by Category
            {#if overlays.poiCategories.length > 0}
              <span class="muted">({poiCount})</span>
            {/if}
          </div>
          {#if overlays.poiCategories.length > 0}
            <button class="link-btn" onclick={clearCategories}>Clear</button>
          {/if}
        </div>
        <div class="cat-grid">
          {#each WAYPOINT_CATEGORIES as cat}
            {@const cm = resolveWaypointIcon(cat.icon, cat.id)}
            <button
              class="cat-pill"
              class:active={overlays.poiCategories.includes(cat.id)}
              onclick={() => toggleCategory(cat.id)}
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
              <span>{cat.label}</span>
            </button>
          {/each}
        </div>
        <div class="src-row">
          <label class="check-inline small">
            <input
              type="checkbox"
              checked={overlays.poiIncludeOSM}
              onchange={(e) => patch({ poiIncludeOSM: e.currentTarget.checked })}
            />
            OSM POIs
          </label>
          <label class="check-inline small">
            <input
              type="checkbox"
              checked={overlays.poiIncludeArchive}
              onchange={(e) => patch({ poiIncludeArchive: e.currentTarget.checked })}
            />
            My Saved Waypoints
          </label>
        </div>
        {#if poiNotice}
          <div class="notice small">{poiNotice}</div>
        {/if}
      </section>
    </div>
  {/if}
</div>

<style>
  .overlay-wrap {
    position: absolute;
    top: 12px;
    right: 12px;
    z-index: 25;
    display: flex;
    flex-direction: column;
    align-items: flex-end;
    gap: 8px;
  }

  .toggle-btn {
    background: var(--panel);
    box-shadow: var(--shadow);
    padding: 8px 12px;
    font-weight: 600;
  }

  .badge {
    background: var(--accent-strong);
    color: #fff;
    border-radius: 999px;
    padding: 0 6px;
    font-size: 11px;
    line-height: 17px;
  }

  .drawer {
    width: 300px;
    max-width: calc(100vw - 24px);
    max-height: calc(100vh - 90px);
    overflow-y: auto;
    background: var(--panel);
    backdrop-filter: blur(10px);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .drawer-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  section {
    border-top: 1px solid var(--border);
    padding-top: 10px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .sec-label {
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
    font-weight: 600;
  }

  .seg-row {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
  }

  .two-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 4px;
  }

  .seg-btn {
    padding: 5px 6px;
    font-size: 11.5px;
  }

  .check-row {
    display: flex;
    align-items: center;
    gap: 7px;
    cursor: pointer;
  }

  .check-inline {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    cursor: pointer;
    color: var(--muted);
  }

  .slider-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  .slider-row input[type='range'] {
    flex: 1;
  }

  .slider-row .val {
    width: 34px;
    text-align: right;
    color: var(--muted);
  }

  .slope-legend {
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: 2px;
    border-radius: 5px;
    overflow: hidden;
    text-align: center;
    font-size: 10px;
    font-weight: 700;
  }

  .slope-legend span {
    padding: 2px 0;
  }

  .grade-legend {
    display: grid;
    grid-template-columns: repeat(6, 1fr);
    gap: 2px;
    border-radius: 5px;
    overflow: hidden;
    text-align: center;
    font-size: 9.5px;
    font-weight: 700;
  }

  .grade-legend span {
    padding: 2px 0;
  }

  .cat-grid {
    display: grid;
    grid-template-columns: repeat(2, 1fr);
    gap: 5px;
  }

  .cat-pill {
    justify-content: flex-start;
    padding: 5px 7px;
    font-size: 11.5px;
  }

  .cat-pill .dot {
    width: 20px;
    height: 20px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    font-size: 10px;
    flex-shrink: 0;
  }

  .src-row {
    display: flex;
    gap: 12px;
    margin-top: 2px;
  }

  .row-between {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .link-btn {
    background: transparent;
    border: none;
    color: var(--accent);
    padding: 0 4px;
    font-size: 11px;
  }

  .notice {
    color: #fde047;
    background: rgba(250, 204, 21, 0.1);
    border: 1px solid rgba(250, 204, 21, 0.25);
    border-radius: 6px;
    padding: 5px 7px;
  }
</style>
