import type { DeviceType } from '../api/types'

export type ConsoleKind = 'serial' | 'vnc'

/** Konsolu açılabilen türler (pc/router/vm; sunucu vm için queued/booting/running, diğerleri için booting/running durumunda izin verir). */
export function hasConsole(kind: string): boolean {
  return kind === 'pc' || kind === 'router' || kind === 'vm'
}

/** Düğümün kullanılabilir konsol türleri; katalogda yoksa yalnızca seri. */
export function consoleKinds(kind: string, vt: DeviceType | undefined): ConsoleKind[] {
  if (kind !== 'vm') return ['serial']
  const out: ConsoleKind[] = []
  for (const c of vt?.consoles ?? []) if ((c === 'serial' || c === 'vnc') && !out.includes(c)) out.push(c)
  return out.length > 0 ? out : ['serial']
}

/** Varsayılan tür: düğüm yapılandırması, şablon varsayılanı, ilk tür (geçerli olanlar arasından). */
export function defaultConsoleKind(kind: string, vt: DeviceType | undefined, config: Record<string, string> | undefined): ConsoleKind {
  const kinds = consoleKinds(kind, vt)
  for (const c of [config?.console, vt?.defaults?.console]) {
    if (c && (kinds as string[]).includes(c)) return c as ConsoleKind
  }
  return kinds[0] ?? 'serial'
}

/** Cihazın web arayüzü adresi: `${scheme}://${hostname}:${port}/`. */
export function webUrl(scheme: string, hostname: string, port: number): string {
  const host = hostname.includes(':') && !hostname.startsWith('[') ? `[${hostname}]` : hostname
  return `${scheme}://${host}:${port}/`
}

export const WEB_HINT = 'Cihaza yönetim IP\'si verildiğinde ve lab çalışırken kullanılabilir.'
export const WEB_HTTPS_NOTE = 'Cihazın kendi imzalı sertifikası nedeniyle tarayıcı uyarı verebilir; \'Gelişmiş → Devam et\' seçin.'
