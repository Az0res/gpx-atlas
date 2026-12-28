<script lang="ts">
  import { untrack } from 'svelte';
  import IconPicker from './IconPicker.svelte';
  import NearbyPOIDropdown from './NearbyPOIDropdown.svelte';
  import {
    formatDist,
    formatEle,
    type POI,
    type WaypointCategory,
    type WaypointIconId,
  } from '../types';
  import { categoryForIcon, resolveWaypointIcon } from '../waypointIcons';

  interface Props {
    mode: 'create' | 'edit';
    initialLat: number;
    initialLon: number;
    initialEle?: number;
    initialHasEle?: boolean;
    initialName?: string;
    initialDesc?: string;
    initialIcon?: WaypointIconId;
    excludeWptId?: number;
    targetLabel?: string;
    onPreviewChange?: (lat: number, lon: number, icon: WaypointIconId, name: string) => void;
    onSave: (data: {
      name: string;
      desc: string;
      icon: WaypointIconId;
      category: WaypointCategory;
      lat: number;
      lon: number;
      ele?: number;
      has_ele?: boolean;
    }) => void;
    onDelete?: () => void;
    onCancel: () => void;
  }

  let {
    mode,
    initialLat,
    initialLon,
    initialEle = 0,
    initialHasEle = false,
    initialName = '',
    initialDesc = '',
    initialIcon = 'camp',
    excludeWptId = 0,
    targetLabel = '',
    onPreviewChange,
    onSave,
    onDelete,
    onCancel,
  }: Props = $props();

  let name = $state(untrack(() => initialName));
  let desc = $state(untrack(() => initialDesc));
  let icon = $state<WaypointIconId>(untrack(() => resolveWaypointIcon(initialIcon).id));
  let lat = $state(untrack(() => initialLat));
  let lon = $state(untrack(() => initialLon));
  let ele = $state(untrack(() => initialEle));
  let hasEle = $state(untrack(() => initialHasEle));
  let snappedPoi = $state<POI | null>(null);

  const autoOpenNearby = $derived(mode === 'create' || !initialName.trim());

  function handlePickPOI(p: POI) {
    const resolved = resolveWaypointIcon(p.icon, p.category);
    name = p.name;
    icon = resolved.id;
    lat = p.lat;
    lon = p.lon;
    if (p.has_ele && p.ele !== undefined) {
      ele = p.ele;
      hasEle = true;
    } else {
      ele = 0;
      hasEle = false;
    }
    if (!desc.trim() && p.desc) {
      desc = p.desc;
    }
    snappedPoi = p;
    onPreviewChange?.(lat, lon, icon, name);
  }

  function handleUnsnap() {
    lat = initialLat;
    lon = initialLon;
    ele = initialEle;
    hasEle = initialHasEle;
    snappedPoi = null;
    onPreviewChange?.(lat, lon, icon, name);
  }

  function handleIconChange(next: WaypointIconId) {
    icon = next;
    onPreviewChange?.(lat, lon, icon, name);
  }

  function submit() {
    const meta = resolveWaypointIcon(icon);
    const finalName = name.trim() || (mode === 'create' ? meta.label : '');
    onSave({
      name: finalName,
      desc: desc.trim(),
      icon: meta.id,
      category: categoryForIcon(meta.id),
      lat,
      lon,
      ele: hasEle ? ele : undefined,
      has_ele: hasEle ? true : undefined,
    });
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      submit();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      onCancel();
    }
  }
</script>

<div class="wpt-popup">
  <div class="pop-head">
    <span>
      {#if mode === 'create'}
        Add Waypoint{targetLabel ? ` · ${targetLabel}` : ''}
      {:else}
        Edit Waypoint{hasEle ? ` · ${formatEle(ele)}` : ''}
      {/if}
    </span>
  </div>

  <NearbyPOIDropdown
    lat={initialLat}
    lon={initialLon}
    {excludeWptId}
    autoOpen={autoOpenNearby}
    selectedPoiId={snappedPoi?.id ?? null}
    onSelect={handlePickPOI}
  />

  {#if snappedPoi}
    <div class="snap-row small">
      <span>
        Snapped to POI{snappedPoi.distance_m !== undefined ? ` (${formatDist(snappedPoi.distance_m)})` : ''}
      </span>
      <button type="button" class="unsnap-btn" onclick={handleUnsnap}>Keep original pos</button>
    </div>
  {/if}

  <input
    type="text"
    placeholder="Waypoint name"
    bind:value={name}
    oninput={() => onPreviewChange?.(lat, lon, icon, name)}
    onkeydown={handleKeydown}
  />

  <IconPicker value={icon} onchange={handleIconChange} compact />

  <input
    type="text"
    placeholder="Optional note"
    bind:value={desc}
    onkeydown={handleKeydown}
  />

  <div class="btn-row">
    <button type="button" class="primary" style="flex:1" onclick={submit}>
      {mode === 'create' ? 'Add Waypoint' : 'Save'}
    </button>
    {#if mode === 'edit' && onDelete}
      <button type="button" class="danger" onclick={onDelete}>Remove</button>
    {:else}
      <button type="button" onclick={onCancel}>Cancel</button>
    {/if}
  </div>
</div>

<style>
  .wpt-popup {
    display: flex;
    flex-direction: column;
    gap: 7px;
    width: 248px;
  }

  .pop-head {
    font-size: 11px;
    color: var(--muted);
    font-weight: 600;
    padding-right: 16px;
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

  .unsnap-btn {
    border: none;
    background: transparent;
    color: #bae6fd;
    padding: 0;
    font-size: 10.5px;
    text-decoration: underline;
  }

  .unsnap-btn:hover {
    background: transparent;
    color: #fff;
  }

  .btn-row {
    display: flex;
    gap: 6px;
  }
</style>
