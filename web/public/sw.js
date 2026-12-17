// Pharos PWA service worker.
//
// - Navigations: network-first, falling back to the cached shell when offline.
// - Hashed build output (/assets/*) and fonts: cache-first. These URLs are
//   immutable, and keeping recent ones lets tabs opened before an update still
//   lazy-load their chunks. The cache is bounded (oldest entries evicted).
// - Other static files (logo, favicon, PWA icons): stale-while-revalidate, so
//   updated icons show up on the next visit.
// - Only real, non-HTML responses are cached. Before v3 a missing chunk came
//   back as index.html with 200 and was cached under the JS URL; bumping the
//   cache names drops those poisoned entries.
const SHELL_CACHE = 'pharos-shell-v3'
const ASSET_CACHE = 'pharos-assets-v3'
const KEEP = new Set([SHELL_CACHE, ASSET_CACHE])
const MAX_ASSET_ENTRIES = 80
const CORE = ['/', '/manifest.webmanifest', '/favicon.png', '/logo.png', '/pwa-192.png', '/pwa-512.png']

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(SHELL_CACHE)
      .then((cache) => cache.addAll(CORE).catch(() => undefined))
      .then(() => self.skipWaiting()),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => !KEEP.has(k)).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

function isCacheable(res, { allowHTML = false } = {}) {
  if (!res || !res.ok || res.type === 'opaque') return false
  const type = (res.headers.get('content-type') || '').toLowerCase()
  return allowHTML || !type.startsWith('text/html')
}

async function trimCache(name, max) {
  const cache = await caches.open(name)
  const keys = await cache.keys() // insertion order: oldest first
  if (keys.length <= max) return
  await Promise.all(keys.slice(0, keys.length - max).map((k) => cache.delete(k)))
}

async function putInCache(name, req, res) {
  try {
    const cache = await caches.open(name)
    await cache.put(req, res)
    if (name === ASSET_CACHE) await trimCache(ASSET_CACHE, MAX_ASSET_ENTRIES)
  } catch {
    // Quota or storage errors: caching is best-effort.
  }
}

self.addEventListener('fetch', (event) => {
  const req = event.request
  if (req.method !== 'GET') return
  const url = new URL(req.url)
  if (url.origin !== self.location.origin) return
  // Never cache live APIs, metrics scraping, MCP, downloads or install scripts.
  if (
    url.pathname.startsWith('/api/') ||
    url.pathname === '/mcp' ||
    url.pathname === '/metrics' ||
    url.pathname.startsWith('/downloads/') ||
    url.pathname.startsWith('/install-agent.sh')
  ) {
    return
  }

  if (req.mode === 'navigate') {
    event.respondWith(
      fetch(req)
        .then((res) => {
          if (isCacheable(res, { allowHTML: true })) {
            event.waitUntil(putInCache(SHELL_CACHE, '/', res.clone()))
          }
          return res
        })
        .catch(() => caches.match('/').then((cached) => cached || Response.error())),
    )
    return
  }

  if (url.pathname.startsWith('/assets/') || url.pathname.startsWith('/fonts/')) {
    event.respondWith(
      caches.match(req).then((cached) => {
        if (cached) return cached
        return fetch(req).then((res) => {
          if (isCacheable(res)) event.waitUntil(putInCache(ASSET_CACHE, req, res.clone()))
          return res
        })
      }),
    )
    return
  }

  if (/\.(png|svg|ico|webmanifest)$/.test(url.pathname)) {
    event.respondWith(
      caches.match(req).then((cached) => {
        const network = fetch(req)
          .then((res) => {
            if (isCacheable(res)) event.waitUntil(putInCache(SHELL_CACHE, req, res.clone()))
            return res
          })
          .catch(() => cached || Response.error())
        if (cached) {
          event.waitUntil(network.catch(() => undefined))
          return cached
        }
        return network
      }),
    )
  }
})
