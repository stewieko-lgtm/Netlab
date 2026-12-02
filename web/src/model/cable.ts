export interface Pt {
  x: number
  y: number
}

/** Kablonun düğüm merkezinden itibaren kesildiği yarıçap (ikon kenarı). */
export const TRIM = 36
/** Arayüz etiketinin düğüm merkezine uzaklığı. */
export const LABEL_DIST = 56

export interface CableGeometry {
  p0: Pt
  c: Pt
  p1: Pt
  path: string
  la: Pt
  lb: Pt
  tooClose: boolean
}

function unit(x: number, y: number): Pt {
  const l = Math.hypot(x, y) || 1
  return { x: x / l, y: y / l }
}

/**
 * Kablo geometrisi (ikinci derece Bezier). a/b: uç düğüm merkezleri. idx/count: aynı çifti bağlayan
 * kardeş kablolar içindeki sıra; sign: kardeşlerin eğim yönünü sabitler (source < target ? 1 : -1).
 */
export function cableGeometry(a: Pt, b: Pt, idx: number, count: number, sign: number): CableGeometry {
  const dx = b.x - a.x
  const dy = b.y - a.y
  const len = Math.hypot(dx, dy) || 1
  const nx = -dy / len
  const ny = dx / len
  // Tek kablo: hafif (yaklaşık 4%) eğim; çoklu: kardeşler arasında dağılır.
  const bend = count > 1 ? (idx - (count - 1) / 2) * 46 : Math.min(len * 0.04, 14)
  const cx = (a.x + b.x) / 2 + nx * bend * sign
  const cy = (a.y + b.y) / 2 + ny * bend * sign
  const dirA = unit(cx - a.x, cy - a.y)
  const dirB = unit(cx - b.x, cy - b.y)
  const p0 = { x: a.x + dirA.x * TRIM, y: a.y + dirA.y * TRIM }
  const p1 = { x: b.x + dirB.x * TRIM, y: b.y + dirB.y * TRIM }
  return {
    p0,
    c: { x: cx, y: cy },
    p1,
    path: `M ${p0.x} ${p0.y} Q ${cx} ${cy} ${p1.x} ${p1.y}`,
    la: { x: a.x + dirA.x * LABEL_DIST, y: a.y + dirA.y * LABEL_DIST },
    lb: { x: b.x + dirB.x * LABEL_DIST, y: b.y + dirB.y * LABEL_DIST },
    tooClose: len < LABEL_DIST * 2 + 20,
  }
}

/** Bezier üzerindeki nokta (t: 0 = p0, 1 = p1). */
export function pointAt(g: Pick<CableGeometry, 'p0' | 'c' | 'p1'>, t: number): Pt {
  const u = 1 - t
  return {
    x: u * u * g.p0.x + 2 * u * t * g.c.x + t * t * g.p1.x,
    y: u * u * g.p0.y + 2 * u * t * g.c.y + t * t * g.p1.y,
  }
}
