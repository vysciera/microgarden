import { reactive } from 'vue'
export const route = reactive({ path: window.location.pathname, search: window.location.search })
function sync() { route.path = window.location.pathname; route.search = window.location.search }
window.addEventListener('popstate', sync)
export function navigate(path, { replace = false } = {}) {
  if (path === `${route.path}${route.search}`) return
  if (replace) history.replaceState({}, '', path)
  else history.pushState({}, '', path)
  sync()
  window.scrollTo({ top: 0 })
}
export function routeClick(event, path) {
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || event.button !== 0) return
  event.preventDefault(); navigate(path)
}
export function applicationID(path) {
  const match = path.match(/^\/applications\/([^/]+)\/?$/)
  return match && match[1] !== 'new' ? decodeURIComponent(match[1]) : null
}

export function infrastructureStackID(path) {
  const match = path.match(/^\/infrastructure\/stacks\/([^/]+)\/?$/)
  return match ? decodeURIComponent(match[1]) : null
}
