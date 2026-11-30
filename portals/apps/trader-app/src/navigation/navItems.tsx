import { DashboardIcon, MagnifyingGlassIcon } from '@radix-ui/react-icons'
import type { ReactNode } from 'react'
import type { ParseKeysWithoutVariables } from 'i18next'
import { isAgencyMode } from '@/features/case/mode'
import type { Ability } from '@/hooks/useCan'
import { APP_ROUTES, type AppRoute } from '@/navigation/routes'

export interface NavItem {
  labelKey: ParseKeysWithoutVariables
  route: AppRoute
  icon: ReactNode
  // Active only on the route's own path, not on the paths under it: the admin dashboard
  // (/admin) isn't active on the search tab or the debugger.
  exact?: boolean
}

export interface NavGroup {
  labelKey: ParseKeysWithoutVariables
  icon: ReactNode
  items: NavItem[]
}

export type NavItemOrGroup = NavItem | NavGroup

export function isNavGroup(item: NavItemOrGroup): item is NavGroup {
  return 'items' in item
}

// The app's nav destinations, kept as an items/groups structure (not just a
// single link) so a second destination or a grouped section slots in without
// a redesign.
export const NAV_STRUCTURE: NavItemOrGroup[] = [
  {
    labelKey: isAgencyMode ? 'nav.cases' : 'nav.consignments',
    route: APP_ROUTES.consignments,
    icon: <DashboardIcon className="w-4 h-4" />,
  },
  {
    labelKey: 'nav.dashboard',
    route: APP_ROUTES.admin,
    icon: <DashboardIcon className="w-4 h-4" />,
    exact: true,
  },
  {
    labelKey: isAgencyMode ? 'nav.caseSearch' : 'nav.consignmentSearch',
    route: APP_ROUTES.adminSearch,
    icon: <MagnifyingGlassIcon className="w-4 h-4" />,
  },
]

// The destinations in structure whose route's ability can permits. A group
// left with no items is dropped.
export function permittedNav(structure: NavItemOrGroup[], can: (ability: Ability) => boolean): NavItemOrGroup[] {
  return structure.flatMap((item): NavItemOrGroup[] => {
    if (!isNavGroup(item)) return can(item.route.ability) ? [item] : []
    const items = item.items.filter((child) => can(child.route.ability))
    return items.length > 0 ? [{ ...item, items }] : []
  })
}

// The path of the first permitted destination in nav order, or null when there
// is none.
export function firstPermittedPath(structure: NavItemOrGroup[], can: (ability: Ability) => boolean): string | null {
  const first = permittedNav(structure, can)[0]
  if (!first) return null
  return isNavGroup(first) ? first.items[0].route.path : first.route.path
}

// Where / sends a signed-in user: an admin always lands on the admin dashboard,
// even with other abilities too; anyone else on the first destination they may
// open. Null when there is none.
export function homePath(structure: NavItemOrGroup[], can: (ability: Ability) => boolean): string | null {
  if (can(APP_ROUTES.admin.ability)) return APP_ROUTES.admin.path
  return firstPermittedPath(structure, can)
}
