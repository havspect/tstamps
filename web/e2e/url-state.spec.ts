import { expect, test, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const state = JSON.parse(
  readFileSync(fileURLToPath(new URL('./.state.json', import.meta.url)), 'utf8'),
) as { port: number; password: string; workspaceSlug: string }
const baseURL = `http://127.0.0.1:${state.port}`
const workspace = `/w/${state.workspaceSlug}`

test.use({ baseURL })

async function signIn(page: Page) {
  await page.goto(`${workspace}/login`)
  await page.getByLabel('Email').fill('admin@example.com')
  await page.getByLabel('Password').fill(state.password)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Timeline' })).toBeVisible()
}

// Web Awesome selects keep the chosen value and its label inside the custom
// element, so read the element instead of a native form control.
const range = (page: Page, id: string) => page.locator(`#${id}`)

test('reports read their filters from the URL', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/reports?preset=last-week&by=week`)

  await expect(page.getByRole('heading', { name: 'Reports' })).toBeVisible()
  await expect(range(page, 'report-range')).toContainText('Last week')
  await expect(page.getByRole('button', { name: /Week.*selected/ })).toBeVisible()

  // A reload, a copied URL and a bookmark all show the same view.
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Reports' })).toBeVisible()
  await expect(range(page, 'report-range')).toContainText('Last week')
  await expect(page.getByRole('button', { name: /Week.*selected/ })).toBeVisible()
})

test('a reports filter change replaces the history entry', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/reports?preset=last-week&by=week`)
  await expect(page.getByRole('button', { name: /Week.*selected/ })).toBeVisible()
  await expect(page.getByText('Loading report…')).toBeHidden()

  const entries = await page.evaluate(() => history.length)
  // One change reads the report once: the query effect must not reload it.
  let reportReads = 0
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === `${workspace}/api/v1/reports`) reportReads++
  })
  const loaded = page.waitForResponse(
    (response) => new URL(response.url()).pathname === `${workspace}/api/v1/reports`,
  )
  await page.getByRole('button', { name: 'Month' }).click()

  await expect(page).toHaveURL(`${workspace}/reports?preset=last-week&by=month`)
  await expect(page.getByRole('button', { name: /Month.*selected/ })).toBeVisible()
  await loaded
  // A filter is view state, not a new place: typing one must not fill the back stack.
  expect(await page.evaluate(() => history.length)).toBe(entries)
  expect(reportReads).toBe(1)
})

test('a reports URL the page cannot use falls back to this week', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/reports?preset=last-decade&by=decade`)

  await expect(page.getByRole('heading', { name: 'Reports' })).toBeVisible()
  await expect(page).toHaveURL(`${workspace}/reports?preset=this-week&by=day`)
  await expect(page.getByRole('button', { name: /Day.*selected/ })).toBeVisible()
})

test('the back button returns to the filters the URL carried', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/reports?preset=last-month`)
  await expect(range(page, 'report-range')).toContainText('Last month')

  // The nav link pushes a new entry with no filters; the page falls back to
  // this week without touching the entry behind it.
  await page.getByRole('link', { name: 'Reports' }).click()
  await expect(page).toHaveURL(`${workspace}/reports?preset=this-week&by=day`)
  await expect(range(page, 'report-range')).toContainText('This week')

  await page.evaluate(() => history.back())
  await expect(page).toHaveURL(`${workspace}/reports?preset=last-month&by=week`)
  await expect(range(page, 'report-range')).toContainText('Last month')
})

test('my hours read their range from the URL', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/my-hours?preset=last-month`)

  await expect(page.getByRole('heading', { name: 'My hours' })).toBeVisible()
  await expect(range(page, 'my-hours-range')).toContainText('Last month')
  await expect(page.getByRole('button', { name: /Week.*selected/ })).toBeVisible()
  // The bucket the preset implies is written to the URL, so the link is complete.
  await expect(page).toHaveURL(`${workspace}/my-hours?preset=last-month&by=week`)

  await page.reload()
  await expect(range(page, 'my-hours-range')).toContainText('Last month')
  await expect(page.getByRole('button', { name: /Week.*selected/ })).toBeVisible()
})

test('plan reads its period, day and view from the URL', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/plan?period=week&view=project&day=2026-01-07`)

  await expect(page.getByRole('heading', { name: 'Plan' })).toBeVisible()
  await expect(page.getByRole('button', { name: /By project.*selected/ })).toBeVisible()
  await expect(page.getByRole('button', { name: /Week.*selected/ })).toBeVisible()
  // The board names the range the URL asked for.
  await expect(page.locator('caption.range')).toContainText('Week of 5 Jan 2026')
  await expect(page).toHaveURL(`${workspace}/plan?period=week&view=project&day=2026-01-07`)

  await page.reload()
  await expect(page.getByRole('button', { name: /By project.*selected/ })).toBeVisible()
  await expect(page.locator('caption.range')).toContainText('Week of 5 Jan 2026')
})

test('a plan period change writes the URL and reads the board once', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/plan?period=week&view=project&day=2026-01-07`)
  await expect(page.locator('caption.range')).toContainText('Week of 5 Jan 2026')

  let boardReads = 0
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === `${workspace}/api/v1/plan`) boardReads++
  })
  const loaded = page.waitForResponse(
    (response) => new URL(response.url()).pathname === `${workspace}/api/v1/plan`,
  )
  await page.getByRole('button', { name: 'Month' }).click()

  await expect(page).toHaveURL(`${workspace}/plan?period=month&view=project&day=2026-01-07`)
  await expect(page.locator('caption.range')).toContainText('January 2026')
  await loaded
  // The caption returns after the read, so an extra query-driven read would show.
  expect(boardReads).toBe(1)
})

test('timeline reads its day from the URL', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/timeline?day=2026-01-07`)

  await expect(page.getByRole('heading', { name: 'Timeline' })).toBeVisible()
  await expect(page.locator('.day-title')).toContainText('7')
  await expect(page).toHaveURL(`${workspace}/timeline?day=2026-01-07`)
})

test('a timeline without a day in the URL gets today', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/timeline`)

  // The day is written into the URL on mount, so the link is shareable.
  await expect(page).toHaveURL(new RegExp(`${workspace}/timeline\\?day=\\d{4}-\\d{2}-\\d{2}$`))
  await expect(page.locator('.day-title')).toBeVisible()
})

test('the next-day button writes the day and a reload keeps it', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/timeline?day=2026-01-07`)
  await expect(page.locator('.day-title')).toContainText('7')

  let entryReads = 0
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === `${workspace}/api/v1/entries`) entryReads++
  })
  const loaded = page.waitForResponse(
    (response) => new URL(response.url()).pathname === `${workspace}/api/v1/entries`,
  )
  await page.getByRole('button', { name: 'Next day' }).click()

  await expect(page).toHaveURL(`${workspace}/timeline?day=2026-01-08`)
  await expect(page.locator('.day-title')).toContainText('8')
  await loaded
  // The day effect reads the new day once, and the query effect does not add a read.
  expect(entryReads).toBe(1)

  await page.reload()
  await expect(page.locator('.day-title')).toContainText('8')
  await expect(page).toHaveURL(`${workspace}/timeline?day=2026-01-08`)
})

test('the back button returns the plan to the board the URL carried', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/plan?period=quarter&view=project&day=2026-04-15`)
  await expect(page.locator('caption.range')).toContainText('Q2 2026')

  // The nav link pushes the same path with no query, so the page stays mounted
  // and the query effect reads the defaults.
  await page.getByRole('link', { name: 'Plan', exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`${workspace}/plan\\?period=month&day=\\d{4}-\\d{2}-01&view=person$`))
  await expect(page.getByRole('button', { name: /By person.*selected/ })).toBeVisible()

  await page.evaluate(() => history.back())
  await expect(page).toHaveURL(`${workspace}/plan?period=quarter&view=project&day=2026-04-15`)
  await expect(page.locator('caption.range')).toContainText('Q2 2026')
  await expect(page.getByRole('button', { name: /By project.*selected/ })).toBeVisible()
})

test('the back button returns the timeline to the day the URL carried', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/timeline?day=2026-01-07`)
  await expect(page.locator('.day-title')).toContainText('7')

  await page.getByRole('link', { name: 'Timeline', exact: true }).click()
  await expect(page).toHaveURL(
    new RegExp(`${workspace}/timeline\\?day=\\d{4}-\\d{2}-\\d{2}$`),
  )
  const today = new Date()
  const todayISO = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, '0')}-${String(today.getDate()).padStart(2, '0')}`
  await expect(page).toHaveURL(`${workspace}/timeline?day=${todayISO}`)

  await page.evaluate(() => history.back())
  await expect(page).toHaveURL(`${workspace}/timeline?day=2026-01-07`)
  await expect(page.locator('.day-title')).toContainText('7')
})

test('an empty plan day keeps the last valid day', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/plan?period=week&view=project&day=2026-01-07`)
  await expect(page.locator('caption.range')).toContainText('Week of 5 Jan 2026')

  // Clearing the native field must not reach planRange() or the URL.
  await page.locator('#plan-day input').fill('')
  await page.getByRole('button', { name: 'Show' }).click()

  await expect(page).toHaveURL(`${workspace}/plan?period=week&view=project&day=2026-01-07`)
  await expect(page.locator('caption.range')).toContainText('Week of 5 Jan 2026')
})

test('the plan day input writes the day and reads the board once', async ({ page }) => {
  await signIn(page)
  await page.goto(`${workspace}/plan?period=week&view=project&day=2026-01-07`)
  await expect(page.locator('caption.range')).toContainText('Week of 5 Jan 2026')

  let boardReads = 0
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === `${workspace}/api/v1/plan`) boardReads++
  })
  // The Web Awesome input renders its native field inside the element.
  const loaded = page.waitForResponse(
    (response) => new URL(response.url()).pathname === `${workspace}/api/v1/plan`,
  )
  await page.locator('#plan-day input').fill('2026-01-14')

  await expect(page).toHaveURL(`${workspace}/plan?period=week&view=project&day=2026-01-14`)
  await expect(page.locator('caption.range')).toContainText('Week of 12 Jan 2026')
  await loaded
  expect(boardReads).toBe(1)
})
