import { describe, expect, it } from 'vitest'
import { readPointer } from '@/components/List/jsonPointer'

describe('readPointer', () => {
  const row = {
    id: 'CN-1',
    flow: 'EXPORT',
    attributes: { traderCompany: { name: 'ADAM PVT LTD' }, flow: 'IMPORT' },
    tags: ['a', 'b'],
    empty: '',
    zero: 0,
    nothing: null,
    'a/b': 'slash',
    'a~b': 'tilde',
    '~1': 'literal',
  }

  it('reads a top-level value', () => {
    expect(readPointer(row, '/flow')).toBe('EXPORT')
  })

  it('reads a nested value', () => {
    expect(readPointer(row, '/attributes/traderCompany/name')).toBe('ADAM PVT LTD')
  })

  it('reads an array element by index', () => {
    expect(readPointer(row, '/tags/1')).toBe('b')
  })

  it('returns the whole value for the empty pointer', () => {
    expect(readPointer(row, '')).toBe(row)
  })

  it('returns falsy values as they are, not as missing', () => {
    expect(readPointer(row, '/empty')).toBe('')
    expect(readPointer(row, '/zero')).toBe(0)
    expect(readPointer(row, '/nothing')).toBeNull()
  })

  it('returns undefined for a key that is not there', () => {
    expect(readPointer(row, '/missing')).toBeUndefined()
    expect(readPointer(row, '/attributes/missing/deeper')).toBeUndefined()
  })

  it('returns undefined when the path runs through something that is not an object', () => {
    expect(readPointer(row, '/flow/length')).toBeUndefined()
    expect(readPointer(row, '/nothing/x')).toBeUndefined()
    expect(readPointer(row, '/zero/x')).toBeUndefined()
  })

  it('returns undefined for a pointer without a leading slash', () => {
    expect(readPointer(row, 'flow')).toBeUndefined()
  })

  it('returns undefined when the root is not an object', () => {
    expect(readPointer(undefined, '/flow')).toBeUndefined()
    expect(readPointer(null, '/flow')).toBeUndefined()
    expect(readPointer('text', '/length')).toBeUndefined()
  })

  it('decodes ~1 as / and ~0 as ~ in a key', () => {
    expect(readPointer(row, '/a~1b')).toBe('slash')
    expect(readPointer(row, '/a~0b')).toBe('tilde')
  })

  it('decodes ~01 as the literal ~1, not as /', () => {
    expect(readPointer(row, '/~01')).toBe('literal')
  })

  it("never reads a property inherited from the value's prototype", () => {
    expect(readPointer(row, '/constructor')).toBeUndefined()
    expect(readPointer(row, '/toString')).toBeUndefined()
    expect(readPointer(row, '/__proto__')).toBeUndefined()
  })
})
