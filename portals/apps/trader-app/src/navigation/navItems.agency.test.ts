import { describe, expect, it, vi } from 'vitest'
import type { Ability } from '@/hooks/useCan'
import { NAV_STRUCTURE, firstPermittedPath, isNavGroup, permittedNav, type NavItem } from '@/navigation/navItems'

// An agency deployment searches cases. isAgencyMode is read once as the nav module loads, so
// this case gets a file of its own.
vi.mock('@/features/case/mode', () => ({ isAgencyMode: true }))

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

const granting =
  (...granted: Ability[]) =>
  (ability: Ability) =>
    granted.includes(ability)

const navPaths = (can: (ability: Ability) => boolean) =>
  permittedNav(NAV_STRUCTURE, can).flatMap((item) =>
    isNavGroup(item) ? item.items.map((child) => child.route.path) : [item.route.path],
  )

describe('the nav in an agency', () => {
  it('lists the cases for an officer, and lands them there', () => {
    expect(navPaths(granting('consignment.view'))).toEqual(['/cases'])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('consignment.view'))).toBe('/cases')
  })

  it('lists the case search for an admin, and lands them there', () => {
    // An agency's admin role grants only the admin scopes (onboarding-agency-mode-agencies.md).
    expect(navPaths(granting('admin.view'))).toEqual(['/admin'])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('admin.view'))).toBe('/admin')
    const search = permittedNav(NAV_STRUCTURE, granting('admin.view'))[0] as NavItem
    expect(search.labelKey).toBe('nav.caseSearch')
  })

  it('lists both for a user with both roles, and lands them on the cases', () => {
    expect(navPaths(granting('consignment.view', 'admin.view'))).toEqual(['/cases', '/admin'])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('consignment.view', 'admin.view'))).toBe('/cases')
  })
})
