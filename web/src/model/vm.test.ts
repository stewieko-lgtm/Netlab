import { beforeEach, describe, expect, it } from 'vitest'
import type { DeviceType } from '../api/types'
import { useEditor, nodeIfaceLabel } from '../store/editor'
import { nextNodeId } from './ids'
import { freeInterfaces } from './rules'
import { DND_MIME, DND_MIME_LEGACY, encodeDnd, ifaceLabel, parseDnd, vmNamePrefix } from './vm'
import { matchesQuery } from '../components/Palette'

const vm = (template: string, label: string, available: boolean, extra: Partial<DeviceType> = {}): DeviceType => ({
  kind: 'vm',
  template,
  vendor: 'Juniper',
  label,
  icon: 'juniper-switch',
  available,
  defaultInterfaces: ['ge-0-0-0', 'ge-0-0-1'],
  interfaceLabels: { 'ge-0-0-0': 'ge-0/0/0', mgmt0: 'fxp0' },
  mgmt: true,
  defaults: { cpus: 4, ramMb: 5120, console: 'serial' },
  ...extra,
})

beforeEach(() => {
  useEditor.getState().reset()
  useEditor.getState().setDeviceTypes([vm('vjunos-switch', 'vJunos-switch', true), vm('vsrx', 'vSRX', false)])
})

describe('addNode vm', () => {
  it('pasif şablon eklenmez', () => {
    expect(useEditor.getState().addNode('vm', { x: 0, y: 0 }, 'vsrx')).toBeNull()
    expect(useEditor.getState().nodes).toHaveLength(0)
  })
  it('katalogda olmayan şablon eklenmez', () => {
    expect(useEditor.getState().addNode('vm', { x: 0, y: 0 }, 'yok')).toBeNull()
    expect(useEditor.getState().addNode('vm', { x: 0, y: 0 })).toBeNull()
  })
  it('arayüzler defaultInterfaces, config defaults, ad öneki', () => {
    const id = useEditor.getState().addNode('vm', { x: 1, y: 2 }, 'vjunos-switch')
    expect(id).toBe('vjsw1')
    const n = useEditor.getState().nodes[0]!
    expect(n.data.template).toBe('vjunos-switch')
    expect(n.data.interfaces.map((i) => i.name)).toEqual(['ge-0-0-0', 'ge-0-0-1'])
    expect(n.data.config).toEqual({ cpus: '4', ramMb: '5120', console: 'serial' })
    expect(useEditor.getState().addNode('vm', { x: 0, y: 0 }, 'vjunos-switch')).toBe('vjsw2')
  })
})

describe('etiket eşleme', () => {
  it('ifaceLabel ve nodeIfaceLabel', () => {
    expect(ifaceLabel({ a: 'x/y' }, 'a')).toBe('x/y')
    expect(ifaceLabel(undefined, 'a')).toBe('a')
    useEditor.getState().addNode('vm', { x: 0, y: 0 }, 'vjunos-switch')
    const s = useEditor.getState()
    expect(nodeIfaceLabel(s, 'vjsw1', 'ge-0-0-0')).toBe('ge-0/0/0')
    expect(nodeIfaceLabel(s, 'vjsw1', 'ge-0-0-1')).toBe('ge-0-0-1')
  })
  it('mgmt0 bağlantı listesinde yok', () => {
    useEditor.getState().addNode('vm', { x: 0, y: 0 }, 'vjunos-switch')
    const n = useEditor.getState().nodes[0]!
    const withMgmt = { ...n, data: { ...n.data, interfaces: [...n.data.interfaces, { name: 'mgmt0' }] } }
    expect(freeInterfaces(withMgmt, [])).toEqual(['ge-0-0-0', 'ge-0-0-1'])
  })
})

describe('DnD', () => {
  it('yeni JSON MIME', () => {
    const p = encodeDnd({ kind: 'vm', template: 'vsrx' })
    expect(parseDnd((m) => (m === DND_MIME ? p : ''))).toEqual({ kind: 'vm', template: 'vsrx' })
  })
  it('eski MIME', () => {
    expect(parseDnd((m) => (m === DND_MIME_LEGACY ? 'router' : ''))).toEqual({ kind: 'router' })
  })
  it('geçersiz JSON eski MIME ya da null', () => {
    expect(parseDnd((m) => (m === DND_MIME ? '{bozuk' : ''))).toBeNull()
    expect(parseDnd(() => '')).toBeNull()
  })
})

describe('ad üretimi', () => {
  it('önekler', () => {
    expect(vmNamePrefix('vjunos-switch', 'vJunos-switch')).toBe('vjsw')
    expect(vmNamePrefix('vsrx', 'vSRX')).toBe('vsrx')
    expect(vmNamePrefix('cisco-ise', 'Cisco ISE')).toBe('ise')
    expect(vmNamePrefix('foo', 'FortiGate-VM 7')).toBe('fortig')
    expect(vmNamePrefix('x', '---')).toBe('vm')
  })
  it('sıra, kimlik/ad çakışmasını atlar', () => {
    expect(nextNodeId('vm', ['vsrx1'], 'vsrx')).toBe('vsrx2')
  })
})

describe('arama', () => {
  it('label ve vendor', () => {
    expect(matchesQuery({ label: 'vSRX', vendor: 'Juniper' }, 'junip')).toBe(true)
    expect(matchesQuery({ label: 'vSRX', vendor: 'Juniper' }, 'cisco')).toBe(false)
  })
})
