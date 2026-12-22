import { expect, type Page } from '@playwright/test'
import { E2E_ADMIN_PASSWORD, E2E_ADMIN_USERNAME } from './global-setup'

/** Log in with the e2e credentials set by global-setup and wait for the workspace. */
export async function login(page: Page) {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Online Mermaid' })).toBeVisible()
  await page.getByLabel('用户名').fill(E2E_ADMIN_USERNAME)
  await page.getByLabel('密码').fill(E2E_ADMIN_PASSWORD)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.getByRole('button', { name: '切换侧栏' })).toBeVisible()
}
