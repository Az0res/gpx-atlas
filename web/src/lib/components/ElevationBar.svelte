<script lang="ts">
  import {
    ACTIVITY_OPTIONS,
    DAY_PALETTE,
    computeSegmentStats,
    formatDist,
    formatEle,
    formatSignedDist,
    formatSignedEle,
    haversineM,
    type DetailPoint,
    type TrackRole,
    type Waypoint,
  } from '../types';
  import { resolveWaypointIcon } from '../waypointIcons';

  interface Props {
    title: string;
    points: DetailPoint[];
    waypoints?: Waypoint[];
    composedSpans?: {
      startIdx: number;
      endIdx: number;
      color: string;
      role: TrackRole;
      name: string;
    }[];
    deltaBadge?: { distM: number; ascentM: number } | null;
    profileModeToggle?: {
      mode: 'composed' | 'track';
      trackName: string;
      onChange: (m: 'composed' | 'track') => void;
    } | null;
    splitMode: boolean;
    splitIndices: number[];
    hoverIndex: number | null;
    selectionRange: [number, number] | null;
    defaultCountry?: string;
    defaultActivity?: string;
    shareDir?: string;
    savingSplit?: boolean;
    onHoverIndex: (idx: number | null) => void;
    onSelectionRange: (range: [number, number] | null) => void;
    onToggleSplitMode: (on: boolean) => void;
    onUpdateSplitIndices: (indices: number[]) => void;
    onSaveSplitTrip: (payload: {
      tripName: string;
      tripDate: string;
      country: string;
      activityType: string;
      dayNames: string[];
      extraSaveDir?: string;
    }) => void;
    onShareDirChange?: (dir: string) => void;
    onClose: () => void;
  }

  let {
    title,
    points,
    waypoints = [],
    composedSpans = [],
    deltaBadge = null,
    profileModeToggle = null,
    splitMode,
    splitIndices,
    hoverIndex,
    selectionRange,
    defaultCountry = '',
    defaultActivity = 'hiking',
    shareDir = '',
    savingSplit = false,
    onHoverIndex,
    onSelectionRange,
    onToggleSplitMode,
    onUpdateSplitIndices,
    onSaveSplitTrip,
    onShareDirChange,
    onClose,
  }: Props = $props();

  let svgEl = $state<SVGSVGElement | null>(null);
  let collapsed = $state(false);
  let draggingSelection = $state(false);
  let dragStartIdx = $state<number | null>(null);
  let draggingSplitPos = $state<number | null>(null); // index inside sorted splitIndices

  let tripName = $state('');
  let tripDate = $state('');
  let tripCountry = $state('');
  let tripActivity = $state('hiking');
  let alsoSaveShare = $state(false);
  let hoveredWpt = $state<{
    name: string;
    svgInner: string;
    color: string;
    cumDistM: number;
    ele: number;
    legDistM: number;
    legAscentM: number;
    ptIdx: number;
  } | null>(null);

  $effect(() => {
    if (splitMode) {
      if (!tripName) tripName = title;
      if (!tripCountry) tripCountry = defaultCountry === '_drafts' ? '' : defaultCountry;
      tripActivity = defaultActivity || 'hiking';
    }
  });

  const W = 1000;
  const H = 132;
  const PAD_L = 44;
  const PAD_R = 12;
  const PAD_T = 12;
  const PAD_B = 22;
  const PW = W - PAD_L - PAD_R;
  const PH = H - PAD_T - PAD_B;

  const totalDist = $derived(points.length > 0 ? points[points.length - 1].cum_dist_m : 0);
  const fullStats = $derived(computeSegmentStats(points));

  const eleBounds = $derived.by(() => {
    if (!fullStats.hasEle) return { min: 0, max: 100 };
    const span = Math.max(40, fullStats.maxEleM - fullStats.minEleM);
    const pad = span * 0.1;
    return {
      min: Math.floor((fullStats.minEleM - pad) / 10) * 10,
      max: Math.ceil((fullStats.maxEleM + pad) / 10) * 10,
    };
  });

  function xForDist(d: number): number {
    if (totalDist <= 0) return PAD_L;
    return PAD_L + (d / totalDist) * PW;
  }

  function yForEle(e: number): number {
    const span = Math.max(1, eleBounds.max - eleBounds.min);
    return PAD_T + PH - ((e - eleBounds.min) / span) * PH;
  }

  // Downsample indices for ultra-crisp, fast SVG path even on 30k-point GPX tracks
  const chartIndices = $derived.by(() => {
    const n = points.length;
    if (n <= 600) return Array.from({ length: n }, (_, i) => i);
    const step = (n - 1) / 599;
    const out: number[] = [];
    for (let i = 0; i < 600; i++) out.push(Math.round(i * step));
    return out;
  });

  const sortedSplits = $derived(
    [...splitIndices].filter((i) => i > 0 && i < points.length - 1).sort((a, b) => a - b),
  );

  function buildSvgPathsForRange(start: number, end: number): {
    linePath: string;
    areaPath: string;
  } {
    const clampedStart = Math.max(0, Math.min(points.length - 1, start));
    const clampedEnd = Math.max(clampedStart, Math.min(points.length - 1, end));
    const sampled: number[] = [clampedStart];
    for (const ci of chartIndices) {
      if (ci > clampedStart && ci < clampedEnd) sampled.push(ci);
    }
    if (sampled[sampled.length - 1] !== clampedEnd) sampled.push(clampedEnd);

    const lineParts: string[] = [];
    const areaParts: string[] = [];
    const baseY = (PAD_T + PH).toFixed(1);

    let subCoords: string[] = [];
    let subX0 = '';
    let subX1 = '';
    let prevSeg: number | null = null;

    const flushSub = () => {
      if (subCoords.length >= 2) {
        const lp = `M ${subCoords.join(' L ')}`;
        lineParts.push(lp);
        areaParts.push(`${lp} L ${subX1},${baseY} L ${subX0},${baseY} Z`);
      }
      subCoords = [];
    };

    for (const idx of sampled) {
      const p = points[idx];
      const segId = p.seg_idx ?? 0;
      const xStr = xForDist(p.cum_dist_m).toFixed(1);
      const yStr = yForEle(p.has_ele ? p.ele : eleBounds.min).toFixed(1);
      if (prevSeg !== null && segId !== prevSeg) {
        flushSub();
      }
      if (subCoords.length === 0) subX0 = xStr;
      subX1 = xStr;
      subCoords.push(`${xStr},${yStr}`);
      prevSeg = segId;
    }
    flushSub();

    return {
      linePath: lineParts.join(' '),
      areaPath: areaParts.join(' '),
    };
  }

  // Per-day segment paths & live stats
  const daySegments = $derived.by(() => {
    if (points.length < 2) return [];
    const cuts = [...sortedSplits, points.length - 1];
    const segs: {
      dayNum: number;
      startIdx: number;
      endIdx: number;
      color: string;
      stats: ReturnType<typeof computeSegmentStats>;
      startEle: number;
      endEle: number;
      linePath: string;
      areaPath: string;
    }[] = [];

    let start = 0;
    cuts.forEach((end, i) => {
      const slice = points.slice(start, end + 1);
      const st = computeSegmentStats(slice);
      const color = sortedSplits.length > 0 ? DAY_PALETTE[i % DAY_PALETTE.length] : '#38bdf8';
      const { linePath, areaPath } = buildSvgPathsForRange(start, end);

      segs.push({
        dayNum: i + 1,
        startIdx: start,
        endIdx: end,
        color,
        stats: st,
        startEle: points[start].ele,
        endEle: points[end].ele,
        linePath,
        areaPath,
      });
      start = end;
    });
    return segs;
  });

  // Render segments: color-coded composed route spans (blue main / green shortcut / orange alt / red bailout) when not splitting days
  const chartRenderSegments = $derived.by(() => {
    if (points.length < 2) return [];
    if (sortedSplits.length === 0 && composedSpans.length > 0) {
      return composedSpans
        .map((sp) => {
          const { linePath, areaPath } = buildSvgPathsForRange(sp.startIdx, sp.endIdx);
          return {
            color: sp.color,
            role: sp.role,
            name: sp.name,
            linePath,
            areaPath,
          };
        })
        .filter((s) => Boolean(s.linePath));
    }
    return daySegments.map((s) => ({
      color: s.color,
      role: 'main' as TrackRole,
      name: `Day ${s.dayNum}`,
      linePath: s.linePath,
      areaPath: s.areaPath,
    }));
  });

  const hoverSpan = $derived.by(() => {
    if (hoverIndex === null || composedSpans.length === 0) return null;
    const match = composedSpans.find(
      (sp) => sp.role !== 'main' && hoverIndex >= sp.startIdx && hoverIndex <= sp.endIdx,
    );
    return match ?? null;
  });

  const selectionStats = $derived.by(() => {
    if (!selectionRange || points.length < 2) return null;
    const lo = Math.max(0, Math.min(selectionRange[0], selectionRange[1]));
    const hi = Math.min(points.length - 1, Math.max(selectionRange[0], selectionRange[1]));
    if (hi <= lo) return null;
    const slice = points.slice(lo, hi + 1);
    const st = computeSegmentStats(slice);
    const netEle = slice[slice.length - 1].ele - slice[0].ele;
    const avgGrade = st.distanceM > 1 ? (netEle / st.distanceM) * 100 : 0;
    let maxGrade = 0;
    for (const p of slice) {
      if (Math.abs(p.grade_pct) > Math.abs(maxGrade)) maxGrade = p.grade_pct;
    }
    return { ...st, avgGrade, maxGrade, lo, hi };
  });

  function indexFromClientX(clientX: number): number {
    if (!svgEl || points.length < 2 || totalDist <= 0) return 0;
    const rect = svgEl.getBoundingClientRect();
    const svgX = ((clientX - rect.left) / rect.width) * W;
    const frac = Math.max(0, Math.min(1, (svgX - PAD_L) / PW));
    const targetDist = frac * totalDist;

    // Binary search cumulative distance
    let lo = 0;
    let hi = points.length - 1;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (points[mid].cum_dist_m < targetDist) lo = mid + 1;
      else hi = mid;
    }
    return lo;
  }

  function handlePointerDown(e: PointerEvent) {
    if (points.length < 2) return;
    const idx = indexFromClientX(e.clientX);

    if (splitMode) {
      // Check if grabbing near an existing split handle
      const rect = svgEl!.getBoundingClientRect();
      const svgX = ((e.clientX - rect.left) / rect.width) * W;
      for (let i = 0; i < sortedSplits.length; i++) {
        const sx = xForDist(points[sortedSplits[i]].cum_dist_m);
        if (Math.abs(sx - svgX) < 16) {
          draggingSplitPos = i;
          (e.currentTarget as Element).setPointerCapture(e.pointerId);
          return;
        }
      }
      // Otherwise add a new split marker at this position
      if (idx > 0 && idx < points.length - 1) {
        onUpdateSplitIndices([...sortedSplits, idx].sort((a, b) => a - b));
      }
      return;
    }

    draggingSelection = true;
    dragStartIdx = idx;
    onSelectionRange(null);
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }

  function handlePointerMove(e: PointerEvent) {
    if (points.length < 2) return;
    const idx = indexFromClientX(e.clientX);
    onHoverIndex(idx);

    if (draggingSplitPos !== null) {
      const clamped = Math.max(1, Math.min(points.length - 2, idx));
      const next = [...sortedSplits];
      next[draggingSplitPos] = clamped;
      next.sort((a, b) => a - b);
      onUpdateSplitIndices(next);
      return;
    }

    if (draggingSelection && dragStartIdx !== null) {
      if (Math.abs(idx - dragStartIdx) >= 2) {
        onSelectionRange([dragStartIdx, idx]);
      }
    }
  }

  function handlePointerUp() {
    draggingSelection = false;
    draggingSplitPos = null;
  }

  function handlePointerLeave() {
    if (!draggingSelection && draggingSplitPos === null) {
      onHoverIndex(null);
    }
  }

  function removeSplit(idx: number) {
    onUpdateSplitIndices(sortedSplits.filter((s) => s !== idx));
  }

  function autoSplitEvenly(numDays: number) {
    if (points.length < 4 || numDays < 2) {
      onUpdateSplitIndices([]);
      return;
    }
    const cuts: number[] = [];
    for (let d = 1; d < numDays; d++) {
      const target = (totalDist * d) / numDays;
      let lo = 1;
      let hi = points.length - 2;
      while (lo < hi) {
        const mid = (lo + hi) >> 1;
        if (points[mid].cum_dist_m < target) lo = mid + 1;
        else hi = mid;
      }
      cuts.push(lo);
    }
    onUpdateSplitIndices(cuts);
  }

  function submitSplitTrip() {
    const names = daySegments.map((d) => `Day ${d.dayNum}`);
    onSaveSplitTrip({
      tripName: tripName.trim() || title || 'Multi-Day Trip',
      tripDate: tripDate.trim(),
      country: tripCountry.trim(),
      activityType: tripActivity,
      dayNames: names,
      extraSaveDir: alsoSaveShare ? shareDir.trim() : '',
    });
  }

  const hoverPt = $derived(
    hoverIndex !== null && hoverIndex >= 0 && hoverIndex < points.length ? points[hoverIndex] : null,
  );

  // Project trip/track waypoints onto their nearest point along the elevation profile
  const projectedWaypoints = $derived.by(() => {
    if (points.length < 2 || waypoints.length === 0) return [];
    const stride = points.length > 1500 ? Math.floor(points.length / 750) : 1;
    const raw: {
      w: Waypoint;
      ptIdx: number;
      distToTrackM: number;
      cumDistM: number;
      ele: number;
      color: string;
      svgInner: string;
    }[] = [];

    for (const w of waypoints) {
      let bestIdx = -1;
      let bestD = Infinity;
      for (let i = 0; i < points.length; i += stride) {
        const d = haversineM(w.lat, w.lon, points[i].lat, points[i].lon);
        if (d < bestD) {
          bestD = d;
          bestIdx = i;
        }
      }
      // Refine around coarse match
      if (bestIdx >= 0 && stride > 1) {
        const lo = Math.max(0, bestIdx - stride);
        const hi = Math.min(points.length - 1, bestIdx + stride);
        for (let i = lo; i <= hi; i++) {
          const d = haversineM(w.lat, w.lon, points[i].lat, points[i].lon);
          if (d < bestD) {
            bestD = d;
            bestIdx = i;
          }
        }
      }
      if (bestIdx < 0 || bestD > 2500) continue;
      const meta = resolveWaypointIcon(w.icon, w.category);
      const pt = points[bestIdx];
      raw.push({
        w,
        ptIdx: bestIdx,
        distToTrackM: bestD,
        cumDistM: pt.cum_dist_m,
        ele: pt.has_ele ? pt.ele : w.has_ele ? w.ele : eleBounds.min,
        color: meta.color,
        svgInner: meta.svgInner,
      });
    }

    raw.sort((a, b) => a.ptIdx - b.ptIdx);

    return raw.map((item, i) => {
      const prevIdx = i === 0 ? 0 : raw[i - 1].ptIdx;
      const legSlice = points.slice(prevIdx, item.ptIdx + 1);
      const legStats = computeSegmentStats(legSlice);
      return {
        ...item,
        name: item.w.name || item.w.category,
        legDistM: legStats.distanceM,
        legAscentM: legStats.ascentM,
      };
    });
  });
</script>

{#if points.length >= 2}
  <div class="ele-dock" class:collapsed>
    <div class="ele-header">
      <div class="title-group">
        <strong class="track-title" title={title}>{title}</strong>
        <span class="stat-pill">{formatDist(fullStats.distanceM)}</span>
        {#if deltaBadge}
          <span
            class="delta-pill"
            class:delta-shorter={deltaBadge.distM < -50}
            class:delta-longer={deltaBadge.distM > 50}
            title="Net change vs Main route"
          >
            {formatSignedDist(deltaBadge.distM)}{Math.abs(deltaBadge.ascentM) >= 5
              ? ` · ${formatSignedEle(deltaBadge.ascentM)}`
              : ''}
          </span>
        {/if}
        {#if fullStats.hasEle}
          <span class="stat-pill up">+{formatEle(fullStats.ascentM)}</span>
          <span class="stat-pill down">-{formatEle(fullStats.descentM)}</span>
          <span class="muted small hide-sm">
            {formatEle(fullStats.minEleM)}–{formatEle(fullStats.maxEleM)}
          </span>
        {/if}

        {#if profileModeToggle}
          <div class="seg-toggle" role="group" aria-label="Elevation profile scope">
            <button
              class="small"
              class:active={profileModeToggle.mode === 'composed'}
              onclick={() => profileModeToggle.onChange('composed')}
            >
              Whole Route
            </button>
            <button
              class="small"
              class:active={profileModeToggle.mode === 'track'}
              onclick={() => profileModeToggle.onChange('track')}
              title="Show elevation of {profileModeToggle.trackName} only"
            >
              Track
            </button>
          </div>
        {/if}

        {#if hoveredWpt}
          <span class="wpt-pill small" style="border-color:{hoveredWpt.color}">
            <span class="wpt-mini-badge" style="background:{hoveredWpt.color}">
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
                {@html hoveredWpt.svgInner}
              </svg>
            </span>
            <strong>{hoveredWpt.name}</strong> @ {formatDist(hoveredWpt.cumDistM)}
            ({formatEle(hoveredWpt.ele)}) · leg {formatDist(hoveredWpt.legDistM)} / +{formatEle(
              hoveredWpt.legAscentM,
            )}
          </span>
        {:else if selectionStats}
          <span class="sel-pill">
            Selection: {formatDist(selectionStats.distanceM)} · +{formatEle(selectionStats.ascentM)}
            / -{formatEle(selectionStats.descentM)} · avg {selectionStats.avgGrade.toFixed(1)}%
            (max {selectionStats.maxGrade.toFixed(0)}%)
            <button class="x-mini" onclick={() => onSelectionRange(null)}>✕</button>
          </span>
        {:else if hoverPt}
          <span class="hover-pill small">
            {#if hoverSpan}
              <span class="span-tag" style="border-color:{hoverSpan.color};color:{hoverSpan.color}">
                {hoverSpan.name}
              </span>
            {/if}
            {formatDist(hoverPt.cum_dist_m)} · {hoverPt.has_ele ? formatEle(hoverPt.ele) : '—'} ·
            {hoverPt.grade_pct >= 0 ? '+' : ''}{hoverPt.grade_pct.toFixed(1)}%
          </span>
        {/if}
      </div>

      <div class="actions">
        <button
          class:active={splitMode}
          onclick={() => onToggleSplitMode(!splitMode)}
          title="Split route into multi-day stages with live per-day stats"
        >
          ✂ {splitMode ? 'Splitting Days' : 'Split into Days'}
        </button>
        <button class="icon-btn" onclick={() => (collapsed = !collapsed)} title="Collapse chart">
          {collapsed ? '▲' : '▼'}
        </button>
        <button
          class="icon-btn"
          onclick={onClose}
          title="Hide elevation profile (keeps track selected)"
        >
          ✕
        </button>
      </div>
    </div>

    {#if !collapsed}
      {#if splitMode}
        <div class="split-bar">
          <div class="day-cards">
            {#each daySegments as seg, i}
              <div class="day-card" style="border-left: 4px solid {seg.color}">
                <div class="day-card-top">
                  <strong>Day {seg.dayNum}</strong>
                  {#if i > 0}
                    <button
                      class="x-mini"
                      onclick={() => removeSplit(seg.startIdx)}
                      title="Merge back into previous day"
                    >
                      ✕
                    </button>
                  {/if}
                </div>
                <div class="day-card-stats">
                  <span>{formatDist(seg.stats.distanceM)}</span>
                  <span class="up">+{formatEle(seg.stats.ascentM)}</span>
                  <span class="down">-{formatEle(seg.stats.descentM)}</span>
                </div>
                {#if seg.stats.hasEle}
                  <div class="muted" style="font-size:10.5px">
                    {formatEle(seg.startEle)} → {formatEle(seg.endEle)}
                  </div>
                {/if}
              </div>
            {/each}
          </div>

          <div class="split-controls">
            <div class="quick-split">
              <span class="small muted">Click chart or map to split · Drag yellow handles:</span>
              <button class="small" onclick={() => autoSplitEvenly(2)}>2d</button>
              <button class="small" onclick={() => autoSplitEvenly(3)}>3d</button>
              <button class="small" onclick={() => autoSplitEvenly(4)}>4d</button>
              {#if sortedSplits.length > 0}
                <button class="small" onclick={() => onUpdateSplitIndices([])}>Reset</button>
              {/if}
            </div>

            <div class="split-save-row">
              <input
                type="text"
                placeholder="Project name (e.g. Karwendel Traverse)"
                bind:value={tripName}
              />
              <input
                type="text"
                style="max-width:130px"
                placeholder="YYYY-MM-DD / MM"
                title="Optional trip date (YYYY-MM-DD or YYYY-MM)"
                bind:value={tripDate}
              />
              <input
                type="text"
                style="max-width:120px"
                placeholder="Country (auto)"
                bind:value={tripCountry}
              />
              <select style="max-width:135px" bind:value={tripActivity}>
                {#each ACTIVITY_OPTIONS as a}
                  <option value={a.id}>{a.label}</option>
                {/each}
              </select>
              <button class="success" disabled={savingSplit} onclick={submitSplitTrip}>
                {savingSplit ? 'Saving…' : `Save ${daySegments.length}-Day Project`}
              </button>
            </div>
            <div class="split-share-row small">
              <label class="check-inline">
                <input type="checkbox" bind:checked={alsoSaveShare} />
                Also copy GPX files to share folder:
              </label>
              {#if alsoSaveShare}
                <input
                  type="text"
                  style="max-width:280px"
                  placeholder="/path/to/share/folder"
                  value={shareDir}
                  oninput={(e) => onShareDirChange?.(e.currentTarget.value)}
                />
              {/if}
            </div>
          </div>
        </div>
      {/if}

      <div class="chart-wrap">
        <svg
          bind:this={svgEl}
          role="application"
          aria-label="Interactive elevation profile and multi-day splitter"
          viewBox="0 0 {W} {H}"
          preserveAspectRatio="none"
          class="ele-svg"
          onpointerdown={handlePointerDown}
          onpointermove={handlePointerMove}
          onpointerup={handlePointerUp}
          onpointerleave={handlePointerLeave}
        >
          <!-- Horizontal elevation gridlines -->
          {#each [0, 0.5, 1] as frac}
            {@const gy = PAD_T + PH * (1 - frac)}
            {@const gEle = eleBounds.min + (eleBounds.max - eleBounds.min) * frac}
            <line
              x1={PAD_L}
              x2={W - PAD_R}
              y1={gy}
              y2={gy}
              stroke="rgba(148,163,184,0.16)"
              stroke-width="1"
            />
            <text x={PAD_L - 6} y={gy + 3} text-anchor="end" fill="#94a3b8" font-size="10">
              {Math.round(gEle)}m
            </text>
          {/each}

          <!-- Distance tick labels -->
          {#each [0, 0.25, 0.5, 0.75, 1] as frac}
            {@const gx = PAD_L + PW * frac}
            <text x={gx} y={H - 5} text-anchor="middle" fill="#94a3b8" font-size="10">
              {formatDist(totalDist * frac)}
            </text>
          {/each}

          <!-- Colored elevation fills & lines per composed span or day segment -->
          {#each chartRenderSegments as seg}
            <path d={seg.areaPath} fill={seg.color} fill-opacity="0.24" />
            <path d={seg.linePath} fill="none" stroke={seg.color} stroke-width="2.3" />
          {/each}

          <!-- Drag-selection overlay -->
          {#if selectionStats}
            {@const sx1 = xForDist(points[selectionStats.lo].cum_dist_m)}
            {@const sx2 = xForDist(points[selectionStats.hi].cum_dist_m)}
            <rect
              x={sx1}
              y={PAD_T}
              width={Math.max(2, sx2 - sx1)}
              height={PH}
              fill="rgba(253, 224, 71, 0.22)"
              stroke="#fde047"
              stroke-width="1"
            />
          {/if}

          <!-- Split divider handles -->
          {#each sortedSplits as spIdx, i}
            {@const sx = xForDist(points[spIdx].cum_dist_m)}
            <line
              x1={sx}
              x2={sx}
              y1={PAD_T - 2}
              y2={PAD_T + PH}
              stroke="#fde047"
              stroke-width="2.5"
              stroke-dasharray="4,2"
            />
            <circle cx={sx} cy={PAD_T + 8} r="7" fill="#0f172a" stroke="#fde047" stroke-width="2" />
            <text x={sx} y={PAD_T + 11.5} text-anchor="middle" fill="#fde047" font-size="9" font-weight="700">
              {i + 1}
            </text>
          {/each}

          <!-- Projected waypoints along the elevation profile -->
          {#each projectedWaypoints as pw}
            {@const wx = xForDist(pw.cumDistM)}
            {@const wy = yForEle(pw.ele)}
            {@const cy = Math.max(PAD_T + 9, wy - 9)}
            <g
              class="wpt-pin-g"
              role="button"
              tabindex="0"
              aria-label={pw.name}
              onpointerenter={() => {
                hoveredWpt = pw;
                onHoverIndex(pw.ptIdx);
              }}
              onpointerleave={() => {
                hoveredWpt = null;
              }}
              onpointerdown={(e) => {
                e.stopPropagation();
                if (splitMode && pw.ptIdx > 0 && pw.ptIdx < points.length - 1) {
                  onUpdateSplitIndices([...sortedSplits, pw.ptIdx].sort((a, b) => a - b));
                } else {
                  onHoverIndex(pw.ptIdx);
                }
              }}
            >
              <line
                x1={wx}
                x2={wx}
                y1={wy}
                y2={PAD_T + PH}
                stroke={pw.color}
                stroke-width="1.2"
                stroke-dasharray="2,2"
                opacity="0.85"
              />
              <circle cx={wx} cy={cy} r="9" fill={pw.color} stroke="#fff" stroke-width="1.5" />
              <svg
                x={wx - 5.5}
                y={cy - 5.5}
                width="11"
                height="11"
                viewBox="0 0 24 24"
                fill="none"
                stroke="#fff"
                stroke-width="2.2"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                {@html pw.svgInner}
              </svg>
            </g>
          {/each}

          <!-- Hover hairline -->
          {#if hoverPt}
            {@const hx = xForDist(hoverPt.cum_dist_m)}
            {@const hy = yForEle(hoverPt.has_ele ? hoverPt.ele : eleBounds.min)}
            <line
              x1={hx}
              x2={hx}
              y1={PAD_T}
              y2={PAD_T + PH}
              stroke="#fde047"
              stroke-width="1.2"
            />
            <circle cx={hx} cy={hy} r="4.5" fill="#fde047" stroke="#0f172a" stroke-width="1.5" />
          {/if}
        </svg>
      </div>
    {/if}
  </div>
{/if}

<style>
  .ele-dock {
    position: absolute;
    left: 360px;
    right: 12px;
    bottom: 12px;
    z-index: 20;
    background: var(--panel);
    backdrop-filter: blur(10px);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .ele-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 7px 10px;
    border-bottom: 1px solid var(--border);
    flex-wrap: wrap;
  }

  .title-group {
    display: flex;
    align-items: center;
    gap: 7px;
    flex-wrap: wrap;
    min-width: 0;
  }

  .track-title {
    max-width: 210px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .stat-pill {
    background: rgba(148, 163, 184, 0.14);
    border-radius: 6px;
    padding: 2px 6px;
    font-size: 11.5px;
    font-weight: 600;
  }

  .delta-pill {
    border-radius: 6px;
    padding: 2px 6px;
    font-size: 11px;
    font-weight: 700;
    background: rgba(148, 163, 184, 0.16);
    border: 1px solid rgba(148, 163, 184, 0.35);
    color: #e2e8f0;
  }

  .delta-pill.delta-shorter {
    background: rgba(34, 197, 94, 0.16);
    border-color: rgba(34, 197, 94, 0.45);
    color: #86efac;
  }

  .delta-pill.delta-longer {
    background: rgba(249, 115, 22, 0.16);
    border-color: rgba(249, 115, 22, 0.45);
    color: #fdba74;
  }

  .seg-toggle {
    display: inline-flex;
    gap: 2px;
    background: #0b1222;
    border: 1px solid var(--border);
    border-radius: 7px;
    padding: 2px;
  }

  .seg-toggle button {
    border: none;
    background: transparent;
    padding: 2px 7px;
    font-size: 11px;
    border-radius: 5px;
  }

  .seg-toggle button.active {
    background: rgba(56, 189, 248, 0.22);
    color: #e0f2fe;
  }

  .span-tag {
    display: inline-block;
    border: 1px solid;
    border-radius: 4px;
    padding: 0 5px;
    margin-right: 4px;
    font-size: 10.5px;
    font-weight: 700;
  }

  .up {
    color: #4ade80;
  }

  .down {
    color: #fb923c;
  }

  .hover-pill {
    color: #fde047;
    font-weight: 600;
  }

  .wpt-pill {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    background: rgba(15, 23, 42, 0.85);
    border: 1px solid var(--accent);
    border-radius: 6px;
    padding: 2px 7px;
    color: #f8fafc;
  }

  .wpt-mini-badge {
    width: 16px;
    height: 16px;
    border-radius: 999px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: #fff;
    flex-shrink: 0;
  }

  .wpt-pin-g {
    cursor: pointer;
  }

  .sel-pill {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    background: rgba(253, 224, 71, 0.16);
    border: 1px solid rgba(253, 224, 71, 0.45);
    color: #fef08a;
    border-radius: 6px;
    padding: 2px 7px;
    font-size: 11.5px;
    font-weight: 600;
  }

  .actions {
    display: flex;
    align-items: center;
    gap: 5px;
  }

  .split-bar {
    padding: 8px 10px;
    border-bottom: 1px solid var(--border);
    display: flex;
    flex-direction: column;
    gap: 8px;
    background: rgba(15, 23, 42, 0.65);
  }

  .day-cards {
    display: flex;
    gap: 6px;
    overflow-x: auto;
    padding-bottom: 2px;
  }

  .day-card {
    flex: 0 0 auto;
    min-width: 128px;
    background: var(--panel-2);
    border: 1px solid var(--border);
    border-radius: 7px;
    padding: 5px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .day-card-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    font-size: 11.5px;
  }

  .day-card-stats {
    display: flex;
    gap: 6px;
    font-size: 11.5px;
    font-weight: 600;
  }

  .split-controls {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .quick-split {
    display: flex;
    align-items: center;
    gap: 5px;
    flex-wrap: wrap;
  }

  .split-save-row {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
    align-items: center;
  }

  .split-save-row input:first-child {
    flex: 1;
    min-width: 160px;
  }

  .split-share-row {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    color: var(--muted);
  }

  .check-inline {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    cursor: pointer;
  }

  .chart-wrap {
    width: 100%;
    height: 126px;
    padding: 2px 4px;
    touch-action: none;
  }

  .ele-svg {
    width: 100%;
    height: 100%;
    display: block;
    cursor: crosshair;
    user-select: none;
  }

  .x-mini {
    background: transparent;
    border: none;
    padding: 0 3px;
    color: var(--muted);
    font-size: 11px;
  }

  .x-mini:hover {
    color: #fff;
    background: transparent;
  }

  @media (max-width: 900px) {
    .ele-dock {
      left: 8px;
      right: 8px;
      bottom: 8px;
    }
    .hide-sm {
      display: none;
    }
  }
</style>
