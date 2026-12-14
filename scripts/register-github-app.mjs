// One-shot GitHub App manifest exchange. Only the browser visits GitHub's
// registration form. The code and the resulting credentials never go to stdout.
import { createPrivateKey, randomBytes } from 'node:crypto'
import { createServer } from 'node:http'
import { existsSync, mkdirSync, readFileSync, realpathSync, statSync, writeFileSync } from 'node:fs'
import { isAbsolute, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const [destination, origin, name = 'Heimdall Preview'] = process.argv.slice(2)
if (!destination || !isAbsolute(destination) || !origin || new URL(origin).origin !== origin ||
    !origin.startsWith('https://') || !/^[A-Za-z0-9 -]{3,34}$/.test(name)) {
  throw new Error('Usage: node scripts/register-github-app.mjs ABSOLUTE_PRIVATE_DIRECTORY HTTPS_ORIGIN "App name"')
}
const root = realpathSync(fileURLToPath(new URL('..', import.meta.url)))
const dir = realpathSync(destination)
const fromRoot = relative(root, dir)
if (!isAbsolute(fromRoot) && !fromRoot.startsWith('..' + (process.platform === 'win32' ? '\\' : '/'))) {
  throw new Error('The private directory must be outside the checkout')
}
if (process.platform !== 'win32' && (statSync(dir).mode & 0o077) !== 0) {
  throw new Error('Use an owner-only directory (0700)')
}
const output = join(dir, 'github-app')
if (existsSync(output)) throw new Error('Choose a new destination to avoid replacing an existing App')
const manifest = JSON.parse(readFileSync(join(root, 'config/github-app-manifest.json'), 'utf8'))
manifest.name = name
manifest.url = 'https://github.com/Harish-0412/Heimdall'
manifest.hook_attributes.url = origin + '/v1/github/webhooks'
const callback = new URL(manifest.redirect_url)
if (callback.hostname !== '127.0.0.1' || callback.protocol !== 'http:') throw new Error('Loopback redirect required')
const state = randomBytes(32).toString('hex')
const escape = (value) => value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('"', '&quot;')
let pending = false
const server = createServer(async (req, res) => {
  res.setHeader('Cache-Control', 'no-store')
  res.setHeader('Referrer-Policy', 'no-referrer')
  res.setHeader('Content-Security-Policy', "default-src 'none'; frame-ancestors 'none'; form-action https://github.com")
  res.setHeader('Content-Type', 'text/plain; charset=utf-8')
  if (req.method !== 'GET' || req.headers.host !== callback.host || !req.url.startsWith('/') || req.url.startsWith('//')) {
    res.writeHead(403).end('Denied')
    return
  }
  if (req.url === '/') {
    res.setHeader('Content-Type', 'text/html; charset=utf-8')
    res.end('<!doctype html><title>Heimdall App registration</title><h1>Register ' + escape(name) +
      '</h1><p>Private GitHub App. Review the permissions and webhook destination before continuing.</p><pre>' +
      escape(JSON.stringify(manifest, null, 2)) + '</pre><form action="https://github.com/settings/apps/new?state=' +
      state + '" method="post"><input type="hidden" name="manifest" value="' +
      escape(JSON.stringify(manifest)) + '"><button>Review on GitHub</button></form>')
    return
  }
  const url = new URL(req.url, callback)
  const code = url.searchParams.get('code')
  if (pending || url.pathname !== callback.pathname || url.searchParams.get('state') !== state ||
      !code || !/^[a-zA-Z0-9_-]{1,256}$/.test(code)) {
    res.writeHead(403).end('Invalid or repeated registration callback')
    return
  }
  pending = true
  try {
    const response = await fetch('https://api.github.com/app-manifests/' + code + '/conversions', {
      method: 'POST', redirect: 'error', signal: AbortSignal.timeout(30000),
      headers: { Accept: 'application/vnd.github+json', 'User-Agent': 'heimdall-manifest' }
    })
    if (!response.ok) throw new Error()
    const app = await response.json()
    if (!Number.isSafeInteger(app.id) || app.id < 1 || !app.slug ||
        typeof app.webhook_secret !== 'string' || !app.webhook_secret ||
        createPrivateKey(app.pem).asymmetricKeyType !== 'rsa') throw new Error()
    mkdirSync(output, { mode: 0o700 })
    const save = (file, data) => writeFileSync(join(output, file), data, { flag: 'wx', mode: 0o600 })
    save('private-key.pem', app.pem)
    save('webhook-secret', app.webhook_secret)
    save('app.json', JSON.stringify({ id: app.id, slug: app.slug, owner: app.owner.login }, null, 2))
    res.end('Registered. The credentials were saved locally. Select only the intended repository when installing.')
    console.log('Registered App ' + app.id + '. Install at https://github.com/apps/' + app.slug + '/installations/new')
  } catch {
    process.exitCode = 1
    res.writeHead(502).end('Registration exchange failed. Check GitHub developer settings before retrying.')
    console.error('Manifest exchange or credential storage failed. Check developer settings before retrying.')
  } finally {
    server.close()
  }
})
server.listen(Number(callback.port), callback.hostname, () => console.log('Open ' + callback.origin + '/'))
const deadline = setTimeout(() => server.close(), 55 * 60 * 1000)
deadline.unref()
