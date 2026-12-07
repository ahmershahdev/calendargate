import {createServer} from 'node:http'
import {readFile} from 'node:fs/promises'

const assets = new Map([
  ['/', ['index.html', 'text/html; charset=utf-8']],
  ['/style.css', ['style.css', 'text/css; charset=utf-8']],
  ['/preview.mjs', ['preview.mjs', 'text/javascript; charset=utf-8']],
  ['/mark.png', ['mark.png', 'image/png']],
  ['/social.png', ['social.png', 'image/png']],
  ['/robots.txt', ['robots.txt', 'text/plain; charset=utf-8']],
  ['/sitemap.xml', ['sitemap.xml', 'application/xml; charset=utf-8']],
  ['/llms.txt', ['../llms.txt', 'text/plain; charset=utf-8']],
  ['/llms-full.txt', ['../llms-full.txt', 'text/plain; charset=utf-8']],
])

const securityHeaders = {
  'Content-Security-Policy': "default-src 'none'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'",
  'Cross-Origin-Resource-Policy': 'same-origin',
  'Permissions-Policy': 'camera=(), microphone=(), geolocation=()',
  'Referrer-Policy': 'strict-origin-when-cross-origin',
  'X-Content-Type-Options': 'nosniff',
  'X-Frame-Options': 'DENY',
}

export function createSiteServer(contentRoot = new URL('./', import.meta.url)) {
  return createServer({requestTimeout: 15000, headersTimeout: 5000}, async (request, response) => {
    const [path] = request.url.split('?', 1)
    for (const [name, value] of Object.entries(securityHeaders)) response.setHeader(name, value)

    if (request.method !== 'GET' && request.method !== 'HEAD') {
      response.writeHead(405, {Allow: 'GET, HEAD'}).end()
      return
    }
    if (path === '/index.html') {
      response.writeHead(308, {Location: '/'}).end()
      return
    }
    const asset = assets.get(path)
    if (!asset) {
      response.writeHead(404).end()
      return
    }
    let body
    try {
      body = await readFile(new URL(asset[0], contentRoot))
    } catch {
      response.writeHead(500).end()
      return
    }
    response.writeHead(200, {'Content-Type': asset[1], 'Content-Length': body.length})
    response.end(request.method === 'HEAD' ? undefined : body)
  })
}
