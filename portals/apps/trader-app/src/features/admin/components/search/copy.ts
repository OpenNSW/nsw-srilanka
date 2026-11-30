import { isAgencyMode } from '@/features/case/mode'
import type { SearchCopy } from '@/features/admin/components/search/ConsignmentSearchCard'

const CONSIGNMENT_COPY: SearchCopy = {
  title: 'Consignment search',
  subtitle: 'Open a consignment a trader has referred you to.',
  idLabel: 'Consignment ID',
  helper: 'Traders find this ID on their consignment list and detail screens. Exact match only.',
  notFound: 'Consignment not found. Check the ID with the trader.',
  error: "Couldn't look up the consignment. Please try again.",
}

const CASE_COPY: SearchCopy = {
  title: 'Case search',
  subtitle: 'Open a case you have been referred to.',
  idLabel: 'Case ID',
  helper: 'The ID is shown on the case list and detail screens. Exact match only.',
  notFound: 'Case not found. Check the ID and try again.',
  error: "Couldn't look up the case. Please try again.",
}

// The search screen's wording, for TNSW consignments or an agency's cases.
export const SEARCH_COPY = isAgencyMode ? CASE_COPY : CONSIGNMENT_COPY

// The dashboard's quick-find card: the same lookup, labelled as in the mockup, with the search
// screen's not-found and error messages.
export const QUICK_FIND_COPY: SearchCopy = {
  ...SEARCH_COPY,
  idLabel: isAgencyMode ? 'Find a case' : 'Find a consignment',
  helper: 'Exact ID match · opens the debugger',
}

// The quick-find card's link to the search tab.
export const SEARCH_LINK_LABEL = isAgencyMode ? 'Go to Case search →' : 'Go to Consignment search →'
