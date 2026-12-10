// The value a JSON Pointer (RFC 6901) names inside a parsed JSON value: '/flow'
// in { flow: 'EXPORT' } is 'EXPORT', and '/attributes/flow' reaches into
// { attributes: { flow: 'EXPORT' } }. A pointer that names nothing, or isn't a
// pointer at all, gives undefined.
export function readPointer(root: unknown, pointer: string): unknown {
  if (pointer === '') return root
  if (!pointer.startsWith('/')) return undefined

  let current: unknown = root
  for (const rawToken of pointer.slice(1).split('/')) {
    const token = unescapeToken(rawToken)
    // Own properties only, so '/constructor' never reaches Object's.
    if (typeof current !== 'object' || current === null || !Object.hasOwn(current, token)) return undefined
    current = (current as Record<string, unknown>)[token]
  }
  return current
}

// '~1' stands for '/' and '~0' for '~'. '~1' is decoded first, so '~01' is the
// literal '~1', not '/'.
function unescapeToken(token: string): string {
  return token.replace(/~1/g, '/').replace(/~0/g, '~')
}
