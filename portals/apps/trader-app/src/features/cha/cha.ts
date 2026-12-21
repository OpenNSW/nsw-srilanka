import { http } from '@portals/platform'
import type { PaginatedResponse } from '@portals/platform'
import { API_BASE_URL } from '@/constants'
import type { SearchService } from '@opennsw/jsonforms-renderers'

const LIMIT = 20

// CHA_ROLE is the company role of a company a trader may pick as their CHA.
const CHA_ROLE = 'cha'

interface CompanySummary {
  id: string
  name: string
  roles: string[]
}

export const chaSearchService: SearchService = {
  async search({ query, cursor, signal }) {
    const offset = (cursor as number) ?? 0
    const { data } = await http.request<PaginatedResponse<CompanySummary>>({
      url: `${API_BASE_URL}/api/v1/companies`,
      params: { role: CHA_ROLE, name: query || undefined, offset, limit: LIMIT },
      attachToken: true,
      signal,
    })
    const nextOffset = offset + data.items.length
    return {
      options: data.items.map((c) => ({ id: c.id, name: c.name })),
      nextCursor: nextOffset < data.total ? nextOffset : undefined,
    }
  },
}
