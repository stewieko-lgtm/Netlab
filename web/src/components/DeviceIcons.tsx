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

type Shape = 'switch' | 'router' | 'firewall' | 'server' | 'mgmt' | 'wlc' | 'window' | 'generic'

/** Jenerik şekil + marka rengi (logo içermez). */
const VM_ICONS: Record<string, { shape: Shape; color: string }> = {
  'juniper-switch': { shape: 'switch', color: '#2fa36b' },
  'juniper-router': { shape: 'router', color: '#2a9bb0' },
  'juniper-firewall': { shape: 'firewall', color: '#2477b8' },
  'juniper-mgmt': { shape: 'mgmt', color: '#4f9a8f' },
  'cisco-router': { shape: 'router', color: '#1d8fd1' },
  'cisco-switch': { shape: 'switch', color: '#1d8fd1' },
  'cisco-server': { shape: 'server', color: '#3b6fc4' },
  'cisco-firewall': { shape: 'firewall', color: '#1d8fd1' },
  'cisco-wlc': { shape: 'wlc', color: '#1d8fd1' },
  paloalto: { shape: 'firewall', color: '#f2680f' },
  checkpoint: { shape: 'firewall', color: '#d9366b' },
  arista: { shape: 'switch', color: '#2b4a9e' },
  aruba: { shape: 'switch', color: '#ff8300' },
  'huawei-switch': { shape: 'switch', color: '#d4202e' },
  'huawei-router': { shape: 'router', color: '#d4202e' },
  windows: { shape: 'window', color: '#1b7fd6' },
  mikrotik: { shape: 'router', color: '#5b6573' },
  fortinet: { shape: 'firewall', color: '#e0392d' },
}

function VmShape({ shape }: { shape: Shape }): JSX.Element {
  switch (shape) {
    case 'switch':
      return (
        <>
          <rect x="5" y="20" width="54" height="24" rx="4" fill="currentColor" fillOpacity="0.16" />
          <path d="M12 30 H20 M12 36 H20 M26 30 H34 M26 36 H34 M40 30 H48 M40 36 H48" strokeWidth="2" opacity="0.8" />
          <circle cx="53" cy="27" r="1.6" fill="currentColor" stroke="none" />
        </>
      )
    case 'router':
      return (
        <>
          <path d="M8 26 V42 C8 48 19 53 32 53 C45 53 56 48 56 42 V26" fill="currentColor" fillOpacity="0.14" />
          <ellipse cx="32" cy="26" rx="24" ry="10" fill="currentColor" fillOpacity="0.22" />
          <path d="M20 26 H44 M36 22 L44 26 L36 30" strokeWidth="2.2" />
        </>
      )
    case 'firewall':
      return (
        <>
          <rect x="7" y="12" width="50" height="40" rx="3" fill="currentColor" fillOpacity="0.14" />
          <path d="M7 25 H57 M7 38 H57 M22 12 V25 M42 12 V25 M32 25 V38 M16 38 V52 M48 38 V52" strokeWidth="2.2" />
        </>
      )
    case 'server':
      return (
        <>
          <rect x="10" y="9" width="44" height="14" rx="3" fill="currentColor" fillOpacity="0.18" />
          <rect x="10" y="25" width="44" height="14" rx="3" fill="currentColor" fillOpacity="0.14" />
          <rect x="10" y="41" width="44" height="14" rx="3" fill="currentColor" fillOpacity="0.18" />
          <path d="M16 16 H30 M16 32 H30 M16 48 H30" strokeWidth="2" opacity="0.8" />
          <circle cx="46" cy="16" r="1.8" fill="currentColor" stroke="none" />
          <circle cx="46" cy="32" r="1.8" fill="currentColor" stroke="none" />
          <circle cx="46" cy="48" r="1.8" fill="currentColor" stroke="none" />
        </>
      )
    case 'mgmt':
      return (
        <>
          <rect x="8" y="12" width="48" height="32" rx="4" fill="currentColor" fillOpacity="0.14" />
          <circle cx="32" cy="28" r="7" strokeWidth="2.2" />
          <path d="M32 17 V21 M32 35 V39 M21 28 H25 M39 28 H43 M24 20 L27 23 M37 33 L40 36 M40 20 L37 23 M27 33 L24 36" strokeWidth="2" />
          <path d="M24 52 H40 M32 44 V52" />
        </>
      )
    case 'wlc':
      return (
        <>
          <rect x="6" y="36" width="52" height="18" rx="4" fill="currentColor" fillOpacity="0.16" />
          <path d="M13 45 H21 M27 45 H35" strokeWidth="2" opacity="0.8" />
          <circle cx="50" cy="45" r="1.6" fill="currentColor" stroke="none" />
          <circle cx="32" cy="26" r="2.4" fill="currentColor" stroke="none" />
          <path d="M25 21 C29 17 35 17 39 21 M19 15 C26 8 38 8 45 15" strokeWidth="2.2" />
          <path d="M32 28 V36" strokeWidth="2" />
        </>
      )
    case 'window':
      return (
        <>
          <rect x="10" y="12" width="44" height="40" rx="3" fill="currentColor" fillOpacity="0.1" stroke="none" />
          <rect x="12" y="14" width="19" height="17" rx="1.5" fill="currentColor" fillOpacity="0.5" />
          <rect x="33" y="14" width="19" height="17" rx="1.5" fill="currentColor" fillOpacity="0.5" />
          <rect x="12" y="33" width="19" height="17" rx="1.5" fill="currentColor" fillOpacity="0.5" />
          <rect x="33" y="33" width="19" height="17" rx="1.5" fill="currentColor" fillOpacity="0.5" />
        </>
      )
    default:
      return (
        <>
          <path d="M32 8 L54 20 V44 L32 56 L10 44 V20 Z" fill="currentColor" fillOpacity="0.14" />
          <path d="M10 20 L32 32 L54 20 M32 32 V56" strokeWidth="2.2" />
        </>
      )
  }
}

/** vm düğümü ikonu; bilinmeyen `icon` için jenerik "vm" kutusu. */
export function VmIcon({ icon, size = 56 }: IconProps & { icon?: string }): JSX.Element {
  const def = (icon && VM_ICONS[icon]) || { shape: 'generic' as Shape, color: '' }
  return (
    <svg {...common} width={size} height={size} style={def.color ? { color: def.color } : undefined}>
      <VmShape shape={def.shape} />
    </svg>
  )
}

export function DeviceIcon({ kind, size, icon }: { kind: Kind; size?: number; icon?: string }): JSX.Element {
  switch (kind) {
    case 'pc':
      return <PcIcon size={size} />
    case 'router':
      return <RouterIcon size={size} />
    case 'switch':
      return <SwitchIcon size={size} />
    case 'internet':
      return <InternetIcon size={size} />
    case 'vm':
      return <VmIcon icon={icon} size={size} />
  }
}
