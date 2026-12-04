import type { Kind } from '../api/types'

// Backend ValidID: ^[a-z0-9][a-z0-9-]{0,14}$
const ID_RE = /^[a-z0-9][a-z0-9-]{0,14}$/

export function validID(s: string): boolean {
  return ID_RE.test(s)
}

export const ID_PREFIX: Record<Kind, string> = {
  vm: 'vm',
  pc: 'pc',
  router: 'r',
  switch: 'sw',
  internet: 'net',
}

/** pc1, pc2, r1, sw1, net1 ... biçiminde, hem kimlik hem ad olarak kullanılmayan ilk değeri üretir. */
export function nextNodeId(kind: Kind, taken: Iterable<string>, prefix?: string): string {
  const used = new Set(taken)
  const p = prefix || ID_PREFIX[kind]
  for (let n = 1; ; n++) {
    const id = `${p}${n}`
    if (!used.has(id)) return id
  }
}

export function nextLinkId(taken: Iterable<string>): string {
  const used = new Set(taken)
  for (let n = 1; ; n++) {
    const id = `l${n}`
    if (!used.has(id)) return id
  }
}
