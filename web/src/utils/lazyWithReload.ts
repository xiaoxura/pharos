import { lazy, type ComponentType, type LazyExoticComponent } from 'react'

const RELOAD_KEY = 'pharos_chunk_reload_at'
// Never reload more than once in this window, so a genuinely broken chunk
// cannot cause a reload loop, while a later update in the same session still recovers.
const RELOAD_GUARD_MS = 30_000

function isChunkLoadError(err: unknown): boolean {
  const msg = err instanceof Error ? `${err.name} ${err.message}` : String(err)
  return /dynamically imported module|Importing a module script failed|error loading dynamically imported module|ChunkLoadError|Failed to fetch/i.test(
    msg,
  )
}

/**
 * Like React.lazy, but when a code-split chunk fails to load (typically because the
 * controller was updated and the old hashed chunk no longer exists) it reloads the
 * page once to pick up the new build instead of showing the error boundary.
 */
export function lazyWithReload<T extends ComponentType<any>>(
  load: () => Promise<{ default: T }>,
): LazyExoticComponent<T> {
  return lazy(() =>
    load().catch((err: unknown) => {
      if (!isChunkLoadError(err)) throw err
      let last = 0
      try {
        last = Number(sessionStorage.getItem(RELOAD_KEY) || 0)
      } catch {
        // sessionStorage unavailable (private mode); fall through to a single attempt.
      }
      if (Date.now() - last < RELOAD_GUARD_MS) throw err
      try {
        sessionStorage.setItem(RELOAD_KEY, String(Date.now()))
      } catch {
        // ignore
      }
      window.location.reload()
      // Keep Suspense pending until the reload happens.
      return new Promise<{ default: T }>(() => {})
    }),
  )
}
