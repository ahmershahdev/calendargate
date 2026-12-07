import {createServer} from 'node:http'
import {readFile} from 'node:fs/promises'

const assets = new Map([
  ['/', ['index.html', 'text/html; charset=utf-8']],
  ['/index.html', ['index.html', 'text/html; charset=utf-8']],
  ['/style.css', ['style.css', 'text/css; charset=utf-8']],
  ['/preview.mjs', ['preview.mjs', 'text/javascript; charset=utf-8']],
  ['/mark.png', ['mark.png', 'image/png']],
])

const port = Number(process.argv[2] ?? 4173)
createServer(async (request, response) => {
  const url = new URL(request.url, 'http://localhost')
  const asset = assets.get(url.pathname)
  if (!asset || !['GET', 'HEAD'].includes(request.method)) {
    response.writeHead(asset ? 405 : 404).end()
    return
  }
  try {
    const body = await readFile(new URL(asset[0], import.meta.url))
    response.writeHead(200, {'Content-Type': asset[1], 'Content-Length': body.length})
    response.end(request.method === 'HEAD' ? undefined : body)
  } catch (error) {
    console.error(error)
    response.writeHead(500).end()
  }
}).listen(port, '127.0.0.1', () => console.log(`CalendarGate is available at http://127.0.0.1:${port}`))
