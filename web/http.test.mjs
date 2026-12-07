import assert from 'node:assert/strict'
import {once} from 'node:events'
import {readFile} from 'node:fs/promises'
import {test} from 'node:test'
import {createSiteServer} from './http.mjs'

async function start(t, server = createSiteServer()) {
  server.listen(0, '127.0.0.1')
  await once(server, 'listening')
  t.after(() => new Promise(resolve => server.close(resolve)))
  return new URL(`http://127.0.0.1:${server.address().port}`)
}

test('serves a canonical page with crawler and social metadata', async t => {
  const root = await start(t)
  const response = await fetch(root)
  assert.equal(response.status, 200)
  assert.match(response.headers.get('content-type'), /^text\/html/)
  assert.match(response.headers.get('content-security-policy'), /frame-ancestors 'none'/)
  assert.equal(response.headers.get('x-content-type-options'), 'nosniff')
  assert.equal(response.headers.get('x-frame-options'), 'DENY')
  const html = await response.text()
  const canonical = 'https://calendargate.ahmershah.dev/'
  assert.equal(html.match(/<h1\b/g)?.length, 1)
  assert.ok(html.includes(`rel="canonical" href="${canonical}"`))
  assert.ok(html.includes(`property="og:url" content="${canonical}"`))
  assert.ok(html.includes('mailto:support@ahmershah.dev'))
  const data = JSON.parse(html.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1])
  assert.equal(data['@graph'].find(item => item['@type'] === 'WebSite').url, canonical)

  const sitemap = await fetch(new URL('sitemap.xml', root))
  assert.match(sitemap.headers.get('content-type'), /^application\/xml/)
  assert.ok((await sitemap.text()).includes(`<loc>${canonical}</loc>`))
  const robots = await fetch(new URL('robots.txt', root))
  assert.ok((await robots.text()).includes(`Sitemap: ${canonical}sitemap.xml`))
  for (const path of ['llms.txt', 'llms-full.txt', 'social.png']) {
    const asset = await fetch(new URL(path, root), {method: 'HEAD'})
    assert.equal(asset.status, 200)
    assert.ok(Number(asset.headers.get('content-length')) > 0)
    assert.equal(await asset.text(), '')
  }
})

test('supports the public routes and returns deliberate HTTP errors', async t => {
  const root = await start(t)
  const redirect = await fetch(new URL('index.html', root), {redirect: 'manual'})
  assert.equal(redirect.status, 308)
  assert.equal(redirect.headers.get('location'), '/')
  const query = await fetch(new URL('/?ref=docs', root))
  assert.equal(query.status, 200)
  const absent = await fetch(new URL('not-a-page', root))
  assert.equal(absent.status, 404)
  const method = await fetch(root, {method: 'POST'})
  assert.equal(method.status, 405)
  assert.equal(method.headers.get('allow'), 'GET, HEAD')
  const unavailable = await start(t, createSiteServer(new URL('./absent/', import.meta.url)))
  assert.equal((await fetch(unavailable)).status, 500)
})

test('serves the repository reference files as plain text', async t => {
  const root = await start(t)
  for (const name of ['llms.txt', 'llms-full.txt']) {
    const response = await fetch(new URL(name, root))
    assert.equal(response.status, 200)
    assert.match(response.headers.get('content-type'), /^text\/plain/)
    const source = await readFile(new URL(`../${name}`, import.meta.url), 'utf8')
    assert.equal(await response.text(), source)
  }
})
