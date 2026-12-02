export interface Pos {
  x: number
  y: number
}

const STEP = 40
/** İki cihaz bu uzaklıktan (her eksende) yakınsa üst üste sayılır. */
const OVERLAP = 36

/**
 * İstenen konum başka bir cihazın üstüne düşüyorsa, boş bir yer bulana dek çapraz basamaklarla kaydırır
 * (sağa-aşağı, sonra sola-aşağı ...). Sonlu denemeden sonra son konum döner.
 */
export function freePosition(existing: readonly Pos[], want: Pos): Pos {
  const taken = (p: Pos) => existing.some((e) => Math.abs(e.x - p.x) < OVERLAP && Math.abs(e.y - p.y) < OVERLAP)
  const pattern: Pos[] = [
    { x: 1, y: 1 },
    { x: -1, y: 1 },
    { x: 1, y: -1 },
    { x: -1, y: -1 },
  ]
  if (!taken(want)) return want
  for (let ring = 1; ring <= 12; ring++) {
    for (const d of pattern) {
      const p = { x: want.x + d.x * ring * STEP, y: want.y + d.y * ring * STEP }
      if (!taken(p)) return p
    }
  }
  return want
}
