export interface ResolvedEndpoint {
  origin: string
  host: string
  port: number
  isTLS: boolean
  fromConfig: boolean
}

/**
 * Resolves the configured public domain/IP URL (or falls back to window.location.origin)
 * into clean { origin, host, port, isTLS } parts for agent deploy commands & MCP URLs.
 */
export function resolveEndpoint(publicUrl?: string): ResolvedEndpoint {
  const raw = (publicUrl ?? '').trim()
  if (raw) {
    let candidate = raw
    if (!/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(candidate)) {
      const hostPart = candidate.split('/')[0] ?? candidate
      const hasPort = /:\d+$/.test(hostPart) && !hostPart.endsWith(']')
      const cleanHost = hostPart.replace(/:\d+$/, '').replace(/^\[|\]$/g, '')
      const isIPv4 = /^\d{1,3}(\.\d{1,3}){3}$/.test(cleanHost)
      const isIPv6 = cleanHost.includes(':')
      const isLocal = cleanHost === 'localhost' || isIPv4 || isIPv6
      const scheme = hasPort ? (hostPart.endsWith(':443') ? 'https' : 'http') : isLocal ? 'http' : 'https'
      candidate = `${scheme}://${candidate}`
    }
    try {
      const u = new URL(candidate)
      const cleanHost = u.hostname.replace(/^\[|\]$/g, '')
      const path = u.pathname.replace(/\/+$/, '')
      const safeHost = /^[A-Za-z0-9._:-]+$/.test(cleanHost)
      const safePath = /^[A-Za-z0-9._/-]*$/.test(path)
      if (
        (u.protocol === 'http:' || u.protocol === 'https:') &&
        cleanHost &&
        safeHost &&
        safePath &&
        !u.username &&
        !u.password &&
        !u.search &&
        !u.hash
      ) {
        const isTLS = u.protocol === 'https:'
        const port = u.port ? Number(u.port) : isTLS ? 443 : 80
        return {
          origin: `${u.origin}${path}`,
          host: cleanHost,
          port,
          isTLS,
          fromConfig: true,
        }
      }
    } catch {
      // Fall back to current window origin below.
    }
  }

  const isTLS = window.location.protocol === 'https:'
  const port = window.location.port ? Number(window.location.port) : isTLS ? 443 : 80
  return {
    origin: window.location.origin,
    host: window.location.hostname || '127.0.0.1',
    port,
    isTLS,
    fromConfig: false,
  }
}
