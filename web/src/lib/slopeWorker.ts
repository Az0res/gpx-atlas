// Dedicated Web Worker for 2D terrain analysis overlays from cached Terrarium DEM PNGs:
// - mode 'avalanche': CalTopo-style 27°-45°+ slope-angle shading + hillshade & contours
// - mode 'grade': Full inclination percentage (%) spectrum from flat (<5%) to extreme (35%+) + contours
// Reuses OffscreenCanvas and typed-array buffers per worker to minimize GC/RAM churn.

export type TerrainTileMode = 'avalanche' | 'grade';

interface TileJob {
  id: number;
  mode: TerrainTileMode;
  z: number;
  x: number;
  y: number;
  origin: string;
}

let reuseCanvas: OffscreenCanvas | null = null;
let reuseCtx: OffscreenCanvasRenderingContext2D | null = null;
let reuseElev: Float32Array | null = null;
let reuseOutImg: ImageData | null = null;
let reuseW = 0;
let reuseH = 0;

function ensureBuffers(w: number, h: number) {
  if (!reuseCanvas || !reuseCtx || reuseW !== w || reuseH !== h) {
    reuseCanvas = new OffscreenCanvas(w, h);
    reuseCtx = reuseCanvas.getContext('2d', { willReadFrequently: true });
    if (!reuseCtx) throw new Error('OffscreenCanvas 2D unavailable');
    reuseElev = new Float32Array(w * h);
    reuseOutImg = reuseCtx.createImageData(w, h);
    reuseW = w;
    reuseH = h;
  }
  return {
    canvas: reuseCanvas,
    ctx: reuseCtx!,
    elev: reuseElev!,
    outImg: reuseOutImg!,
  };
}

self.onmessage = async (ev: MessageEvent<TileJob>) => {
  const { id, mode, z, x, y, origin } = ev.data;
  try {
    const resp = await fetch(`${origin}/api/tiles/dem/${z}/${x}/${y}`);
    if (!resp.ok) {
      throw new Error(`DEM HTTP ${resp.status}`);
    }
    const blob = await resp.blob();
    const bitmap = await createImageBitmap(blob);
    const w = bitmap.width;
    const h = bitmap.height;

    const { canvas, ctx, elev, outImg } = ensureBuffers(w, h);
    ctx.drawImage(bitmap, 0, 0);
    bitmap.close();

    const src = ctx.getImageData(0, 0, w, h).data;
    for (let i = 0, p = 0; i < elev.length; i++, p += 4) {
      elev[i] = src[p] * 256 + src[p + 1] + src[p + 2] / 256 - 32768;
    }

    const n = Math.pow(2, z);
    const latRad = Math.atan(Math.sinh(Math.PI * (1 - (2 * (y + 0.5)) / n)));
    const mpp = (156543.03392 * Math.cos(latRad)) / n;
    const inv2Mpp = 1 / (2 * Math.max(mpp, 0.5));

    const dst = outImg.data;
    dst.fill(0);

    const lx = -0.525;
    const ly = -0.525;
    const lz = 0.67;
    const contourStep = z >= 13 ? 25 : z >= 11 ? 50 : 100;

    for (let py = 0; py < h; py++) {
      const y0 = py > 0 ? py - 1 : 0;
      const y1 = py < h - 1 ? py + 1 : h - 1;
      const row = py * w;
      const rowUp = y0 * w;
      const rowDn = y1 * w;

      for (let px = 0; px < w; px++) {
        const x0 = px > 0 ? px - 1 : 0;
        const x1 = px < w - 1 ? px + 1 : w - 1;
        const eC = elev[row + px];
        if (eC < -450) continue;

        const dzdx =
          (elev[rowUp + x1] + 2 * elev[row + x1] + elev[rowDn + x1] -
            (elev[rowUp + x0] + 2 * elev[row + x0] + elev[rowDn + x0])) *
          0.25 *
          inv2Mpp;
        const dzdy =
          (elev[rowDn + x0] + 2 * elev[rowDn + px] + elev[rowDn + x1] -
            (elev[rowUp + x0] + 2 * elev[rowUp + px] + elev[rowUp + x1])) *
          0.25 *
          inv2Mpp;

        const grad = Math.hypot(dzdx, dzdy);
        const o = (row + px) * 4;

        const bandC = Math.floor(eC / contourStep);
        const isContour =
          z >= 10 &&
          grad >= 0.05 &&
          (Math.floor(elev[row + x1] / contourStep) !== bandC ||
            Math.floor(elev[rowDn + px] / contourStep) !== bandC);

        if (mode === 'grade') {
          // Inclination percentage (rise/run * 100): flat (<5%) -> gentle -> moderate -> steep -> extreme (35%+)
          const gradePct = grad * 100;
          let r = 56;
          let g = 189;
          let b = 248;
          let a = 88; // Flat (<5%): cool sky blue

          if (gradePct >= 35) {
            r = 168;
            g = 85;
            b = 247;
            a = 205; // Too steep (35%+): purple
          } else if (gradePct >= 25) {
            r = 239;
            g = 68;
            b = 68;
            a = 185; // Very steep (25-35%): red
          } else if (gradePct >= 15) {
            r = 249;
            g = 115;
            b = 22;
            a = 165; // Steep (15-25%): orange
          } else if (gradePct >= 10) {
            r = 250;
            g = 204;
            b = 21;
            a = 140; // Moderate (10-15%): yellow
          } else if (gradePct >= 5) {
            r = 34;
            g = 197;
            b = 94;
            a = 112; // Gentle (5-10%): green
          }

          if (isContour) {
            r = Math.round(r * 0.55);
            g = Math.round(g * 0.55);
            b = Math.round(b * 0.55);
            a = Math.min(235, a + 35);
          }
          dst[o] = r;
          dst[o + 1] = g;
          dst[o + 2] = b;
          dst[o + 3] = a;
          continue;
        }

        // Avalanche slope-angle mode (27° - 45°+) + subtle hillshade & contours
        const slopeDeg = (Math.atan(grad) * 180) / Math.PI;
        if (slopeDeg >= 27) {
          let r = 250;
          let g = 204;
          let b = 21;
          let a = 140;

          if (slopeDeg >= 45) {
            r = 147;
            g = 51;
            b = 234;
            a = 205;
          } else if (slopeDeg >= 40) {
            r = 190;
            g = 18;
            b = 60;
            a = 195;
          } else if (slopeDeg >= 35) {
            r = 239;
            g = 68;
            b = 68;
            a = 180;
          } else if (slopeDeg >= 30) {
            r = 249;
            g = 115;
            b = 22;
            a = 162;
          }

          if (isContour) {
            r = Math.round(r * 0.65);
            g = Math.round(g * 0.65);
            b = Math.round(b * 0.65);
            a = Math.min(235, a + 30);
          }
          dst[o] = r;
          dst[o + 1] = g;
          dst[o + 2] = b;
          dst[o + 3] = a;
        } else {
          const invLen = 1 / Math.sqrt(dzdx * dzdx + dzdy * dzdy + 1);
          const nx = -dzdx * invLen;
          const ny = -dzdy * invLen;
          const nz = invLen;
          const dot = Math.max(0, nx * lx + ny * ly + nz * lz);
          const shade = Math.max(0, 0.72 - dot);

          if (isContour) {
            const major = bandC % 4 === 0;
            dst[o] = 52;
            dst[o + 1] = 42;
            dst[o + 2] = 35;
            dst[o + 3] = major ? 155 : 95;
          } else if (shade > 0.04) {
            dst[o] = 30;
            dst[o + 1] = 41;
            dst[o + 2] = 59;
            dst[o + 3] = Math.min(130, Math.round(shade * 220));
          }
        }
      }
    }

    ctx.putImageData(outImg, 0, 0);
    const outBlob = await canvas.convertToBlob({ type: 'image/png' });
    const data = await outBlob.arrayBuffer();
    (self as unknown as Worker).postMessage({ id, data }, [data]);
  } catch (err) {
    (self as unknown as Worker).postMessage({
      id,
      error: err instanceof Error ? err.message : String(err),
    });
  }
};
