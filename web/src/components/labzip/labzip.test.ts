import { describe, expect, it } from 'vitest'
import { formatBytes, labzipErrorMessage, summarizeImport, validateImportFile } from './labzipLogic'
import type { ImportResult } from '../../api/types'

const f = (name: string, size = 100, type = 'application/zip') => ({ name, size, type })

describe('validateImportFile', () => {
  it('geçerli zip', () => {
    expect(validateImportFile(f('lab.zip'))).toBe('')
    expect(validateImportFile(f('LAB.ZIP', 5, ''))).toBe('')
    expect(validateImportFile(f('a.zip', 5, 'application/x-zip-compressed'))).toBe('')
  })
  it('uzantı, MIME, boş ve büyük dosya reddedilir', () => {
    expect(validateImportFile(f('lab.tar'))).toMatch(/\.zip/)
    expect(validateImportFile(f('lab.zip', 5, 'image/png'))).toMatch(/türü/)
    expect(validateImportFile(f('lab.zip', 0))).toMatch(/boş/)
    expect(validateImportFile(f('lab.zip', 2000), 1000)).toMatch(/büyük/)
  })
})

describe('labzipErrorMessage', () => {
  it('kodları eşler', () => {
    expect(labzipErrorMessage('import', 413)).toMatch(/en büyük boyut/)
    expect(labzipErrorMessage('export', 409, 'VM\'leri durdurun')).toMatch(/durdurun/)
    expect(labzipErrorMessage('import', 501)).toMatch(/desteklemiyor/)
    expect(labzipErrorMessage('export', 501)).toMatch(/dışa aktarmayı/)
    expect(labzipErrorMessage('import', 0)).toMatch(/ulaşılamıyor/)
    expect(labzipErrorMessage('import', 400, 'bozuk')).toContain('bozuk')
    expect(labzipErrorMessage('import', 500)).toMatch(/500/)
  })
})

describe('summarizeImport', () => {
  const lab = { id: 'l1', name: 'Test', nodes: [], links: [] } as unknown as ImportResult['lab']
  it('temiz sonuç', () => {
    const s = summarizeImport({ lab, warnings: [], missingImages: [] })
    expect(s.ok).toBe(true)
    expect(s.headline).toBe('"Test" içe aktarıldı.')
  })
  it('uyarı ve eksik imaj', () => {
    const s = summarizeImport({
      lab,
      warnings: ['a'],
      missingImages: [{ nodeId: 'n1', template: 'vios', image: 'x', reason: 'yok' }],
    })
    expect(s.ok).toBe(false)
    expect(s.headline).toBe('"Test" içe aktarıldı; 1 eksik imaj, 1 uyarı.')
  })
  it('null alanlara dayanıklı', () => {
    const s = summarizeImport({ lab, warnings: null, missingImages: null } as unknown as ImportResult)
    expect(s.ok).toBe(true)
  })
})

describe('formatBytes', () => {
  it('biçimler', () => {
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(1536)).toBe('1.5 KB')
    expect(formatBytes(5 * 1024 ** 3)).toBe('5.0 GB')
  })
})
