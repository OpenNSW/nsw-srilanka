// Run with: node --test .github/scripts/pr-labels.test.cjs
const { test } = require('node:test')
const assert = require('node:assert/strict')
const { plan, after, verdict, parseRequest } = require('./pr-labels.cjs')

const event = (overrides) => ({
  action: 'opened',
  titleChanged: false,
  title: 'chore: tidy',
  authorType: 'User',
  labels: new Set(),
  ...overrides,
})

test('plan labels a PR from its title when it opens', () => {
  const cases = [
    ['feat(tasks): add x', ['Type/New Feature']],
    ['fix: y', ['Type/Bug']],
    ['feat!: z', ['Type/New Feature', 'breaking change']],
    ['refactor(api)!: z', ['breaking change']],
    ['chore: tidy', []],
    ['docs: a', []],
    ['not a conventional title', []],
    // A type that names an Object.prototype member is not a title type.
    ['constructor: x', []],
    ['toString: x', []],
  ]
  for (const [title, add] of cases) {
    assert.deepEqual(plan(event({ title })), { add, remove: [] }, title)
  }
})

test('plan swaps the title type label when the title changes', () => {
  const got = plan(
    event({
      action: 'edited',
      titleChanged: true,
      title: 'fix: y',
      labels: new Set(['Type/New Feature']),
    }),
  )
  assert.deepEqual(got, { add: ['Type/Bug'], remove: ['Type/New Feature'] })
})

test('plan leaves an edit that keeps the title alone', () => {
  const got = plan(event({ action: 'edited', titleChanged: false, title: 'feat: x' }))
  assert.deepEqual(got, { add: [], remove: [] })
})

test('plan never labels on a label event', () => {
  for (const action of ['labeled', 'unlabeled']) {
    assert.deepEqual(plan(event({ action, title: 'feat: x' })), { add: [], remove: [] })
  }
})

test('plan backfills only an unlabelled PR on a push or reopen', () => {
  for (const action of ['synchronize', 'reopened']) {
    assert.deepEqual(plan(event({ action, title: 'feat: x' })).add, ['Type/New Feature'])
    const labelled = event({ action, title: 'feat: x', labels: new Set(['Type/Task']) })
    assert.deepEqual(plan(labelled), { add: [], remove: [] }, action)
  }
})

test('plan keeps bots out of the notes unless a label already places them', () => {
  assert.deepEqual(plan(event({ authorType: 'Bot' })).add, ['skip-changelog'])
  const labelled = event({ authorType: 'Bot', labels: new Set(['Type/Task']) })
  assert.deepEqual(plan(labelled).add, [])
})

test('plan does not add a label the PR already has', () => {
  const got = plan(event({ title: 'feat: x', labels: new Set(['Type/New Feature']) }))
  assert.deepEqual(got, { add: [], remove: [] })
})

test('after applies removals and additions', () => {
  const got = after(new Set(['a', 'b']), { add: ['c'], remove: ['a'] })
  assert.deepEqual([...got].sort(), ['b', 'c'])
})

test('verdict', () => {
  assert.equal(verdict(new Set()).ok, false)
  assert.equal(verdict(new Set(['enhancement'])).ok, false)
  assert.equal(verdict(new Set(['Type/Task'])).ok, true)
  assert.equal(verdict(new Set(['skip-changelog'])).ok, true)
  const both = verdict(new Set(['skip-changelog', 'breaking change']))
  assert.equal(both.ok, false)
  assert.match(both.message, /Remove "skip-changelog"/)
  assert.equal(verdict(new Set(['Type/Bug', 'go'])).message, 'Release notes labels: Type/Bug')
})

test('parseRequest accepts a well-formed request and drops extra fields', () => {
  const got = parseRequest('{"number":12,"action":"opened","titleChanged":false,"labels":["x"]}')
  assert.deepEqual(got, { number: 12, action: 'opened', titleChanged: false })
})

test('parseRequest refuses a malformed request', () => {
  const bad = [
    'not json',
    'null',
    '[]',
    '"12"',
    '{"number":"12","action":"opened","titleChanged":false}',
    '{"number":0,"action":"opened","titleChanged":false}',
    '{"number":1.5,"action":"opened","titleChanged":false}',
    '{"number":12,"action":"closed","titleChanged":false}',
    '{"number":12,"action":"opened","titleChanged":"no"}',
    '{"number":12,"action":"opened"}',
  ]
  for (const text of bad) assert.equal(parseRequest(text), null, text)
})
