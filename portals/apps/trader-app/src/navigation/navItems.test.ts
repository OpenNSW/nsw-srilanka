import { describe, expect, it, vi } from 'vitest'
import type { Ability } from '@/hooks/useCan'
import {
  NAV_STRUCTURE,
  firstPermittedPath,
  isNavGroup,
  permittedNav,
  type NavItem,
  type NavItemOrGroup,
} from '@/navigation/navItems'

// config.js sets this in the app; @/constants reads it as it loads.
vi.hoisted(() => {
  window.__APP_CONFIG__ = { API_BASE_URL: 'http://api.test' }
})

const consignments: NavItem = {
  labelKey: 'nav.consignments',
  route: { path: '/consignments', ability: 'consignment.view' },
  icon: null,
}
const engineStatus: NavItem = {
  labelKey: 'nav.menu',
  route: { path: '/admin', ability: 'admin.view' },
  icon: null,
}
const adminGroup: NavItemOrGroup = { labelKey: 'nav.menu', icon: null, items: [engineStatus] }
const structure: NavItemOrGroup[] = [consignments, adminGroup]

const granting =
  (...granted: Ability[]) =>
  (ability: Ability) =>
    granted.includes(ability)

describe('permittedNav', () => {
  it('keeps only the destinations whose ability is granted', () => {
    expect(permittedNav(structure, granting('consignment.view'))).toEqual([consignments])
    expect(permittedNav(structure, granting('consignment.view', 'admin.view'))).toEqual(structure)
  })

  it('drops a group left with no destinations', () => {
    expect(permittedNav(structure, granting())).toEqual([])
  })
})

describe('firstPermittedPath', () => {
  it('is the first destination the user may open, in nav order', () => {
    expect(firstPermittedPath(structure, granting('consignment.view', 'admin.view'))).toBe('/consignments')
    expect(firstPermittedPath(structure, granting('admin.view'))).toBe('/admin')
  })

  it('is null when the user may open none', () => {
    expect(firstPermittedPath(structure, granting('task.view'))).toBeNull()
  })
})

const navPaths = (can: (ability: Ability) => boolean) =>
  permittedNav(NAV_STRUCTURE, can).flatMap((item) =>
    isNavGroup(item) ? item.items.map((child) => child.route.path) : [item.route.path],
  )

describe('NAV_STRUCTURE', () => {
  it('lists the consignments for a trader, CHA or officer, and lands them there', () => {
    expect(navPaths(granting('consignment.view'))).toEqual(['/consignments'])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('consignment.view'))).toBe('/consignments')
  })

  it('lists the dashboard and consignment search for an admin, and lands them on the dashboard', () => {
    expect(navPaths(granting('admin.view'))).toEqual(['/admin', '/admin/search'])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('admin.view'))).toBe('/admin')
  })

  it('lists all three for a user with both roles, and lands them on the consignments', () => {
    expect(navPaths(granting('consignment.view', 'admin.view'))).toEqual(['/consignments', '/admin', '/admin/search'])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('consignment.view', 'admin.view'))).toBe('/consignments')
  })

  it('labels the admin entries', () => {
    const [dashboard, search] = permittedNav(NAV_STRUCTURE, granting('admin.view')) as NavItem[]
    expect(dashboard.labelKey).toBe('nav.dashboard')
    expect(search.labelKey).toBe('nav.consignmentSearch')
  })

  it('lists nothing, and has no landing page, for a user with neither', () => {
    expect(navPaths(granting('profile.view'))).toEqual([])
    expect(firstPermittedPath(NAV_STRUCTURE, granting('profile.view'))).toBeNull()
  })
})
