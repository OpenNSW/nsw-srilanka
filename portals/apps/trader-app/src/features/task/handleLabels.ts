import type { TFunction } from 'i18next'
import type { Handle } from '@/features/zone/types'

// The translation keys of the handle labels this deployment's tasks use.
export const HANDLE_LABEL_KEYS = {
  'Save as Draft': 'tasks.handles.saveAsDraft',
  Continue: 'tasks.handles.continue',
  'Continue >': 'tasks.handles.continue',
  'Save & Continue': 'tasks.handles.saveAndContinue',
  'Complete Selection': 'tasks.handles.completeSelection',
  'Proceed to Payment': 'tasks.handles.proceedToPayment',
  'Submit Application': 'tasks.handles.submitApplication',
  'Submit application': 'tasks.handles.submitApplication',
  'Submit Decision': 'tasks.handles.submitDecision',
  'Submit decision': 'tasks.handles.submitDecision',
  Done: 'tasks.handles.done',
  'Upload Documents': 'tasks.handles.uploadDocuments',
  'Submit Documents': 'tasks.handles.submitDocuments',
  Submit: 'tasks.handles.submit',
  'Schedule Inspection': 'tasks.handles.scheduleInspection',
  'Acknowledge Amendment': 'tasks.handles.acknowledgeAmendment',
  Consolidate: 'tasks.handles.consolidate',
  'Look Again': 'tasks.handles.lookAgain',
  Verify: 'tasks.handles.verify',
  'Submit Blend Sheet': 'tasks.handles.submitBlendSheet',
  'Submit Boat Note': 'tasks.handles.submitBoatNote',
  'Submit CDN Application': 'tasks.handles.submitCDNApplication',
  'Submit Certificates': 'tasks.handles.submitCertificates',
  'Submit CusDec Application': 'tasks.handles.submitCusDecApplication',
  'Submit Inspection Schedule': 'tasks.handles.submitInspectionSchedule',
  'Submit Payment Slip': 'tasks.handles.submitPaymentSlip',
  'Submit Receipt': 'tasks.handles.submitReceipt',
  'Submit Response': 'tasks.handles.submitResponse',
  'Submit Treatment Request': 'tasks.handles.submitTreatmentRequest',
  'Submit inspection outcome': 'tasks.handles.submitInspectionOutcome',
  'Submit to the Export Division': 'tasks.handles.submitToExportDivision',
  'Fetch Pre-advised Containers': 'tasks.handles.fetchPreAdvisedContainers',
  'Generate Invoice': 'tasks.handles.generateInvoice',
  'Raise Service Order': 'tasks.handles.raiseServiceOrder',
  'Raise Sundry Order': 'tasks.handles.raiseSundryOrder',
} as const

// translatedHandleLabel names a handle in the app's language: the translation
// of a label in HANDLE_LABEL_KEYS, the app's name for a draft action, or else
// the handle's own label.
export function translatedHandleLabel(handle: Handle, t: TFunction): string {
  const trimmed = handle.label.trim()
  if (trimmed in HANDLE_LABEL_KEYS) {
    const key = HANDLE_LABEL_KEYS[trimmed as keyof typeof HANDLE_LABEL_KEYS]
    const translated = t(key)
    if (translated) {
      return String(translated)
    }
  }
  if (handle.element === 'draft_action') {
    const draftText = t('tasks.handles.saveAsDraft')
    if (draftText) {
      return String(draftText)
    }
  }
  return handle.label
}
