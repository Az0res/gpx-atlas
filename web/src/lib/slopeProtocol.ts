import maplibregl from 'maplibre-gl';
import SlopeWorker from './slopeWorker?worker';

let registered = false;

const MAX_CACHE = 160;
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

// Pool of Web Workers for parallel off-main-thread slope-angle tile rendering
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
        p.reject(new Error(ev.data.error || 'slope tile worker error'));
      } else {
        p.resolve(ev.data.data);
      }
    };
    workers.push(w);
  }
  return true;
}

function renderInWorker(z: number, x: number, y: number, signal: AbortSignal): Promise<ArrayBuffer> {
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
    w.postMessage({ id, z, x, y, origin: window.location.origin });
  });
}

/**
 * Registers the `slope://{z}/{x}/{y}` custom tile protocol on MapLibre GL.
 * Uses a Web Worker pool + 160-tile LRU cache so 2D slope-angle shading & contours
 * never block panning/zooming on the main UI thread.
 */
export function registerSlopeProtocol(): void {
  if (registered) return;
  registered = true;

  maplibregl.addProtocol('slope', async (params, abortController) => {
    const match = params.url.match(/^slope:\/\/(\d+)\/(\d+)\/(\d+)/);
    if (!match) {
      throw new Error(`Invalid slope tile URL: ${params.url}`);
    }
    const z = Number(match[1]);
    const x = Number(match[2]);
    const y = Number(match[3]);
    const key = `${z}/${x}/${y}`;

    const cached = cacheGet(key);
    if (cached) {
      // Return a copy since MapLibre may transfer the ArrayBuffer to its internal worker
      return { data: cached.slice(0) };
    }

    if (ensureWorkers()) {
      const data = await renderInWorker(z, x, y, abortController.signal);
      cacheSet(key, data);
      return { data: data.slice(0) };
    }

    // Fallback (very old browsers without OffscreenCanvas): direct fetch
    const resp = await fetch(`/api/tiles/dem/${z}/${x}/${y}`, { signal: abortController.signal });
    if (!resp.ok) throw new Error(`DEM tile HTTP ${resp.status}`);
    return { data: await resp.arrayBuffer() };
  });
}
