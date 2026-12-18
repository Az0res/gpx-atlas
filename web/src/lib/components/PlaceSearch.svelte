<script lang="ts">
  import { api } from '../api';
  import type { GeocodeResult } from '../types';

  interface Props {
    mapCenter: [number, number] | null; // [lon, lat]
    sidebarOpen?: boolean;
    onSelectPlace: (place: GeocodeResult) => void;
  }

  let { mapCenter, sidebarOpen = true, onSelectPlace }: Props = $props();

  let query = $state('');
  let results = $state<GeocodeResult[]>([]);
  let loading = $state(false);
  let open = $state(false);
  let activeIdx = $state(-1);
  let timer: ReturnType<typeof setTimeout> | null = null;

  function scheduleSearch(val: string) {
    query = val;
    activeIdx = -1;
    if (timer) clearTimeout(timer);
    if (val.trim().length < 2) {
      results = [];
      open = false;
      loading = false;
      return;
    }
    loading = true;
    timer = setTimeout(async () => {
      try {
        const res = await api.geocode(
          val.trim(),
          mapCenter ? mapCenter[1] : undefined,
          mapCenter ? mapCenter[0] : undefined,
        );
        results = res;
        open = true;
      } catch {
        results = [];
      } finally {
        loading = false;
      }
    }, 260);
  }

  function pick(p: GeocodeResult) {
    query = p.name;
    open = false;
    onSelectPlace(p);
  }

  function clear() {
    query = '';
    results = [];
    open = false;
    activeIdx = -1;
  }

  function handleKeyDown(e: KeyboardEvent) {
    if (!open || results.length === 0) {
      if (e.key === 'Escape') open = false;
      return;
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      activeIdx = (activeIdx + 1) % results.length;
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      activeIdx = (activeIdx - 1 + results.length) % results.length;
    } else if (e.key === 'Enter') {
      e.preventDefault();
      pick(results[activeIdx >= 0 ? activeIdx : 0]);
    } else if (e.key === 'Escape') {
      open = false;
    }
  }
</script>

<div class="search-wrap" class:shifted={!sidebarOpen}>
  <div class="search-box">
    <span class="search-icon">🔍</span>
    <input
      type="text"
      placeholder="Search place, town, peak, hut…"
      value={query}
      oninput={(e) => scheduleSearch(e.currentTarget.value)}
      onfocus={() => {
        if (results.length > 0) open = true;
      }}
      onkeydown={handleKeyDown}
    />
    {#if loading}
      <span class="muted small">…</span>
    {:else if query}
      <button class="clear-btn" onclick={clear} title="Clear search">✕</button>
    {/if}
  </div>

  {#if open}
    <div class="results-menu">
      {#if results.length === 0}
        <div class="empty-res small muted">No places found</div>
      {:else}
        {#each results as r, i}
          <button
            class="res-item"
            class:highlighted={i === activeIdx}
            onclick={() => pick(r)}
          >
            <div class="res-top">
              <strong class="ellipsis">{r.name}</strong>
              {#if r.type}
                <span class="chip">{r.type.replaceAll('_', ' ')}</span>
              {/if}
            </div>
            {#if r.label}
              <div class="small muted ellipsis">{r.label}</div>
            {/if}
          </button>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<style>
  .search-wrap {
    position: absolute;
    top: 12px;
    left: 360px;
    z-index: 24;
    width: 310px;
    max-width: calc(100vw - 140px);
    display: flex;
    flex-direction: column;
    gap: 5px;
    transition: left 0.15s ease;
  }

  .search-wrap.shifted {
    left: 124px;
  }

  .search-box {
    display: flex;
    align-items: center;
    gap: 6px;
    background: var(--panel);
    backdrop-filter: blur(10px);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 4px 10px;
    box-shadow: var(--shadow);
  }

  .search-icon {
    font-size: 13px;
    opacity: 0.8;
  }

  .search-box input {
    border: none;
    background: transparent;
    padding: 4px 2px;
    font-size: 13px;
  }

  .search-box input:focus {
    border: none;
  }

  .clear-btn {
    border: none;
    background: transparent;
    color: var(--muted);
    padding: 2px 5px;
    font-size: 12px;
  }

  .results-menu {
    background: var(--panel);
    backdrop-filter: blur(10px);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    overflow: hidden;
    display: flex;
    flex-direction: column;
    max-height: 290px;
    overflow-y: auto;
  }

  .res-item {
    border: none;
    border-bottom: 1px solid var(--border);
    border-radius: 0;
    background: transparent;
    flex-direction: column;
    align-items: flex-start;
    padding: 7px 10px;
    gap: 2px;
    width: 100%;
    text-align: left;
  }

  .res-item:last-child {
    border-bottom: none;
  }

  .res-item:hover,
  .res-item.highlighted {
    background: rgba(56, 189, 248, 0.16);
  }

  .res-top {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .ellipsis {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .empty-res {
    padding: 10px;
    text-align: center;
  }

  @media (max-width: 900px) {
    .search-wrap {
      left: 118px;
      right: 98px;
      width: auto;
      max-width: none;
    }
  }
</style>
