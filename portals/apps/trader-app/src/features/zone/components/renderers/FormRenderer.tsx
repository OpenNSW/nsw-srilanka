import { useEffect, useEffectEvent, useMemo, useState } from 'react'
import { JsonForms } from '@jsonforms/react'
import type { JsonSchema, Translator } from '@jsonforms/core'
import {
  FormStepsProvider,
  isStepperUiSchema,
  radixRenderers,
  useSearchErrors,
  type SearchValueError,
} from '@opennsw/jsonforms-renderers'
import { Button, Text } from '@radix-ui/themes'
import { Banner, ConfirmDialog, useConfirm } from '@opennsw/ui'
import { CheckIcon } from '@radix-ui/react-icons'
import { useTranslation } from 'react-i18next'
import { handleLabel, type Handle, type ZoneAction, type ZoneRendererProps } from '@/features/zone/types'
import { useReportUnsaved } from '@/features/zone/unsavedChanges'
import { autoFillForm } from '@/utils/formUtils'
import { getBooleanEnv } from '@portals/platform'
import { createFormErrorTranslator, formAjv } from './formAjv'

const ajv = formAjv

// useDefaults mutates the object it validates, in place, which React cannot
// observe: a memo keyed on that object's reference (requiredErrors) would
// keep the value it computed before the defaults landed, and a required field
// satisfied only by its default would stay flagged as missing. Applying the
// defaults to a private copy up front means state already holds them on the
// first render. Later edits are unaffected — JsonForms builds a new data
// object for every change, so the reference changes then anyway.
function seedWithDefaults(
  schema: JsonSchema | undefined,
  seed: Record<string, unknown> | undefined,
): Record<string, unknown> {
  const seeded = structuredClone(seed ?? {})
  if (schema) ajv.validate(schema, seeded)
  return seeded
}

// A stable empty array, not a fresh `[]` literal at the call site.
//
// @jsonforms/core's JsonFormsStateProvider re-syncs its internal store
// whenever the `data`, `schema`, `uischema`, `additionalErrors`, or
// `validationMode` props it's given change reference (they're all in one
// effect's dependency array) by
// dispatching `updateCore` — which unconditionally overwrites its own
// internal data with whatever `data` prop it's handed, with no check for
// whether that's older than what it already has. Two things below keep both
// of those props from changing reference except when they genuinely must:
// this constant (so an empty error list is always the same reference), and
// `stableAdditionalErrors`'s content-based memoization for when it's
// non-empty (see its own comment, further down).
const EMPTY_ADDITIONAL_ERRORS: AdditionalError[] = []

// How long the "Draft saved" note stays next to the buttons.
const DRAFT_SAVED_NOTE_MS = 3000

// How long a form with a draft_action handle holds unsaved input before it
// saves a draft by itself.
const AUTOSAVE_DRAFT_MS = 30_000

// AJV-shaped error so JsonForms maps it onto the missing control. `message`
// must stay "is a required property" — the radix renderers rewrite that
// exact string to "<label> is required".
type RequiredFieldError = {
  instancePath: string
  schemaPath: string
  keyword: 'required'
  params: { missingProperty: string }
  message: 'is a required property'
}

// The errors the form adds to AJV's: present-but-empty required values, and
// x-search values their search service doesn't know.
type AdditionalError = RequiredFieldError | SearchValueError

type Props = ZoneRendererProps<'FORM'> & {
  // handles, when non-empty, render as physical controls in the form's own
  // footer. Element identifiers are resolved against this renderer's
  // catalog (see FORM_ELEMENT_CATALOG below).
  handles?: Handle[]
  // onAction fires when the user activates a handle. The renderer extracts
  // its own form data and passes it alongside the command. Validation
  // gating is internal — disabled handles cannot fire. The form is
  // editable iff both handles and onAction are provided; otherwise it
  // renders read-only.
  onAction?: ZoneAction
}

// FORM_ELEMENT_CATALOG is this renderer's published list of interactive
// element identifiers and their visual treatment. Handles reference these by
// name via Handle.element; unknown identifiers fall back to a plain solid
// button so the action still dispatches. draft_action saves the form as a
// draft of the step, partial or not, without completing it. Every other
// element moves the task on for good, so the user confirms it first.
const FORM_ELEMENT_CATALOG: Record<string, { variant: 'solid' | 'outline'; color?: 'red' }> = {
  primary_action: { variant: 'solid' },
  secondary_action: { variant: 'outline' },
  draft_action: { variant: 'outline' },
  danger_action: { variant: 'solid', color: 'red' },
}

export function FormRenderer({ payload, handles, onAction }: Props) {
  const { t, i18n } = useTranslation()
  // The form owns its data state from mount until submit. payload.data is
  // consumed only as the initial seed: TraderZoneLayout keys Zone by task
  // state, so a state transition unmounts this component and the next mount
  // re-seeds from the fresh payload. Same-state background polls intentionally
  // do *not* clobber in-flight edits — re-syncing payload.data would silently
  // destroy input the user has not saved (as a draft or a submission) yet.
  const [data, setData] = useState<Record<string, unknown>>(() => seedWithDefaults(payload.schema, payload.data))
  // What actually gets handed to <JsonForms data={...}> — NOT the same as
  // `data` above, and not updated on every onChange either (see the
  // lastFed sync below). Same UPDATE_CORE reducer behavior
  // EMPTY_ADDITIONAL_ERRORS guards against above, the other half of it:
  // `data` itself legitimately changes on every edit, and re-rendering with
  // a `data` prop that's behind JsonForms's own more recent internal state
  // (e.g. mid-burst, before its 10ms-debounced onChange has reported the
  // latest) gets that newer state silently overwritten. Only resyncing at
  // the exact moments JsonForms's resync effect is about to fire anyway
  // (see lastFed below) avoids it, rather than resyncing continuously or
  // on a wall-clock timer.
  const [dataSeed, setDataSeed] = useState<Record<string, unknown>>(data)
  const [errors, setErrors] = useState<unknown[]>([])
  const [submitting, setSubmitting] = useState(false)
  // The command of the handle in flight, so only its button says so.
  const [pendingCommand, setPendingCommand] = useState<string | null>(null)
  // A handle clicked while x-search values were still being checked, and the
  // form's content key at that click. It goes on, or is refused, once the
  // checks have answered, for the form the trader clicked on.
  const [waitingFor, setWaitingFor] = useState<{ handle: Handle; key: string } | null>(null)
  // When the last draft save succeeded; null hides the "Draft saved" note.
  const [draftSavedAt, setDraftSavedAt] = useState<number | null>(null)
  // The handle the confirmation dialog asks about.
  const confirm = useConfirm<Handle>()
  const confirming = confirm.subject
  const [showErrors, setShowErrors] = useState(false)
  // formDataKey of the data as last saved (a draft or a submission), or as
  // JsonForms first reported it on mount: it emits once on mount, after
  // applying its own defaults, so that settled first emit, not the raw seed,
  // is what counts as "nothing typed yet". null until then.
  const [savedKey, setSavedKey] = useState<string | null>(null)
  const dataKey = useMemo(() => formDataKey(data), [data])
  // An edit after the click drops it: the click was for the form as it was
  // then, so it doesn't send what was entered since.
  if (waitingFor && waitingFor.key !== dataKey) setWaitingFor(null)

  const formI18n = useMemo(
    () => ({
      locale: i18n.resolvedLanguage ?? i18n.language,
      translate: ((id: string, defaultMessage?: string, values?: Record<string, unknown>) => {
        const formKey = `form.${id}`
        if (i18n.exists(formKey)) {
          return String(t(formKey as never, values ?? {}))
        }
        if (i18n.exists(id)) {
          return String(t(id as never, values ?? {}))
        }
        return defaultMessage
      }) as Translator,
      translateError: createFormErrorTranslator(payload.schema),
    }),
    [payload.schema, i18n, t],
  )

  // A form that can be submitted checks its x-search values with their search
  // services; a read-only one has nothing to check. `data` is the object the
  // form holds, a new one only when the form changes, as the hook requires.
  const interactive = (handles?.length ?? 0) > 0 && onAction !== undefined
  const search = useSearchErrors(interactive ? payload.schema : undefined, data, { translate: formI18n.translate })

  const requiredErrors = useMemo(() => collectRequiredErrors(payload.schema, data), [payload.schema, data])
  // JsonForms merges additionalErrors with native AJV errors. Absent keys
  // already produce a required error; synthesizing another would render
  // "X is required" twice. Only present empty values ("" / []) need a
  // synthetic error — JSON Schema `required` checks presence, not emptiness.
  const additionalRequiredErrors = useMemo(
    () => requiredErrors.filter((error) => isPresentEmpty(data, error)),
    [requiredErrors, data],
  )
  // additionalRequiredErrors is a fresh array reference on every edit even
  // when its CONTENT is unchanged (the memo above is keyed on `data`, which
  // changes on every keystroke). additionalErrors is a dependency of
  // JsonForms's own resync effect (see EMPTY_ADDITIONAL_ERRORS above), so an
  // unstable reference here would force that resync far more often than the
  // missing-fields set actually changes — reusing the previous array
  // whenever the set is unchanged keeps the reference, and therefore the
  // resync, tied to genuine content changes only. State, not a ref: this
  // project's lint rules (React Compiler-compatible) disallow touching a
  // ref's `.current` during render, so "remember what render-N computed" has
  // to go through the same sanctioned "adjust state during render" pattern
  // used below for lastFed, not a ref-based memo.
  //
  // The x-search errors join them on the same terms: hidden until a refused
  // action shows the form's errors, as AJV's are.
  const [prevStableErrors, setPrevStableErrors] = useState<AdditionalError[]>(EMPTY_ADDITIONAL_ERRORS)
  const shownAdditionalErrors = useMemo<AdditionalError[]>(
    () => [...additionalRequiredErrors, ...search.errors],
    [additionalRequiredErrors, search.errors],
  )
  const candidateErrors =
    showErrors && shownAdditionalErrors.length > 0 ? shownAdditionalErrors : EMPTY_ADDITIONAL_ERRORS
  const stableAdditionalErrors =
    additionalErrorsSignature(candidateErrors) === additionalErrorsSignature(prevStableErrors)
      ? prevStableErrors
      : candidateErrors
  if (stableAdditionalErrors !== prevStableErrors) {
    setPrevStableErrors(stableAdditionalErrors)
  }

  const validationMode: 'ValidateAndShow' | 'ValidateAndHide' = showErrors ? 'ValidateAndShow' : 'ValidateAndHide'

  // Catch dataSeed up to data, synchronously, exactly when additionalErrors,
  // validationMode, schema or uiSchema is about to change — the only moments JsonForms's
  // resync effect actually fires (see EMPTY_ADDITIONAL_ERRORS above).
  // Outside of those moments dataSeed simply stays put: JsonForms's own
  // internal reducer is the source of truth for what's being typed
  // regardless of what this prop holds, so there's nothing to gain from
  // resyncing more often, and every extra resync is one more chance to feed
  // back a snapshot that's behind a still-in-flight async write (e.g. an
  // XML import triggering a SpreadsheetControl formula evaluation — see
  // "Residual risk" below). This is React's sanctioned "adjust state during
  // render" pattern: both setState calls below bail out via Object.is once
  // caught up, so there's no extra render once settled.
  //
  // Residual risk, deliberately accepted: at the exact render this fires,
  // `data` can still be up to @jsonforms/react's own ~10ms onChange debounce
  // behind JsonForms's true internal state — an irreducible floor from
  // outside this codebase, not fixable here. Verified live against the SLTB
  // blend sheet form (XML import -> SpreadsheetControl -> ComputedControl
  // cascade): clicking Submit at realistic human timing (>=100ms after
  // starting the upload) never corrupted the final computed totals across
  // repeated runs; only an unrealistic zero-delay, script-driven click
  // (impossible for an actual person, who needs time to see the file dialog
  // close and move to the button) hit this floor, and rarely even then.
  //
  // A new schema or uiSchema reference is one of those moments too, even with
  // the same content: refetching the task (the task screen's Refresh, a claim
  // or a release) hands this component a freshly parsed payload without
  // remounting it. JsonForms then resets its data to the `data` prop, so that
  // prop must be what the user has entered, not the data the form mounted
  // with, or everything entered since (uploaded files included) is dropped and
  // the autosave stores the older data over the draft.
  const [lastFed, setLastFed] = useState<{
    additionalErrors: AdditionalError[]
    validationMode: 'ValidateAndShow' | 'ValidateAndHide'
    schema: Props['payload']['schema']
    uiSchema: Props['payload']['uiSchema']
  }>(() => ({
    additionalErrors: EMPTY_ADDITIONAL_ERRORS,
    validationMode: 'ValidateAndHide',
    schema: payload.schema,
    uiSchema: payload.uiSchema,
  }))
  if (
    lastFed.additionalErrors !== stableAdditionalErrors ||
    lastFed.validationMode !== validationMode ||
    lastFed.schema !== payload.schema ||
    lastFed.uiSchema !== payload.uiSchema
  ) {
    if (dataSeed !== data) setDataSeed(data)
    setLastFed({
      additionalErrors: stableAdditionalErrors,
      validationMode,
      schema: payload.schema,
      uiSchema: payload.uiSchema,
    })
  }

  // A FORM zone is editable iff it has at least one legal handle and a
  // dispatch callback; otherwise it renders read-only with no footer. This
  // collapses interactivity, readonly, and button visibility into a single
  // derived fact — the same rule the backend uses to derive Role.
  const isValid = errors.length === 0 && requiredErrors.length === 0 && search.errors.length === 0
  const showAutoFill = interactive && getBooleanEnv('SHOW_AUTOFILL_BUTTON', false)
  // A stepper form (a Categorization with options.variant "stepper") offers
  // the handles that need a complete form only on its last step, the review
  // step; the renderer reports the step through FormStepsProvider. Any other
  // form is on its last step from the start.
  const stepper = isStepperUiSchema(payload.uiSchema)
  const [onLastStep, setOnLastStep] = useState(() => !stepper)
  const shownHandles = (handles ?? []).filter((h) => onLastStep || acceptsPartialForm(h))
  const draftHandle = interactive ? handles?.find((h) => h.element === 'draft_action') : undefined
  const unsaved = interactive && savedKey !== null && dataKey !== savedKey
  // The screen asks before the user leaves with unsaved input.
  useReportUnsaved(unsaved)

  const handleAutoFill = () => {
    const next = autoFillForm(payload.schema, data) as Record<string, unknown>
    // A deliberate seed change: apply it to both, the same as a settled
    // onChange round trip would.
    setDataSeed(next)
    setData(next)
  }

  // Sends the handle's action with the form's data. A confirmation dialog
  // that asked for it stays open, busy, until the action ends either way.
  const dispatch = (h: Handle) => {
    if (!onAction) return
    const draft = h.element === 'draft_action'
    setSubmitting(true)
    setPendingCommand(h.command)
    setDraftSavedAt(null)
    // What was sent, not what is on screen once it lands: input typed while
    // the request was in flight is still unsaved.
    const sentKey = dataKey
    void onAction(h.command, data, { draft })
      // A failed action rejects; the caller has already shown why.
      .then(() => {
        setSavedKey(sentKey)
        if (draft) setDraftSavedAt(Date.now())
      })
      .catch(() => {})
      .finally(() => {
        setSubmitting(false)
        setPendingCommand(null)
        confirm.close()
      })
  }

  // A click on a handle's button. A form not complete enough for the handle
  // shows what is missing instead. A draft, or a handle whose pre_confirm says
  // skip, goes at once; any other handle asks the user to confirm first.
  const handleAction = (h: Handle) => {
    if (!onAction) return
    setWaitingFor(null)
    if (!acceptsPartialForm(h) && isValid && search.pending) {
      setWaitingFor({ handle: h, key: dataKey })
      return
    }
    if (!acceptsPartialForm(h) && !isValid) {
      // Flipping showErrors changes validationMode, a dependency of
      // JsonForms's own resync effect (see EMPTY_ADDITIONAL_ERRORS above) —
      // but the lastFed check above already catches dataSeed up to data on
      // the very next render whenever that happens, so this doesn't need
      // its own copy of that logic.
      setShowErrors(true)
      // A value that couldn't be checked is checked again, so the next click
      // can go through once the service answers.
      search.retry()
      return
    }
    if (h.element === 'draft_action' || h.pre_confirm?.skip) {
      dispatch(h)
      return
    }
    confirm.ask(h)
  }

  // A handle clicked while values were being checked goes on once they have
  // all answered, and once no action is in flight: a draft save that started
  // in the meantime, such as the autosave, would otherwise run alongside it
  // and close its confirmation dialog when it ends. It goes from a timer
  // callback, as the autosave does, not from the effect itself.
  const resumeWaiting = useEffectEvent((h: Handle) => handleAction(h))
  const waitingHandle = waitingFor?.handle
  useEffect(() => {
    if (!waitingHandle || search.pending || submitting) return
    const timer = setTimeout(() => resumeWaiting(waitingHandle), 0)
    return () => clearTimeout(timer)
  }, [waitingHandle, search.pending, submitting])

  // Autosave: a form that can save a draft does so once its input has stayed
  // unsaved for AUTOSAVE_DRAFT_MS. A save (manual or not) clears the timer, as
  // does any action in flight or a confirmation dialog open on screen, which
  // a draft save in the background would close; one that fails leaves the
  // input unsaved, so the timer starts again.
  const autosaveDraft = useEffectEvent(() => {
    if (draftHandle) dispatch(draftHandle)
  })
  const canAutosave = draftHandle !== undefined
  useEffect(() => {
    if (!unsaved || submitting || confirm.open || !canAutosave) return
    const timer = setTimeout(autosaveDraft, AUTOSAVE_DRAFT_MS)
    return () => clearTimeout(timer)
  }, [unsaved, submitting, confirm.open, canAutosave])

  // The "Draft saved" note next to the buttons fades after a few seconds.
  useEffect(() => {
    if (draftSavedAt === null) return
    const timer = setTimeout(() => setDraftSavedAt(null), DRAFT_SAVED_NOTE_MS)
    return () => clearTimeout(timer)
  }, [draftSavedAt])

  const actions = interactive ? (
    <FormActions
      handles={shownHandles}
      onAction={handleAction}
      onAutoFill={showAutoFill ? handleAutoFill : undefined}
      submitting={submitting}
      pendingCommand={pendingCommand}
      checkingCommand={waitingHandle?.command ?? null}
      draftSaved={draftSavedAt !== null}
      inBar={!stepper}
    />
  ) : undefined

  // The dialog names the action by its button's label, and colours its own
  // button the same way.
  const confirmingLabel = confirming ? handleLabel(confirming, i18n.resolvedLanguage ?? i18n.language, t) : ''
  const confirmingStyle = confirming?.element ? FORM_ELEMENT_CATALOG[confirming.element] : undefined

  return (
    <>
      {/* A stepper lists what is missing on each step itself; the form-wide
          note would stay on screen on steps that are already complete. */}
      {interactive && showErrors && requiredErrors.length > 0 && onLastStep && (
        <div className="px-4 pt-4 sm:px-6 sm:pt-6">
          <Banner variant="error">{t('tasks.validation.requiredFields')}</Banner>
        </div>
      )}
      {/* A stepper draws its own cards, and shows these actions in its footer
          next to Back and Continue instead of in a bar of their own. Continue
          refused on a step shows the field errors, as a refused submit does
          on a single-page form. A form with nothing to change is marked
          data-form-review, so its values show as plain answers (index.css). */}
      <div className={stepper ? '' : 'p-4 sm:p-6'} data-form-review={interactive ? undefined : ''}>
        <FormStepsProvider
          onStepChange={({ last }) => setOnLastStep(last)}
          onInvalidStep={() => setShowErrors(true)}
          actions={stepper ? actions : undefined}
        >
          <JsonForms
            schema={payload.schema}
            uischema={payload.uiSchema}
            data={dataSeed}
            ajv={ajv}
            renderers={radixRenderers}
            readonly={!interactive}
            additionalErrors={stableAdditionalErrors}
            validationMode={validationMode}
            i18n={formI18n}
            onChange={({ data, errors }) => {
              const next = (data ?? {}) as Record<string, unknown>
              setData(next)
              setSavedKey((prev) => prev ?? formDataKey(next))
              setErrors(errors ?? [])
            }}
          />
        </FormStepsProvider>
      </div>
      {/* A stepper nested deeper in the uiSchema keeps its own sticky
          Back/Continue footer (z-index 1) as well as this bar; z-2 keeps
          this bar on top of it. */}
      {actions && !stepper && (
        <div className="sticky bottom-0 z-2 bg-app-surface/95 backdrop-blur rounded-b-2xl shadow-up">
          {/* On a phone the buttons stack, each the full width of the bar. */}
          <div className="px-4 py-3 sm:px-6 sm:py-4 flex flex-col sm:flex-row sm:flex-wrap sm:items-center gap-3">
            {actions}
          </div>
        </div>
      )}
      {confirming && (
        <ConfirmDialog
          {...confirm.dialogProps}
          title={confirming.pre_confirm?.title ?? t('tasks.confirm.title', { action: confirmingLabel })}
          description={confirming.pre_confirm?.description ?? t('tasks.confirm.description')}
          confirmLabel={confirmingLabel}
          cancelLabel={t('tasks.confirm.cancel')}
          onConfirm={() => dispatch(confirming)}
          busy={submitting}
          color={confirmingStyle?.color}
        />
      )}
    </>
  )
}

// The form's buttons: the demo auto-fill, then the handles. In a bar of their
// own, a spacer pushes the handles to the right; a stepper's footer already
// has one, after Back.
function FormActions({
  handles,
  onAction,
  onAutoFill,
  submitting,
  pendingCommand,
  checkingCommand,
  draftSaved,
  inBar,
}: {
  handles: Handle[]
  onAction: (h: Handle) => void
  onAutoFill?: () => void
  submitting: boolean
  pendingCommand: string | null
  // The command of a handle waiting for the form's values to be checked.
  checkingCommand: string | null
  draftSaved: boolean
  inBar: boolean
}) {
  const { t } = useTranslation()
  return (
    <>
      {onAutoFill && (
        <Button
          type="button"
          variant="soft"
          color="gray"
          size="3"
          onClick={onAutoFill}
          disabled={submitting}
          className={inBar ? 'w-full sm:w-auto' : undefined}
        >
          Demo - Auto Fill
        </Button>
      )}
      {inBar && <div className="hidden flex-1 sm:block" />}
      {draftSaved && (
        <Text size="2" color="green" role="status" className="inline-flex items-center justify-center gap-1">
          <CheckIcon />
          {t('tasks.draftSaved')}
        </Text>
      )}
      {handles.map((h) => (
        <HandleButton
          key={h.command}
          handle={h}
          onClick={onAction}
          submitting={submitting}
          pending={pendingCommand === h.command}
          checking={checkingCommand === h.command}
          fullWidthOnPhone={inBar}
        />
      ))}
    </>
  )
}

function HandleButton({
  handle,
  onClick,
  submitting,
  pending,
  checking,
  fullWidthOnPhone,
}: {
  handle: Handle
  onClick: (h: Handle) => void
  submitting: boolean
  // pending is set on the button whose action is in flight; the others are
  // only disabled.
  pending: boolean
  // checking is set on the button waiting for the form's values to be
  // checked. Only it is disabled, so a lookup that never answers leaves the
  // other buttons, Save as draft among them, usable.
  checking: boolean
  // In the form's own action bar, where the buttons stack on a phone.
  fullWidthOnPhone: boolean
}) {
  const { t, i18n } = useTranslation()
  const style = (handle.element && FORM_ELEMENT_CATALOG[handle.element]) || { variant: 'solid' as const }
  const disabled = submitting || checking
  let label = handleLabel(handle, i18n.resolvedLanguage ?? i18n.language, t)
  if (checking) label = t('tasks.checking')
  if (pending) label = handle.element === 'draft_action' ? t('tasks.savingDraft') : t('tasks.submitting')
  return (
    <Button
      onClick={() => onClick(handle)}
      size="3"
      variant={style.variant}
      color={style.color}
      disabled={disabled}
      className={fullWidthOnPhone ? 'w-full sm:w-auto' : undefined}
    >
      {label}
    </Button>
  )
}

// A content key for form data, to tell whether it changed since it was last
// saved. Object keys are sorted, so the order JsonForms happens to write
// fields in does not count as a change; undefined values drop out, the same
// as a cleared field that was never set.
function formDataKey(data: unknown): string {
  return JSON.stringify(data, (_key, value: unknown) =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? Object.fromEntries(Object.entries(value).sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)))
      : value,
  )
}

// Emits AJV-shaped `required` errors for empty values so JsonForms controls
// show "X is required". JSON Schema `required` only checks presence; empty
// string / empty array would otherwise produce no field error.
function collectRequiredErrors(schema: JsonSchema | undefined, data: unknown, instancePath = ''): RequiredFieldError[] {
  if (!schema || typeof schema !== 'object') return []
  const required = (schema as { required?: string[] }).required
  const properties = (schema as { properties?: Record<string, JsonSchema> }).properties
  const items = (schema as { items?: JsonSchema | JsonSchema[] }).items
  const out: RequiredFieldError[] = []

  if (Array.isArray(required)) {
    const obj = data && typeof data === 'object' && !Array.isArray(data) ? (data as Record<string, unknown>) : undefined
    for (const key of required) {
      if (isEmpty(obj?.[key])) {
        out.push({
          instancePath,
          schemaPath: '#/required',
          keyword: 'required',
          params: { missingProperty: key },
          message: 'is a required property',
        })
      }
    }
  }

  if (properties && data && typeof data === 'object' && !Array.isArray(data)) {
    const obj = data as Record<string, unknown>
    for (const key of Object.keys(properties)) {
      if (obj[key] === undefined) continue
      out.push(...collectRequiredErrors(properties[key], obj[key], `${instancePath}/${key}`))
    }
  }

  if (items && !Array.isArray(items) && Array.isArray(data)) {
    data.forEach((item, index) => {
      out.push(...collectRequiredErrors(items, item, `${instancePath}/${index}`))
    })
  }

  return out
}

// A cheap content key for the additional-errors list, to tell "the set is
// unchanged" from "it changed": see stableAdditionalErrors, which uses it to
// reuse the previous array reference whenever the set hasn't moved. The
// message counts, so a change of language shows the errors in the new one.
function additionalErrorsSignature(errors: AdditionalError[]): string {
  return JSON.stringify(
    errors.map((error) => [
      error.instancePath,
      error.keyword,
      error.keyword === 'required' ? error.params.missingProperty : error.params.reason,
      error.message,
    ]),
  )
}

// True when the required property exists on the instance but is empty, so
// AJV will not have emitted its own `required` error for that key.
function isPresentEmpty(data: unknown, error: RequiredFieldError): boolean {
  const parent = valueAtPath(data, error.instancePath)
  if (!parent || typeof parent !== 'object' || Array.isArray(parent)) return false
  return Object.prototype.hasOwnProperty.call(parent, error.params.missingProperty)
}

function valueAtPath(data: unknown, instancePath: string): unknown {
  if (!instancePath) return data
  return instancePath
    .split('/')
    .filter(Boolean)
    .reduce<unknown>((current, part) => {
      if (current == null || typeof current !== 'object') return undefined
      return Array.isArray(current) ? current[Number(part)] : (current as Record<string, unknown>)[part]
    }, data)
}

function isEmpty(value: unknown): boolean {
  if (value === undefined || value === null) return true
  if (typeof value === 'string' && value.trim() === '') return true
  if (Array.isArray(value) && value.length === 0) return true
  return false
}

// draft_action and secondary_action handles accept a partial form;
// primary_action, danger_action and unknown elements require valid data.
// draft_action, and any handle whose pre_confirm says skip, send without the
// confirmation dialog (see handleAction).
function acceptsPartialForm(h: Handle): boolean {
  return h.element === 'draft_action' || h.element === 'secondary_action'
}
