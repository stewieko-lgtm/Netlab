// Day-0 başlangıç yapılandırması yardımcıları (saf işlevler).

export const DAY0_MAX_BYTES = 64 * 1024

const enc = new TextEncoder()

/** UTF-8 bayt sayısı. */
export function day0Bytes(text: string): number {
  return enc.encode(text).length
}

/** Satır sayısı (boş metin 0; sondaki satır sonu fazladan satır sayılmaz). */
export function day0Lines(text: string): number {
  if (text === '') return 0
  const n = text.split('\n').length
  return text.endsWith('\n') ? n - 1 : n
}

export function day0TooLarge(text: string): boolean {
  return day0Bytes(text) > DAY0_MAX_BYTES
}

/** {{ }} dengesini denetler; sorun yoksa null, varsa Türkçe uyarı metni. Yalnızca uyarı amaçlıdır. */
export function day0TemplateWarning(text: string): string | null {
  let i = 0
  let line = 1
  let open = 0 // açık eylemin başladığı satır; 0 = kapalı
  while (i < text.length) {
    const c = text[i]
    if (c === '\n') line++
    if (open === 0 && c === '{' && text[i + 1] === '{') {
      open = line
      i += 2
      continue
    }
    if (open !== 0 && c === '{' && text[i + 1] === '{') return `Satır ${line}: "{{" içinde yeni "{{" açılmış.`
    if (c === '}' && text[i + 1] === '}') {
      if (open === 0) return `Satır ${line}: eşleşmeyen "}}".`
      open = 0
      i += 2
      continue
    }
    i++
  }
  return open !== 0 ? `Satır ${open}: "{{" kapatılmamış.` : null
}

const METHOD_LABELS: Record<string, string> = {
  frr: 'FRR yapılandırması',
  shell: 'Kabuk betiği',
  'junos-usb': 'Juniper USB diski (juniper.conf)',
  'asav-iso': 'ASAv day0 ISO',
  'iosxe-iso': 'IOS-XE yapılandırma ISO',
  'iosxr-iso': 'IOS-XR yapılandırma ISO',
  'iosv-disk': 'IOSv yapılandırma diski',
  nocloud: 'cloud-init (NoCloud)',
  configdrive: 'Config drive (OpenStack)',
  'panos-iso': 'PAN-OS bootstrap ISO',
}

export function day0MethodLabel(method: string): string {
  const m = method.trim().toLowerCase()
  return METHOD_LABELS[m] ?? method
}

/** Düğümün day-0 yöntemi; desteklenmiyorsa ''. vmMethod: vm şablonunun day0Method alanı. */
export function day0MethodFor(kind: string, vmMethod?: string): string {
  switch (kind) {
    case 'router': return 'frr'
    case 'pc': return 'shell'
    case 'vm': return vmMethod ?? ''
    default: return ''
  }
}
