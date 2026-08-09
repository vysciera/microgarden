let unauthorizedHandler = null
export function configureUnauthorizedHandler(handler) { unauthorizedHandler = handler }
function cookie(name) {
  const prefix = `${encodeURIComponent(name)}=`
  const item = document.cookie.split('; ').find((part) => part.startsWith(prefix))
  return item ? decodeURIComponent(item.slice(prefix.length)) : ''
}
export async function api(path, options = {}) {
  const request = { credentials: 'same-origin', cache: 'no-store', ...options }
  request.headers = new Headers(options.headers || {})
  const method = (request.method || 'GET').toUpperCase()
  if (!['GET', 'HEAD', 'OPTIONS'].includes(method)) request.headers.set('X-CSRF-Token', cookie('microgarden_csrf'))
  if (request.body && !(request.body instanceof FormData) && !request.headers.has('Content-Type')) request.headers.set('Content-Type', 'application/json')
  let response
  try { response = await fetch(path, request) }
  catch { const error = new Error('connection lost. please try again.'); error.status = 0; throw error }
  const contentType = response.headers.get('content-type') || ''
  const body = contentType.includes('application/json') ? await response.json() : null
  if (!response.ok) {
    if (response.status === 401 && body?.error === 'authentication required') queueMicrotask(() => unauthorizedHandler?.())
    const error = new Error(body?.error || `Request failed (${response.status})`)
    error.status = response.status
    throw error
  }
  return body
}
