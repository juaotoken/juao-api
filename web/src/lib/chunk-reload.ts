/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

/**
 * Recovery for stale code chunks after a redeploy.
 *
 * Route code is split into hashed chunks that load on first navigation. When
 * a tab opened before a deploy navigates to a page it has not loaded yet, the
 * old chunk no longer exists and loading it fails. Reloading the page once
 * fetches the new build. A timestamp in sessionStorage limits this to one
 * reload per window so a chunk that keeps failing shows the error page instead
 * of reloading forever.
 */

export const CHUNK_RELOAD_KEY = 'app:chunk-reload-at'
export const CHUNK_RELOAD_WINDOW_MS = 30_000

const CHUNK_ERROR_PATTERNS = [
  /Loading (CSS )?chunk [^\s]+ failed/i,
  /Failed to fetch dynamically imported module/i,
  /error loading dynamically imported module/i,
  /Importing a module script failed/i,
]

/** True when the error means a code chunk of this build could not be loaded. */
export function isChunkLoadError(error: unknown): boolean {
  if (!(error instanceof Error)) return false
  if (error.name === 'ChunkLoadError') return true
  return CHUNK_ERROR_PATTERNS.some((pattern) => pattern.test(error.message))
}

/**
 * Decide whether this error should trigger a page reload, and record the
 * attempt. Returns false for non-chunk errors, when a reload already happened
 * within the window, or when session storage is unavailable (no way to stop a
 * reload loop).
 */
export function claimChunkReload(
  error: unknown,
  storage: Storage | null,
  now: number
): boolean {
  if (!isChunkLoadError(error) || !storage) return false
  try {
    const last = Number(storage.getItem(CHUNK_RELOAD_KEY) ?? 0)
    if (last > 0 && now - last < CHUNK_RELOAD_WINDOW_MS) return false
    storage.setItem(CHUNK_RELOAD_KEY, String(now))
    return true
  } catch {
    return false
  }
}

function browserSessionStorage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.sessionStorage
  } catch {
    return null
  }
}

/** Indirection so tests can observe reloads (jsdom cannot reload). */
export const pageReloader = {
  reload: () => window.location.reload(),
}

/**
 * Read-only check used during render: true when the error is a stale chunk and
 * no reload was attempted within the window. Does not record anything, so a
 * render that React discards cannot use up the single reload.
 */
export function shouldReloadForChunkError(error: unknown): boolean {
  if (!isChunkLoadError(error)) return false
  const storage = browserSessionStorage()
  if (!storage) return false
  try {
    const last = Number(storage.getItem(CHUNK_RELOAD_KEY) ?? 0)
    return !(last > 0 && Date.now() - last < CHUNK_RELOAD_WINDOW_MS)
  } catch {
    return false
  }
}

/** claimChunkReload against this tab's session storage and the current time. */
export function claimChunkReloadNow(error: unknown): boolean {
  return claimChunkReload(error, browserSessionStorage(), Date.now())
}

/**
 * Reload once for a stale chunk. Returns true when a reload was started, in
 * which case the caller should render nothing.
 */
export function reloadForChunkError(error: unknown): boolean {
  if (!claimChunkReloadNow(error)) return false
  pageReloader.reload()
  return true
}

/**
 * Catch chunk failures that never reach a router error boundary, such as
 * lazily loaded components inside dialogs. Returns a cleanup function.
 */
export function installChunkReloadListener(): () => void {
  const onRejection = (event: PromiseRejectionEvent) => {
    if (reloadForChunkError(event.reason)) event.preventDefault()
  }
  const onError = (event: ErrorEvent) => {
    if (reloadForChunkError(event.error)) event.preventDefault()
  }
  window.addEventListener('unhandledrejection', onRejection)
  window.addEventListener('error', onError)
  return () => {
    window.removeEventListener('unhandledrejection', onRejection)
    window.removeEventListener('error', onError)
  }
}
