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
import { afterEach, describe, expect, test, vi } from 'vitest'

import {
  CHUNK_RELOAD_KEY,
  CHUNK_RELOAD_WINDOW_MS,
  claimChunkReload,
  installChunkReloadListener,
  isChunkLoadError,
  pageReloader,
  shouldReloadForChunkError,
} from '../chunk-reload'

function chunkError(): Error {
  const error = new Error(
    'Loading chunk 63898 failed.\n(missing: https://example.com/static/js/async/63898.42a36b960d.js)'
  )
  error.name = 'ChunkLoadError'
  return error
}

afterEach(() => {
  sessionStorage.clear()
  vi.restoreAllMocks()
})

describe('isChunkLoadError', () => {
  test('recognizes webpack/rspack chunk load failures', () => {
    expect(isChunkLoadError(chunkError())).toBe(true)
    expect(isChunkLoadError(new Error('Loading CSS chunk 12 failed.'))).toBe(
      true
    )
  })

  test('recognizes native dynamic import failures from browsers', () => {
    expect(
      isChunkLoadError(
        new TypeError(
          'Failed to fetch dynamically imported module: https://x/a.js'
        )
      )
    ).toBe(true)
    expect(
      isChunkLoadError(new TypeError('Importing a module script failed.'))
    ).toBe(true)
    expect(
      isChunkLoadError(
        new TypeError('error loading dynamically imported module')
      )
    ).toBe(true)
  })

  test('ignores ordinary errors and non-errors', () => {
    expect(isChunkLoadError(new Error('Request failed with status 500'))).toBe(
      false
    )
    expect(isChunkLoadError(undefined)).toBe(false)
    expect(isChunkLoadError('Loading chunk 1 failed')).toBe(false)
  })
})

describe('claimChunkReload', () => {
  test('first chunk failure claims a reload and records it in session storage', () => {
    expect(claimChunkReload(chunkError(), sessionStorage, 1_000_000)).toBe(true)
    expect(sessionStorage.getItem(CHUNK_RELOAD_KEY)).toBe('1000000')
  })

  test('a failure right after the reload does not reload again', () => {
    expect(claimChunkReload(chunkError(), sessionStorage, 1_000_000)).toBe(true)
    expect(
      claimChunkReload(chunkError(), sessionStorage, 1_000_000 + 5_000)
    ).toBe(false)
  })

  test('a later deploy can trigger a new reload once the window has passed', () => {
    expect(claimChunkReload(chunkError(), sessionStorage, 1_000_000)).toBe(true)
    expect(
      claimChunkReload(
        chunkError(),
        sessionStorage,
        1_000_000 + CHUNK_RELOAD_WINDOW_MS + 1
      )
    ).toBe(true)
  })

  test('non-chunk errors never reload', () => {
    expect(claimChunkReload(new Error('boom'), sessionStorage, 1_000_000)).toBe(
      false
    )
    expect(sessionStorage.getItem(CHUNK_RELOAD_KEY)).toBeNull()
  })

  test('without usable session storage it does not reload (avoids loops)', () => {
    const broken = {
      getItem: () => {
        throw new Error('denied')
      },
      setItem: () => {
        throw new Error('denied')
      },
    } as unknown as Storage
    expect(claimChunkReload(chunkError(), broken, 1_000_000)).toBe(false)
    expect(claimChunkReload(chunkError(), null, 1_000_000)).toBe(false)
  })
})

describe('installChunkReloadListener', () => {
  function rejection(reason: unknown): Event {
    const event = new Event('unhandledrejection', { cancelable: true })
    Object.assign(event, { reason })
    return event
  }

  test('an unhandled chunk failure outside the router reloads the page once', () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => {})
    const uninstall = installChunkReloadListener()
    try {
      window.dispatchEvent(rejection(chunkError()))
      window.dispatchEvent(rejection(chunkError()))
      expect(reload).toHaveBeenCalledTimes(1)
    } finally {
      uninstall()
    }
  })

  test('unrelated unhandled rejections do not reload', () => {
    const reload = vi.spyOn(pageReloader, 'reload').mockImplementation(() => {})
    const uninstall = installChunkReloadListener()
    try {
      window.dispatchEvent(rejection(new Error('network down')))
      expect(reload).not.toHaveBeenCalled()
    } finally {
      uninstall()
    }
  })
})

describe('shouldReloadForChunkError', () => {
  test('is read-only so a discarded render cannot use up the reload', () => {
    expect(shouldReloadForChunkError(chunkError())).toBe(true)
    expect(shouldReloadForChunkError(chunkError())).toBe(true)
    expect(sessionStorage.getItem(CHUNK_RELOAD_KEY)).toBeNull()
  })

  test('is false right after a reload was claimed', () => {
    expect(claimChunkReload(chunkError(), sessionStorage, Date.now())).toBe(
      true
    )
    expect(shouldReloadForChunkError(chunkError())).toBe(false)
  })
})
