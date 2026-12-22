import {
  defaultErrorTranslator,
  type ErrorTranslator,
  type JsonSchema,
  type JsonSchema7,
  type Translator,
} from '@jsonforms/core'
import { describe, expect, it, vi } from 'vitest'
import { createFormErrorTranslator } from './formAjv'

type FormError = Parameters<ErrorTranslator>[0]

// A start date that must not be later than the end date beside it.
const start = { type: 'string', format: 'date', title: 'Start date', formatMaximum: { $data: '1/end' } } as JsonSchema7
const schema: JsonSchema7 = {
  type: 'object',
  properties: { start, end: { type: 'string', format: 'date', title: 'End date' } },
}

function dateOrderError(parentSchema: JsonSchema): FormError {
  return {
    keyword: 'formatMaximum',
    instancePath: '/start',
    schemaPath: '#/properties/start/formatMaximum',
    params: { comparison: '<=', limit: '2026-01-01' },
    message: 'must be <= 2026-01-01',
    parentSchema,
  }
}

// Returns every default it is given.
const defaults = ((_id: string, defaultMessage?: string) => defaultMessage) as unknown as Translator

describe('createFormErrorTranslator', () => {
  it('words a date later than its sibling through translate, in English by default', () => {
    const translate = vi.fn((_id: string, defaultMessage?: string) => defaultMessage)

    const message = createFormErrorTranslator(schema)(dateOrderError(start), translate as unknown as Translator)

    expect(message).toBe('Start date cannot be later than End date')
    expect(translate).toHaveBeenCalledWith('error.notLaterThan', 'Start date cannot be later than End date', {
      field: 'Start date',
      other: 'End date',
    })
  })

  it('uses the app’s text for it', () => {
    const translate = ((id: string, defaultMessage?: string, values?: { field: string; other: string }) =>
      id === 'error.notLaterThan' && values
        ? `${values.field} must come before ${values.other}`
        : defaultMessage) as unknown as Translator

    expect(createFormErrorTranslator(schema)(dateOrderError(start), translate)).toBe(
      'Start date must come before End date',
    )
  })

  it('calls a date without a title “This date”', () => {
    const untitled = { ...start, title: undefined } as JsonSchema

    expect(createFormErrorTranslator(schema)(dateOrderError(untitled), defaults)).toBe(
      'This date cannot be later than End date',
    )
  })

  it('leaves other errors to JSON Forms', () => {
    const required = {
      keyword: 'required',
      instancePath: '',
      schemaPath: '#/required',
      params: { missingProperty: 'end' },
      message: 'must have required property end',
      parentSchema: schema,
    } as unknown as FormError

    expect(createFormErrorTranslator(schema)(required, defaults)).toBe(defaultErrorTranslator(required, defaults))
  })
})
