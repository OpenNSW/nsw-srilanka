// The rules for a PR's release-notes labels (.github/release.yml), shared by the
// PR Labels check (pr-labels.yml) and the job that applies its labels
// (pr-labels-apply.yml). Pure functions over plain values: no API calls.

const BREAKING = 'breaking change'
const SKIP = 'skip-changelog'
const RELEASE_LABELS = [
  BREAKING,
  'Type/New Feature',
  'Type/Improvement',
  'Type/Bug',
  'Type/Task',
]
// Title types whose section is unambiguous. Anything else is left to a person.
const TYPE_LABELS = new Map([
  ['feat', 'Type/New Feature'],
  ['fix', 'Type/Bug'],
])
// The pull_request actions pr-labels.yml runs on.
const ACTIONS = [
  'opened',
  'edited',
  'reopened',
  'synchronize',
  'labeled',
  'unlabeled',
]

const isClassified = (labels) =>
  labels.has(SKIP) || RELEASE_LABELS.some((name) => labels.has(name))

// plan returns the labels a pull_request event calls for, as { add, remove }.
// The title labels a PR when it opens or its title changes; otherwise only
// while the PR has no release-notes label yet, which also picks up PRs opened
// before the workflow existed. Label events plan nothing, so a label a person
// changed stays.
function plan({ action, titleChanged, title, authorType, labels }) {
  const none = { add: [], remove: [] }
  const backfill =
    (action === 'reopened' || action === 'synchronize') && !isClassified(labels)
  if (!(action === 'opened' || (action === 'edited' && titleChanged) || backfill)) {
    return none
  }

  const add = new Set()
  const remove = new Set()
  // Bots and agents (Dependabot, Copilot's coding agent, claude[bot], …) stay
  // out of the notes; a maintainer can remove the label to list one.
  if (authorType === 'Bot' && !isClassified(labels)) add.add(SKIP)

  const match = /^(\w+)(\([^)]*\))?(!)?:/.exec(title)
  const typeLabel = match && TYPE_LABELS.get(match[1])
  if (typeLabel) {
    add.add(typeLabel)
    for (const other of TYPE_LABELS.values()) {
      if (other !== typeLabel && labels.has(other)) remove.add(other)
    }
  }
  if (match && match[3]) add.add(BREAKING)

  return {
    add: [...add].filter((name) => !labels.has(name)),
    remove: [...remove],
  }
}

// after returns the labels a PR carries once a plan is applied.
function after(labels, { add, remove }) {
  const next = new Set(labels)
  for (const name of remove) next.delete(name)
  for (const name of add) next.add(name)
  return next
}

// verdict says whether labels place a PR in the release notes, as { ok, message }.
function verdict(labels) {
  if (labels.has(SKIP) && labels.has(BREAKING)) {
    return {
      ok: false,
      message: `A breaking change must appear in the release notes. Remove "${SKIP}".`,
    }
  }
  if (!isClassified(labels)) {
    return {
      ok: false,
      message:
        'Add a label that places this PR in the release notes: ' +
        '"Type/New Feature", "Type/Improvement", "Type/Bug" or "Type/Task" ' +
        `(and "${BREAKING}" if deployers must act on it), or "${SKIP}" to leave it out.`,
    }
  }
  const names = [...labels].filter(
    (name) => name === SKIP || RELEASE_LABELS.includes(name),
  )
  return { ok: true, message: `Release notes labels: ${names.join(', ')}` }
}

// parseRequest reads the request pr-labels.yml leaves for pr-labels-apply.yml.
// It comes from a run of the PR's own code, so it is checked field by field and
// anything else in it is dropped. It returns null when the request is malformed.
function parseRequest(text) {
  let value
  try {
    value = JSON.parse(text)
  } catch {
    return null
  }
  if (value === null || typeof value !== 'object') return null
  const { number, action, titleChanged } = value
  if (!Number.isSafeInteger(number) || number < 1) return null
  if (!ACTIONS.includes(action)) return null
  if (typeof titleChanged !== 'boolean') return null
  return { number, action, titleChanged }
}

module.exports = { BREAKING, SKIP, plan, after, verdict, parseRequest }
