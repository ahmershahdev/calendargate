import assert from 'node:assert/strict'
import {test} from 'node:test'
import {chromium} from 'playwright'

const origin = process.env.CALENDARGATE_URL ?? 'http://127.0.0.1:4173'

test('independent desktop, tablet, and mobile visitors can use the simulator', async t => {
  const browser = await chromium.launch()
  t.after(() => browser.close())

  for (const width of [1440, 768, 320]) {
    await t.test(`${width}px`, async t => {
      const context = await browser.newContext({
        viewport: {width, height: 900},
        permissions: ['clipboard-read', 'clipboard-write'],
      })
      t.after(() => context.close())
      const page = await context.newPage()
      const errors = []
      page.on('pageerror', error => errors.push(error.message))
      const response = await page.goto(origin)
      assert.equal(response.status(), 200)
      assert.match(response.headers()['content-security-policy'], /frame-ancestors 'none'/)
      assert.match(await page.title(), /^CalendarGate/)
      assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
      assert.ok(await page.locator('h1, h2').evaluateAll(
        headings => headings.every(heading => getComputedStyle(heading).userSelect === 'none'),
      ))

      await page.getByText('Rollout blocked', {exact: true}).waitFor()
      await page.getByRole('button', {name: /December 23, 2026/}).click()
      await page.getByText('Rollout allowed', {exact: true}).waitFor()
      await page.keyboard.press('ArrowRight')
      await page.getByText('Rollout blocked', {exact: true}).waitFor()
      await page.keyboard.press('ArrowLeft')
      await page.getByText('Rollout allowed', {exact: true}).waitFor()
      await page.locator('#time').fill('18:00')
      await page.getByText('Rollout blocked', {exact: true}).waitFor()
      await page.locator('#time').fill('')
      await page.getByText('Time required', {exact: true}).waitFor()
      await page.locator('#next').click()
      assert.equal(await page.locator('#month').textContent(), 'January 2027')
      await page.locator('#previous').click()
      assert.equal(await page.locator('#month').textContent(), 'December 2026')
      await page.locator('#copy').click()
      await page.getByText('Policy copied to clipboard', {exact: true}).waitFor()
      assert.match(await page.evaluate(() => navigator.clipboard.readText()), /kind: ChangeFreeze/)
      await page.evaluate(() => {
        Object.defineProperty(navigator.clipboard, 'writeText', {
          value: () => Promise.reject(new Error('Clipboard unavailable')),
          configurable: true,
        })
      })
      await page.locator('#copy').click()
      await page.getByText('Policy selected. Use your keyboard to copy.', {exact: true}).waitFor()
      assert.match(await page.evaluate(() => window.getSelection().toString()), /kind: ChangeFreeze/)
      assert.deepEqual(errors, [])
    })
  }
})
