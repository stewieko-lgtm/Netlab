// IPv4 / CIDR doğrulama (backend: netip.ParsePrefix ile aynı sıkılıkta).

const OCTET = /^(0|[1-9][0-9]{0,2})$/

export function isIPv4(s: string): boolean {
  const parts = s.split('.')
  if (parts.length !== 4) return false
  return parts.every((p) => OCTET.test(p) && Number(p) <= 255)
}

export function isCIDR4(s: string): boolean {
  const i = s.indexOf('/')
  if (i < 0) return false
  const addr = s.slice(0, i)
  const bits = s.slice(i + 1)
  return isIPv4(addr) && /^(0|[1-9][0-9]?)$/.test(bits) && Number(bits) <= 32
}

/** Arayüz IPv4 alanı: boş, "dhcp" ya da CIDR. Hata yoksa null. */
export function validateIfaceIP(v: string): string | null {
  const s = v.trim()
  if (s === '' || s === 'dhcp') return null
  if (!s.includes('/')) return 'Önek uzunluğu gerekli (ör. 10.1.1.10/24) ya da "dhcp" yazın.'
  return isCIDR4(s) ? null : 'Geçersiz IPv4/CIDR (ör. 10.1.1.10/24).'
}

/** Varsayılan ağ geçidi: boş ya da öneksiz IPv4. */
export function validateGateway(v: string): string | null {
  const s = v.trim()
  if (s === '') return null
  return isIPv4(s) ? null : 'Geçersiz IPv4 adresi (ör. 10.1.1.1).'
}

/** İnternet alt ağı: boş ya da CIDR. */
export function validateSubnet(v: string): string | null {
  const s = v.trim()
  if (s === '') return null
  return isCIDR4(s) ? null : 'Geçersiz alt ağ (ör. 10.255.0.0/24).'
}
