// Zoom et déplacement de la vue du studio (1.7) : logique pure, sans React,
// testée avec node --test (viewport.test.ts).
//
// Un point (x, y) de la scène, en millimètres, s'affiche à l'écran en
// (x × k + vx, y × k + vy) pixels, relatifs au coin haut gauche de la zone.

export interface View { x: number; y: number; k: number }
export interface Size { w: number; h: number }

/** Bornes absolues du zoom, en pixels par millimètre. */
export const ZOOM_MIN = 0.03, ZOOM_MAX = 4
/** Facteur d'un clic sur « + » ou « − ». */
export const ZOOM_STEP = 1.25
/** Marge laissée autour de la scène par « Ajuster » (px). */
export const FIT_PAD = 16

/** Bornes du zoom pour une scène donnée : jusqu'à la moitié de « Ajuster », sans dépasser les bornes absolues. */
export function zoomLimits(scene: Size, view: Size): { min: number; max: number } {
  const fitK = fit(scene, view).k
  return { min: Math.max(ZOOM_MIN, Math.min(fitK / 2, 0.2)), max: ZOOM_MAX }
}

export const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

/** Vue qui montre toute la scène, centrée. */
export function fit(scene: Size, view: Size, pad = FIT_PAD): View {
  const w = Math.max(1, view.w - 2 * pad), h = Math.max(1, view.h - 2 * pad)
  const k = clamp(Math.min(w / Math.max(1, scene.w), h / Math.max(1, scene.h)), ZOOM_MIN, ZOOM_MAX)
  return { k, x: (view.w - scene.w * k) / 2, y: (view.h - scene.h * k) / 2 }
}

/** Point de la scène sous le point (px, py) de l'écran. */
export function toScene(v: View, px: number, py: number): { x: number; y: number } {
  return { x: (px - v.x) / v.k, y: (py - v.y) / v.k }
}

/** Zoom vers k, en gardant immobile le point de l'écran (px, py). */
export function zoomTo(v: View, k: number, px: number, py: number, limits: { min: number; max: number }): View {
  const next = clamp(k, limits.min, limits.max)
  if (next === v.k) return v
  const p = toScene(v, px, py)
  return { k: next, x: px - p.x * next, y: py - p.y * next }
}

/** Facteur de zoom d'un cran de molette ou d'un pincement de pavé tactile. */
export function wheelFactor(deltaY: number, deltaMode: number): number {
  // deltaMode : 0 pixels, 1 lignes, 2 pages.
  const px = deltaMode === 1 ? deltaY * 16 : deltaMode === 2 ? deltaY * 400 : deltaY
  return Math.exp(-clamp(px, -120, 120) * 0.0018)
}

/**
 * Vrai si la molette doit zoomer. Faux quand le zoom est déjà en butée dans ce
 * sens : la molette fait alors défiler la page.
 */
export function wheelZooms(v: View, deltaY: number, limits: { min: number; max: number }): boolean {
  if (deltaY === 0) return false
  return deltaY < 0 ? v.k < limits.max - 1e-9 : v.k > limits.min + 1e-9
}

/**
 * Garde au moins `keep` pixels de la scène dans la zone : un déplacement trop
 * long ne la perd pas de vue.
 */
export function keepVisible(v: View, scene: Size, view: Size, keep = 80): View {
  const w = scene.w * v.k, h = scene.h * v.k
  const kx = Math.min(keep, w), ky = Math.min(keep, h)
  return { k: v.k, x: clamp(v.x, kx - w, view.w - kx), y: clamp(v.y, ky - h, view.h - ky) }
}

/** Pourcentage affiché : « Ajuster » vaut 100 %. */
export function zoomPercent(v: View, scene: Size, view: Size): number {
  return Math.round((v.k / fit(scene, view).k) * 100)
}
