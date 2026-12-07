import {createSiteServer} from './http.mjs'

const port = Number(process.argv[2] ?? 4173)
const host = process.env.HOST ?? '127.0.0.1'
createSiteServer().listen(port, host, () => console.log(`CalendarGate is available at http://${host}:${port}`))
