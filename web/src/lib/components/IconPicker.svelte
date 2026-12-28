<script lang="ts">
  import {
    WAYPOINT_ICONS,
    resolveWaypointIcon,
    type WaypointIconId,
  } from '../waypointIcons';

  interface Props {
    value: WaypointIconId;
    onchange: (icon: WaypointIconId) => void;
    compact?: boolean;
  }

  let { value, onchange, compact = false }: Props = $props();

  let open = $state(false);
  let hoveredLabel = $state('');

  const selectedMeta = $derived(resolveWaypointIcon(value));

  function pick(id: WaypointIconId) {
    onchange(id);
    open = false;
    hoveredLabel = '';
  }
</script>

<div class="icon-picker" class:compact>
  <button
    type="button"
    class="picker-trigger"
    aria-expanded={open}
    onclick={() => (open = !open)}
    title="Choose waypoint icon"
  >
    <span class="badge" style="background:{selectedMeta.color}">
      <svg
        width="13"
        height="13"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2.1"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        {@html selectedMeta.svgInner}
      </svg>
    </span>
    <span class="label ellipsis">{selectedMeta.label}</span>
    <span class="chev">{open ? '▴' : '▾'}</span>
  </button>

  {#if open}
    <div class="picker-panel" role="group" aria-label="Waypoint icons">
      <div class="icon-grid">
        {#each WAYPOINT_ICONS as item}
          <button
            type="button"
            class="icon-cell"
            class:selected={item.id === selectedMeta.id}
            style="--cell-color:{item.color}"
            title={item.label}
            aria-label={item.label}
            aria-pressed={item.id === selectedMeta.id}
            onmouseenter={() => (hoveredLabel = item.label)}
            onmouseleave={() => (hoveredLabel = '')}
            onclick={() => pick(item.id)}
          >
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.1"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              {@html item.svgInner}
            </svg>
          </button>
        {/each}
      </div>
      <div class="picker-foot small muted">
        {hoveredLabel || selectedMeta.label}
      </div>
    </div>
  {/if}
</div>

<style>
  .icon-picker {
    position: relative;
    width: 100%;
  }

  .picker-trigger {
    width: 100%;
    justify-content: flex-start;
    background: #0b1222;
    border: 1px solid var(--border);
    padding: 5px 8px;
    gap: 7px;
  }

  .picker-trigger:hover {
    background: #131f38;
    border-color: rgba(148, 163, 184, 0.45);
  }

  .badge {
    width: 21px;
    height: 21px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    flex-shrink: 0;
  }

  .label {
    flex: 1;
    text-align: left;
    font-size: 12.5px;
  }

  .ellipsis {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .chev {
    color: var(--muted);
    font-size: 11px;
    flex-shrink: 0;
  }

  .picker-panel {
    margin-top: 4px;
    background: #0b1222;
    border: 1px solid rgba(56, 189, 248, 0.35);
    border-radius: 8px;
    padding: 6px;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }

  .icon-grid {
    display: grid;
    grid-template-columns: repeat(6, 1fr);
    gap: 4px;
  }

  .icon-cell {
    width: 100%;
    aspect-ratio: 1 / 1;
    padding: 0;
    border-radius: 7px;
    background: color-mix(in srgb, var(--cell-color) 26%, #0f172a);
    border: 1px solid color-mix(in srgb, var(--cell-color) 55%, transparent);
    color: #f8fafc;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .icon-cell:hover {
    background: var(--cell-color);
    border-color: #fff;
    transform: scale(1.06);
  }

  .icon-cell.selected {
    background: var(--cell-color);
    border: 2px solid #fff;
    box-shadow: 0 0 0 2px rgba(56, 189, 248, 0.55);
  }

  .picker-foot {
    text-align: center;
    font-size: 11px;
    line-height: 1.2;
    padding-top: 1px;
  }
</style>
