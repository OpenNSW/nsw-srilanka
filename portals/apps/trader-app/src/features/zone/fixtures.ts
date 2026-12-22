import type { ZoneView } from './types'

// A task with one zone of each kind, an alert and some activity, to preview the
// renderer with.
export const SAMPLE_TASK: ZoneView = {
  task_id: 'apply:9c2c6862-ccb5-4921-a324-15c49a11aba7',
  task_type: 'APPLICATION',
  state: 'PENDING_USER',
  manifest_version: 1,
  created_at: '2026-05-24T11:05:52.212844Z',
  updated_at: '2026-05-24T11:05:52.228813Z',
  alert: {
    title: 'Changes Requested',
    message: 'The reviewing officer has requested clarifications. Please update the highlighted fields and resubmit.',
    variant: 'warning',
  },
  audit: [
    {
      timestamp: new Date(Date.now() - 5 * 60_000).toISOString(),
      actor: 'Reviewing Officer',
      event: 'Requested clarifications',
      from_state: 'AWAITING_REVIEW',
      to_state: 'PENDING_USER',
      details: 'Please attach a proof of address issued within the last 90 days and confirm the start date.',
    },
    {
      timestamp: new Date(Date.now() - 90 * 60_000).toISOString(),
      actor: 'Reviewing Officer',
      event: 'Started review',
      from_state: 'SUBMITTED',
      to_state: 'AWAITING_REVIEW',
    },
    {
      timestamp: new Date(Date.now() - 6 * 60 * 60_000).toISOString(),
      actor: 'You',
      event: 'Submitted application',
      from_state: 'DRAFT',
      to_state: 'SUBMITTED',
    },
    {
      timestamp: new Date(Date.now() - 7 * 60 * 60_000).toISOString(),
      actor: 'You',
      event: 'Saved draft',
    },
    {
      timestamp: new Date(Date.now() - 26 * 60 * 60_000).toISOString(),
      actor: 'System',
      event: 'Task created',
      to_state: 'DRAFT',
    },
  ],
  view: [
    {
      id: 'instructions',
      type: 'MARKDOWN',
      payload: {
        content: [
          '## How to complete this application',
          '',
          'Please fill in **all required fields** below. The reviewing officer uses this information to assess your application.',
          '',
          '### Required attachments',
          '',
          '- A proof of address issued within the last `90 days`',
          '- A signed declaration',
          '',
          '> If anything is unclear, contact the reviewing office before you submit.',
          '',
          'For full guidance see the [applicant handbook](https://example.org/handbook).',
        ].join('\n'),
      },
    },
    {
      id: 'reference',
      type: 'FORM',
      payload: {
        schema: {
          type: 'object',
          required: ['review_outcome', 'reference_number'],
          properties: {
            reference_number: {
              type: 'string',
              title: 'Application Reference Number',
              examples: ['REF-2026-00481'],
            },
            review_comments: {
              type: 'string',
              title: 'Comments (if Reject or Needs More Information)',
            },
            review_outcome: {
              type: 'string',
              default: 'approve',
              title: 'Assessment Outcome',
              oneOf: [
                { const: 'approve', title: 'Approve' },
                { const: 'reject', title: 'Reject' },
                { const: 'needs_more_info', title: 'Needs More Information' },
              ],
            },
          },
        },
        readonly: true,
      },
    },
    {
      id: 'workspace',
      type: 'FORM',
      handles: [
        { command: 'SAVE_AS_DRAFT', label: 'Save as Draft', element: 'secondary_action' },
        { command: 'SUBMISSION', label: 'Submit Form', element: 'primary_action' },
      ],
      payload: {
        schema: {
          type: 'object',
          required: ['applicant_name', 'applicant_address', 'purpose', 'start_date', 'proof_of_address'],
          properties: {
            applicant_name: { type: 'string', title: 'Name of Applicant' },
            applicant_address: { type: 'string', title: 'Address of Applicant' },
            purpose: { type: 'string', title: 'Purpose of the Application' },
            start_date: { type: 'string', format: 'date', title: 'Requested Start Date' },
            proof_of_address: { type: 'string', format: 'file', title: 'Proof of Address' },
            other_details: { type: 'string', title: 'Any Other Details' },
          },
        },
      },
    },
  ],
}
