import maplibregl from 'maplibre-gl';
import SlopeWorker from './slopeWorker?worker';
import type { TerrainTileMode } from './slopeWorker';

let registered = false;

const MAX_CACHE = 180;
const tileCache = new Map<string, ArrayBuffer>();

function cacheGet(key: string): ArrayBuffer | undefined {
  const hit = tileCache.get(key);
  if (!hit) return undefined;
  // Refresh LRU order
  tileCache.delete(key);
  tileCache.set(key, hit);
  return hit;
}

function cacheSet(key: string, buf: ArrayBuffer): void {
  if (tileCache.size >= MAX_CACHE) {
    const oldest = tileCache.keys().next().value;
    if (oldest) tileCache.delete(oldest);
  }
  tileCache.set(key, buf);
}

// Pool of Web Workers for parallel off-main-thread DEM terrain tile rendering
const POOL_SIZE = Math.min(4, Math.max(2, (navigator.hardwareConcurrency || 4) >> 1));
let workers: Worker[] = [];
let rrIdx = 0;
let jobSeq = 1;
const pending = new Map<
  number,
  { resolve: (buf: ArrayBuffer) => void; reject: (err: Error) => void }
>();

function ensureWorkers(): boolean {
  if (typeof Worker === 'undefined' || typeof OffscreenCanvas === 'undefined') {
    return false;
  }
  if (workers.length > 0) return true;
  for (let i = 0; i < POOL_SIZE; i++) {
    const w = new SlopeWorker();
    w.onmessage = (ev: MessageEvent<{ id: number; data?: ArrayBuffer; error?: string }>) => {
      const p = pending.get(ev.data.id);
      if (!p) return;
      pending.delete(ev.data.id);
      if (ev.data.error || !ev.data.data) {
        p.reject(new Error(ev.data.error || 'terrain tile worker error'));
      } else {
        p.resolve(ev.data.data);
      }
    };
    workers.push(w);
  }
  return true;
}

function renderInWorker(
  mode: TerrainTileMode,
  z: number,
  x: number,
  y: number,
  signal: AbortSignal,
): Promise<ArrayBuffer> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(new DOMException('Aborted', 'AbortError'));
      return;
    }
    const id = jobSeq++;
    const onAbort = () => {
      pending.delete(id);
      reject(new DOMException('Aborted', 'AbortError'));
    };
    signal.addEventListener('abort', onAbort, { once: true });

    pending.set(id, {
      resolve: (buf) => {
        signal.removeEventListener('abort', onAbort);
        resolve(buf);
      },
      reject: (err) => {
        signal.removeEventListener('abort', onAbort);
        reject(err);
      },
    });

    const w = workers[rrIdx++ % workers.length];
    w.postMessage({ id, mode, z, x, y, origin: window.location.origin });
  });
}

function makeTerrainHandler(scheme: 'slope' | 'grade', mode: TerrainTileMode) {
  const re = new RegExp(`^${scheme}:\\/\\/(\\d+)\\/(\\d+)\\/(\\d+)`);
  return async (params: { url: string }, abortController: AbortController) => {
    const match = params.url.match(re);
    if (!match) {
      throw new Error(`Invalid ${scheme} tile URL: ${params.url}`);
    }
    const z = Number(match[1]);
    const x = Number(match[2]);
    const y = Number(match[3]);
    const key = `${mode}:${z}/${x}/${y}`;

    const cached = cacheGet(key);
    if (cached) {
      return { data: cached.slice(0) };
    }

    if (ensureWorkers()) {
      const data = await renderInWorker(mode, z, x, y, abortController.signal);
      cacheSet(key, data);
      return { data: data.slice(0) };
    }

    const resp = await fetch(`/api/tiles/dem/${z}/${x}/${y}`, { signal: abortController.signal });
    if (!resp.ok) throw new Error(`DEM tile HTTP ${resp.status}`);
    return { data: await resp.arrayBuffer() };
  };
}

/**
 * Registers both `slope://{z}/{x}/{y}` (27°-45°+ avalanche angle) and
 * `grade://{z}/{x}/{y}` (inclination % from flat <5% to extreme 35%+) protocols on MapLibre GL,
 * backed by a shared Web Worker pool and bounded LRU cache.
 */
export function registerSlopeProtocol(): void {
  if (registered) return;
  registered = true;

  maplibregl.addProtocol('slope', makeTerrainHandler('slope', 'avalanche'));
  maplibregl.addProtocol('grade', makeTerrainHandler('grade', 'grade'));
}
