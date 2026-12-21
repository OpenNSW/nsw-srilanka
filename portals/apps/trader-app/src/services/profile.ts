import { http } from '@portals/platform'
import { API_BASE_URL } from '@/constants'

export interface CompanyProfile {
  id: string
  name: string
  roles: string[]
}

export interface UserProfile {
  id: string
  email: string
  phoneNumber: string
  data: unknown
  createdAt: string
  updatedAt: string
  company?: CompanyProfile
}

export async function getProfile(signal?: AbortSignal): Promise<UserProfile> {
  const { data } = await http.request<UserProfile>({
    url: `${API_BASE_URL}/api/v1/users/me`,
    attachToken: true,
    signal,
  })
  return data
}
