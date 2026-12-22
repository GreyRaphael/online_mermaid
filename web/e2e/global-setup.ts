import { expect } from '@playwright/test'

export const E2E_ADMIN_USERNAME = 'admin'
export const E2E_ADMIN_PASSWORD = 'E2ePassword2026!'

const BASE_URL = 'http://127.0.0.1:18850'

/**
 * Transitions the freshly seeded default password (Admin1984) through the
 * forced password-change API once before the test suite runs.
 */
export default async function globalSetup(): Promise<void> {
  const loginRes = await fetch(`${BASE_URL}/api/auth/login`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: BASE_URL,
    },
    body: JSON.stringify({ username: E2E_ADMIN_USERNAME, password: 'Admin1984' }),
  })
  expect(loginRes.ok).toBe(true)
  const loginBody = (await loginRes.json()) as {
    authenticated: boolean
    mustChangePassword: boolean
  }
  expect(loginBody.authenticated).toBe(true)
  expect(loginBody.mustChangePassword).toBe(true)

  const setCookie = loginRes.headers.get('set-cookie')
  expect(setCookie).toBeTruthy()
  const cookie = setCookie!.split(';', 1)[0]

  // Verify business routes are blocked before changing the default password.
  const blockedRes = await fetch(`${BASE_URL}/api/diagrams`, {
    headers: { Cookie: cookie },
  })
  expect(blockedRes.status).toBe(403)
  const blockedBody = (await blockedRes.json()) as { code: string }
  expect(blockedBody.code).toBe('password_change_required')

  // Complete forced password change so subsequent tests log in normally.
  const changeRes = await fetch(`${BASE_URL}/api/auth/change-password`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Origin: BASE_URL,
      Cookie: cookie,
    },
    body: JSON.stringify({
      currentPassword: 'Admin1984',
      newPassword: E2E_ADMIN_PASSWORD,
    }),
  })
  expect(changeRes.ok).toBe(true)
  const changeBody = (await changeRes.json()) as { mustChangePassword: boolean }
  expect(changeBody.mustChangePassword).toBe(false)
}
