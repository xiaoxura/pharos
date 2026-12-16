export type AdminTab = 'nodes' | 'probes' | 'alerts' | 'incidents' | 'mcp' | 'settings'
export type SettingsSection = 'general' | 'security' | 'storage'

export type AppRoute =
  | { page: 'dashboard' }
  | { page: 'status' }
  | { page: 'detail'; nodeId: string }
  | { page: 'admin'; adminTab: AdminTab; settingsSection: SettingsSection }

const VALID_ADMIN_TABS = new Set<AdminTab>(['nodes', 'probes', 'alerts', 'incidents', 'mcp', 'settings'])
const VALID_SETTINGS_SECTIONS = new Set<SettingsSection>(['general', 'security', 'storage'])

export function parseRoute(pathname = window.location.pathname, search = window.location.search): AppRoute {
  const clean = pathname.replace(/\/+$/, '') || '/'

  if (clean === '/admin' || clean.startsWith('/admin/')) {
    const seg = clean.slice('/admin'.length).replace(/^\/+/, '').split('/')[0] ?? ''
    const adminTab: AdminTab = VALID_ADMIN_TABS.has(seg as AdminTab) ? (seg as AdminTab) : 'nodes'
    const params = new URLSearchParams(search)
    const secRaw = params.get('section') ?? ''
    const settingsSection: SettingsSection = VALID_SETTINGS_SECTIONS.has(secRaw as SettingsSection)
      ? (secRaw as SettingsSection)
      : 'general'
    return { page: 'admin', adminTab, settingsSection }
  }

  if (clean === '/status') {
    return { page: 'status' }
  }

  if (clean.startsWith('/nodes/')) {
    const nodeId = decodeURIComponent(clean.slice('/nodes/'.length).split('/')[0] ?? '')
    if (nodeId) {
      return { page: 'detail', nodeId }
    }
  }

  return { page: 'dashboard' }
}

export function buildRouteUrl(route: AppRoute): string {
  if (route.page === 'status') {
    return '/status'
  }
  if (route.page === 'detail') {
    return `/nodes/${encodeURIComponent(route.nodeId)}`
  }
  if (route.page === 'admin') {
    const base = route.adminTab === 'nodes' ? '/admin' : `/admin/${route.adminTab}`
    if (route.adminTab === 'settings' && route.settingsSection !== 'general') {
      return `${base}?section=${route.settingsSection}`
    }
    return base
  }
  return '/'
}

export function pushRoute(route: AppRoute, replace = false): void {
  const target = buildRouteUrl(route)
  const current = window.location.pathname + window.location.search
  if (current === target) return
  if (replace) {
    window.history.replaceState(null, '', target)
  } else {
    window.history.pushState(null, '', target)
  }
}
