import type { JSX } from 'react'
import type { Kind } from '../api/types'

// Özel SVG ikonlar. Renk, üst öğenin CSS `color` değerinden (currentColor) gelir.

interface IconProps {
  size?: number
}

/** (x1,y1) -> (x2,y2) ok; uçta dolu üçgen başlık. */
function Arrow({ x1, y1, x2, y2, head = 6 }: { x1: number; y1: number; x2: number; y2: number; head?: number }): JSX.Element {
  const dx = x2 - x1
  const dy = y2 - y1
  const len = Math.hypot(dx, dy) || 1
  const ux = dx / len
  const uy = dy / len
  const bx = x2 - ux * head
  const by = y2 - uy * head
  const px = -uy * (head * 0.6)
  const py = ux * (head * 0.6)
  return (
    <g>
      <line x1={x1} y1={y1} x2={bx} y2={by} />
      <polygon points={`${x2},${y2} ${bx + px},${by + py} ${bx - px},${by - py}`} fill="currentColor" stroke="none" />
    </g>
  )
}

const common = {
  viewBox: '0 0 64 64',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 2.5,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
  focusable: false,
}

export function PcIcon({ size = 56 }: IconProps): JSX.Element {
  return (
    <svg {...common} width={size} height={size}>
      <rect x="8" y="11" width="48" height="33" rx="4" fill="currentColor" fillOpacity="0.14" />
      <rect x="13" y="16" width="38" height="23" rx="1.5" fill="currentColor" fillOpacity="0.22" stroke="none" />
      <path d="M26 44 L24 54 M38 44 L40 54 M18 54 H46" />
      <path d="M19 22 H33 M19 27 H27" strokeWidth="2" opacity="0.7" />
    </svg>
  )
}

export function RouterIcon({ size = 56 }: IconProps): JSX.Element {
  return (
    <svg {...common} width={size} height={size}>
      <path d="M8 24 V42 C8 48 19 53 32 53 C45 53 56 48 56 42 V24" fill="currentColor" fillOpacity="0.14" />
      <ellipse cx="32" cy="24" rx="24" ry="10" fill="currentColor" fillOpacity="0.22" />
      <g strokeWidth="2.4">
        <Arrow x1={25} y1={24} x2={14} y2={24} head={5} />
        <Arrow x1={39} y1={24} x2={50} y2={24} head={5} />
        <Arrow x1={32} y1={21} x2={32} y2={16.5} head={4} />
        <Arrow x1={32} y1={27} x2={32} y2={31.5} head={4} />
      </g>
    </svg>
  )
}

export function SwitchIcon({ size = 56 }: IconProps): JSX.Element {
  return (
    <svg {...common} width={size} height={size}>
      <rect x="5" y="16" width="54" height="32" rx="5" fill="currentColor" fillOpacity="0.14" />
      <g strokeWidth="2.4">
        <Arrow x1={30} y1={32} x2={48} y2={24} head={6} />
        <Arrow x1={34} y1={32} x2={16} y2={24} head={6} />
        <Arrow x1={30} y1={32} x2={48} y2={40} head={6} />
        <Arrow x1={34} y1={32} x2={16} y2={40} head={6} />
      </g>
    </svg>
  )
}

export function InternetIcon({ size = 56 }: IconProps): JSX.Element {
  return (
    <svg {...common} width={size} height={size}>
      <path
        d="M18 46 C9 46 6 38 11 33.5 C10 26 19 21 25 25 C27 15 43 13 47 23 C57 22 60 33 53 37.5 C58 43 52 46 46 46 Z"
        fill="currentColor"
        fillOpacity="0.16"
      />
      <path d="M20 36 H44 M32 27 V45 M32 27 C26 31 26 41 32 45 M32 27 C38 31 38 41 32 45" strokeWidth="1.8" opacity="0.65" />
    </svg>
  )
}

export function DeviceIcon({ kind, size }: { kind: Kind; size?: number }): JSX.Element {
  switch (kind) {
    case 'pc':
      return <PcIcon size={size} />
    case 'router':
      return <RouterIcon size={size} />
    case 'switch':
      return <SwitchIcon size={size} />
    case 'internet':
      return <InternetIcon size={size} />
  }
}
