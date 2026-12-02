import { describe, expect, it } from 'vitest'
import type { Topology } from '../api/types'
import { fromFlow, toFlow } from './convert'
import type { CableEdge, DeviceNode } from './flow'
import { nextLinkId, nextNodeId, validID } from './ids'
import { isCIDR4, isIPv4, validateGateway, validateIfaceIP, validateSubnet } from './ipv4'
import { canConnect, checkLink, freeInterfaces, usedInterfaces, validateNodes } from './rules'
import { appendLimited } from '../store/trace'
import { backoffDelay } from '../api/events'
import { parseHash } from '../App'

const eth = (n: number) => Array.from({ length: n }, (_, i) => ({ name: `eth${i}` }))

const topo: Topology = {
  id: 'lab-1',
  name: 'deneme',
  version: 3,
  nodes: [
    { id: 'pc1', name: 'pc1', kind: 'pc', x: 10, y: 20, interfaces: [{ name: 'eth0', ipv4: '10.1.1.10/24' }, { name: 'eth1' }], config: { gateway: '10.1.1.1' } },
    { id: 'r1', name: 'r1', kind: 'router', x: 200, y: 20, interfaces: [{ name: 'eth0', ipv4: '10.1.1.1/24' }, { name: 'eth1' }], image: 'frr' },
    { id: 'net1', name: 'net1', kind: 'internet', x: 400, y: 20, interfaces: [{ name: 'nat0' }] },
  ],
  links: [{ id: 'l1', a: { nodeId: 'pc1', interface: 'eth0' }, b: { nodeId: 'r1', interface: 'eth0' } }],
}

const node = (id: string, kind: DeviceNode['data']['kind'], ifs = eth(2)): DeviceNode => ({
  id,
  type: 'device',
  position: { x: 0, y: 0 },
  data: { name: id, kind, interfaces: ifs, config: {} },
})
const edge = (id: string, s: string, si: string, t: string, ti: string): CableEdge => ({
  id,
  type: 'cable',
  source: s,
  target: t,
  data: { aIf: si, bIf: ti },
})

describe('dönüşüm', () => {
  it('Topology -> React Flow -> Topology gidiş-dönüşü kayıpsızdır', () => {
    const { nodes, edges } = toFlow(topo)
    expect(nodes).toHaveLength(3)
    expect(edges[0]).toMatchObject({ id: 'l1', source: 'pc1', target: 'r1', data: { aIf: 'eth0', bIf: 'eth0' } })
    expect(nodes[0]?.position).toEqual({ x: 10, y: 20 })
    const back = fromFlow({ id: 'lab-1', name: 'deneme', version: 3 }, nodes, edges)
    expect(back.nodes).toEqual(topo.nodes)
    expect(back.links).toEqual(topo.links)
    expect(back.version).toBe(3)
  })

  it('boş config değerleri ve boş IP gönderilmez, konumlar yuvarlanır', () => {
    const n = node('pc1', 'pc')
    n.position = { x: 10.6, y: 3.2 }
    n.data.config = { gateway: '' }
    n.data.interfaces = [{ name: 'eth0', ipv4: '' }]
    const out = fromFlow({ id: 'x', name: 'x', version: 0 }, [n], []).nodes[0]
    expect(out).toEqual({ id: 'pc1', name: 'pc1', kind: 'pc', x: 11, y: 3, interfaces: [{ name: 'eth0' }] })
  })
})

describe('boş arayüz hesabı', () => {
  const nodes = [node('a', 'pc'), node('b', 'router')]
  const edges = [edge('l1', 'a', 'eth0', 'b', 'eth1')]
  it('her iki uçtaki kullanılan arayüzleri bulur', () => {
    expect([...usedInterfaces(edges, 'a')]).toEqual(['eth0'])
    expect([...usedInterfaces(edges, 'b')]).toEqual(['eth1'])
  })
  it('boş olanları tanım sırasıyla döner', () => {
    expect(freeInterfaces(nodes[0]!, edges)).toEqual(['eth1'])
    expect(freeInterfaces(nodes[1]!, edges)).toEqual(['eth0'])
  })
})

describe('ID üretimi', () => {
  it('türe göre önek ve ilk boş numara', () => {
    expect(nextNodeId('pc', [])).toBe('pc1')
    expect(nextNodeId('pc', ['pc1', 'pc2'])).toBe('pc3')
    expect(nextNodeId('pc', ['pc1', 'pc3'])).toBe('pc2')
    expect(nextNodeId('router', [])).toBe('r1')
    expect(nextNodeId('switch', ['sw1'])).toBe('sw2')
    expect(nextNodeId('internet', [])).toBe('net1')
  })
  it('yeniden adlandırılmış ad ile çakışmaz', () => {
    expect(nextNodeId('pc', ['pc1', 'pc2' /* ad */])).toBe('pc3')
  })
  it('üretilen kimlikler model ValidID kuralına uyar', () => {
    for (const k of ['pc', 'router', 'switch', 'internet'] as const) expect(validID(nextNodeId(k, []))).toBe(true)
    expect(validID(nextLinkId(['l1', 'l2']))).toBe(true)
    expect(nextLinkId(['l1', 'l2'])).toBe('l3')
  })
  it('ValidID sınırları', () => {
    expect(validID('a')).toBe(true)
    expect(validID('abcdefghijklmno')).toBe(true) // 15
    expect(validID('abcdefghijklmnop')).toBe(false) // 16
    expect(validID('-a')).toBe(false)
    expect(validID('A')).toBe(false)
    expect(validID('a_b')).toBe(false)
    expect(validID('')).toBe(false)
  })
})

describe('IPv4 / CIDR doğrulama', () => {
  it('geçerli değerler', () => {
    for (const v of ['', 'dhcp', '10.1.1.10/24', '0.0.0.0/0', '192.168.0.1/32']) expect(validateIfaceIP(v)).toBeNull()
  })
  it('geçersiz değerler', () => {
    for (const v of ['10.1.1.10', '10.1.1.256/24', '10.1.1/24', '10.1.1.1/33', '10.1.1.1/', 'abc', '10.01.1.1/24', '10.1.1.1/024', 'DHCP', '::1/64']) {
      expect(validateIfaceIP(v), v).not.toBeNull()
    }
  })
  it('yardımcılar', () => {
    expect(isIPv4('1.2.3.4')).toBe(true)
    expect(isIPv4('1.2.3')).toBe(false)
    expect(isCIDR4('1.2.3.4/8')).toBe(true)
    expect(isCIDR4('1.2.3.4')).toBe(false)
  })
  it('ağ geçidi öneksiz IPv4, alt ağ CIDR', () => {
    expect(validateGateway('')).toBeNull()
    expect(validateGateway('10.1.1.1')).toBeNull()
    expect(validateGateway('10.1.1.1/24')).not.toBeNull()
    expect(validateSubnet('10.255.0.0/24')).toBeNull()
    expect(validateSubnet('10.255.0.0')).not.toBeNull()
  })
})

describe('bağlantı kuralları', () => {
  it('kendine bağlanamaz', () => {
    expect(canConnect([node('a', 'pc')], [], 'a', 'a').ok).toBe(false)
  })
  it('boş arayüz yoksa Türkçe hata', () => {
    const a = node('a', 'pc', eth(1))
    const b = node('b', 'pc')
    const r = canConnect([a, b], [edge('l1', 'a', 'eth0', 'b', 'eth0')], 'a', 'b')
    expect(r).toMatchObject({ ok: false })
    expect(r.ok === false && r.reason).toContain('boş arayüz yok')
  })
  it('internet en fazla 1 kablo alır', () => {
    const net = node('net1', 'internet', [{ name: 'nat0' }])
    const r1 = node('r1', 'router')
    const r2 = node('r2', 'router')
    const e = [edge('l1', 'r1', 'eth0', 'net1', 'nat0')]
    const r = canConnect([net, r1, r2], e, 'r2', 'net1')
    expect(r.ok).toBe(false)
    expect(canConnect([net, r1, r2], [], 'r2', 'net1').ok).toBe(true)
  })
  it('iki internet bulutu bağlanamaz', () => {
    expect(canConnect([node('n1', 'internet', [{ name: 'nat0' }]), node('n2', 'internet', [{ name: 'nat0' }])], [], 'n1', 'n2').ok).toBe(false)
  })
  it('aynı arayüz iki kez kullanılamaz', () => {
    const nodes = [node('a', 'pc'), node('b', 'pc'), node('c', 'pc')]
    const edges = [edge('l1', 'a', 'eth0', 'b', 'eth0')]
    expect(checkLink(nodes, edges, { nodeId: 'a', iface: 'eth0' }, { nodeId: 'c', iface: 'eth0' }).ok).toBe(false)
    expect(checkLink(nodes, edges, { nodeId: 'a', iface: 'eth1' }, { nodeId: 'c', iface: 'eth0' }).ok).toBe(true)
    expect(checkLink(nodes, edges, { nodeId: 'a', iface: 'yok' }, { nodeId: 'c', iface: 'eth0' }).ok).toBe(false)
  })
})

describe('kaydetme öncesi doğrulama', () => {
  it('geçersiz IP, ağ geçidi ve yinelenen adı yakalar', () => {
    const a = node('a', 'pc')
    a.data.interfaces = [{ name: 'eth0', ipv4: '10.1.1.10' }]
    const b = node('b', 'pc')
    b.data.name = 'a'
    b.data.config = { gateway: 'x' }
    const msgs = validateNodes([a, b]).map((p) => p.message)
    expect(msgs.length).toBe(3)
    expect(validateNodes([node('a', 'pc')])).toEqual([])
  })
})

describe('yardımcılar', () => {
  it('iz kuyruğu son N olayı tutar', () => {
    let l: number[] = []
    for (let i = 0; i < 700; i++) l = appendLimited(l, i, 500)
    expect(l).toHaveLength(500)
    expect(l[0]).toBe(200)
    expect(l[499]).toBe(699)
  })
  it('geri çekilme üstel ve sınırlı', () => {
    expect(backoffDelay(0)).toBe(500)
    expect(backoffDelay(1)).toBe(1000)
    expect(backoffDelay(3)).toBe(4000)
    expect(backoffDelay(20)).toBe(15000)
  })
  it('hash ayrıştırma', () => {
    expect(parseHash('#/lab/lab-ab12')).toBe('lab-ab12')
    expect(parseHash('#/')).toBeNull()
    expect(parseHash('#/lab/BÜYÜK')).toBeNull()
    expect(parseHash('')).toBeNull()
  })
})
