import { describe, expect, it, vi } from 'vitest'
import type { Ability } from '@/hooks/useCan'
import {
  NAV_STRUCTURE,
  firstPermittedPath,
  homePath,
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

describe('homePath', () => {
  it('is the admin dashboard for an admin, even one who may open other destinations', () => {
    expect(homePath(structure, granting('admin.view'))).toBe('/admin')
    expect(homePath(structure, granting('consignment.view', 'admin.view'))).toBe('/admin')
  })

  it('is the first permitted destination for anyone else', () => {
    expect(homePath(structure, granting('consignment.view'))).toBe('/consignments')
    expect(homePath(structure, granting('task.view'))).toBeNull()
  })
})

describe('NAV_STRUCTURE', () => {
  const labels = (can: (ability: Ability) => boolean) =>
    permittedNav(NAV_STRUCTURE, can).flatMap((item) =>
      isNavGroup(item) ? item.items.map((child) => child.labelKey) : [item.labelKey],
    )

  it('gives an admin the Dashboard and Consignment search tabs', () => {
    expect(labels(granting('admin.view'))).toEqual(['nav.dashboard', 'nav.consignmentSearch'])
    const admin = permittedNav(NAV_STRUCTURE, granting('admin.view')) as NavItem[]
    expect(admin.map((item) => item.route.path)).toEqual(['/admin', '/admin/search'])
  })

  it('gives a trader neither admin tab', () => {
    expect(labels(granting('consignment.view', 'task.view'))).toEqual(['nav.consignments'])
  })
})
