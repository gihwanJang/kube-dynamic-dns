import { act, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../src/api'
import { formatError, formatTime, translate } from '../../src/i18n'
import { isLocale, matchLocale, readStoredLocale, resolveLocale, storageKey, writeStoredLocale } from '../../src/i18n/locale'
import { en, messages } from '../../src/i18n/messages'
import { now, session } from './fixtures'
import { renderApp } from './render'
import { fail, reply } from './server'

afterEach(() => localStorage.clear())

describe('message tables', () => {
  it('every locale has a non-empty message for every English key', () => {
    for (const [locale, table] of Object.entries(messages)) {
      for (const key of Object.keys(en)) {
        expect(table[key as keyof typeof en], `${locale}: ${key}`).toBeTruthy()
      }
    }
  })
})

describe('resolveLocale', () => {
  it('prefers the user, then the stored choice, then the server default, then the browser', () => {
    const browser = ['fr-FR', 'ko-KR']
    expect(resolveLocale({ user: 'ko', stored: 'en', server: 'en', browser })).toBe('ko')
    expect(resolveLocale({ user: '', stored: 'en', server: 'ko', browser })).toBe('en')
    expect(resolveLocale({ stored: null, server: 'en', browser })).toBe('en')
    expect(resolveLocale({ server: '', browser })).toBe('ko')
    expect(resolveLocale({ browser: ['fr'] })).toBe('en')
    expect(resolveLocale({})).toBe('en')
  })

  it('matches language tags by their base language', () => {
    expect(matchLocale('KO-kr')).toBe('ko')
    expect(matchLocale('de')).toBeUndefined()
    expect(matchLocale(undefined)).toBeUndefined()
    expect(isLocale('en')).toBe(true)
    expect(isLocale('xx')).toBe(false)
  })
})

describe('stored locale', () => {
  it('round-trips through localStorage', () => {
    writeStoredLocale('ko')
    expect(readStoredLocale()).toBe('ko')
    expect(localStorage.getItem(storageKey)).toBe('ko')
  })

  it('survives unavailable storage', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    expect(readStoredLocale()).toBeNull()
    expect(() => writeStoredLocale('en')).not.toThrow()
  })
})

describe('formatting helpers', () => {
  it('fills placeholders and keeps unknown ones', () => {
    expect(translate('en', 'app.loading')).toBe('Loading…')
    expect(translate('en', 'dns.form.editTitle', { name: 'api' })).toBe('Edit provider record: api')
    expect(translate('en', 'dns.deleteConfirm', { name: 'api', type: 'A' })).toBe('Delete provider record api (A {content})?')
  })

  it('formats times for the locale', () => {
    expect(formatTime(undefined, 'ko')).toBe('—')
    expect(formatTime(now, 'ko')).toBe(new Date(now).toLocaleString('ko'))
  })

  it('localizes API errors that carry a known code', () => {
    expect(formatError(new ApiError(404, 'record r1: not found', 'not_found'), 'en')).toBe('Not found: record r1: not found')
    expect(formatError(new ApiError(404, 'record r1: not found', 'not_found'), 'ko')).toBe('찾을 수 없습니다: record r1: not found')
    expect(formatError(new ApiError(500, 'internal server error', 'internal'), 'ko')).toBe('서버 내부 오류')
    expect(formatError(new ApiError(403, '', 'forbidden'), 'en')).toBe('You do not have permission')
    expect(formatError(new ApiError(418, 'teapot', 'teapot'), 'en')).toBe('teapot')
    expect(formatError(new ApiError(400, 'plain'), 'en')).toBe('plain')
    expect(formatError('text', 'en')).toBe('text')
  })
})

describe('I18nProvider', () => {
  const records = { 'GET /records': { items: [] } }

  it('renders in English by default and sets the document language', async () => {
    renderApp('/', 'viewer', { ...records, 'GET /config': { default_locale: 'en', locales: ['en', 'ko'] } })
    expect(await screen.findByRole('heading', { name: 'Records' })).toBeInTheDocument()
    expect(document.documentElement.lang).toBe('en')
  })

  it('falls back to the browser language when /config fails', async () => {
    renderApp('/', 'viewer', { ...records, 'GET /config': fail(404, 'not found') })
    // jsdom reports en-US
    expect(await screen.findByRole('link', { name: 'Records' })).toBeInTheDocument()
  })

  it("uses the signed-in user's saved language", async () => {
    const s = session('viewer')
    renderApp('/', 'viewer', {
      ...records,
      'GET /auth/me': { ...s, user: { ...s.user, locale: 'en' } },
    })
    expect(await screen.findByRole('link', { name: 'Records' })).toBeInTheDocument()
  })

  it('switches language before login and remembers it in this browser', async () => {
    const { user } = renderApp('/', null)
    await user.selectOptions(await screen.findByRole('combobox', { name: '언어' }), 'en')
    expect(await screen.findByRole('button', { name: 'Log in' })).toBeInTheDocument()
    expect(localStorage.getItem(storageKey)).toBe('en')
  })

  it('saves the choice to the account when signed in', async () => {
    const { user, server } = renderApp('/', 'viewer', { ...records, 'PUT /auth/locale': {} })
    await user.selectOptions(await screen.findByRole('combobox', { name: '언어' }), 'en')
    expect(await screen.findByRole('link', { name: 'Records' })).toBeInTheDocument()
    await waitFor(() => expect(server.requests('PUT /auth/locale')).toHaveLength(1))
    expect(server.requests('PUT /auth/locale')[0].body).toEqual({ locale: 'en' })
  })

  it('keeps the new language when saving it fails', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {})
    const { user } = renderApp('/', 'viewer', { ...records, 'PUT /auth/locale': reply(500, { error: 'x', code: 'internal' }) })
    await user.selectOptions(await screen.findByRole('combobox', { name: '언어' }), 'en')
    expect(await screen.findByRole('link', { name: 'Records' })).toBeInTheDocument()
    await waitFor(() => expect(log).toHaveBeenCalledOnce())
  })

  it('shows localized API errors', async () => {
    renderApp('/history', 'viewer', {
      'GET /history': reply(400, { error: 'invalid kind "x"', code: 'invalid_argument' }),
      'GET /config': { default_locale: 'en', locales: ['en', 'ko'] },
    })
    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid input: invalid kind "x"')
    await act(async () => {})
  })
})
