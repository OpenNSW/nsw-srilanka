import type { LookupFormCopy } from '@portals/ui'
import { isAgencyMode } from '@/features/case/mode'

// A search screen's heading and its lookup's wording.
export interface SearchCopy {
  title: string
  subtitle: string
  lookup: LookupFormCopy
}

const CONSIGNMENT_COPY: SearchCopy = {
  title: 'Consignment search',
  subtitle: 'Open a consignment a trader has referred you to.',
  lookup: {
    label: 'Consignment ID',
    placeholder: 'e.g. 0b6f3c2e-…',
    helper: 'Traders find this ID on their consignment list and detail screens. Exact match only.',
    notFound: 'Consignment not found. Check the ID with the trader.',
    error: "Couldn't look up the consignment. Please try again.",
  },
}

const CASE_COPY: SearchCopy = {
  title: 'Case search',
  subtitle: 'Open a case you have been referred to.',
  lookup: {
    label: 'Case ID',
    placeholder: 'e.g. 0b6f3c2e-…',
    helper: 'The ID is shown on the case list and detail screens. Exact match only.',
    notFound: 'Case not found. Check the ID and try again.',
    error: "Couldn't look up the case. Please try again.",
  },
}

// The search screen's wording, for TNSW consignments or an agency's cases.
export const SEARCH_COPY = isAgencyMode ? CASE_COPY : CONSIGNMENT_COPY

// The dashboard's quick-find card: the same lookup, labelled as in the mockup, with the search
// screen's not-found and error messages.
export const QUICK_FIND_COPY: LookupFormCopy = {
  ...SEARCH_COPY.lookup,
  label: isAgencyMode ? 'Find a case' : 'Find a consignment',
  helper: 'Exact ID match · opens the debugger',
}

// The dashboard's subtitle, naming consignments or an agency's cases.
export const DASHBOARD_SUBTITLE = isAgencyMode
  ? 'Operational overview of cases and workflows.'
  : 'Operational overview of consignments and workflows.'

// The quick-find card's link to the search tab.
export const SEARCH_LINK_LABEL = isAgencyMode ? 'Go to Case search →' : 'Go to Consignment search →'
