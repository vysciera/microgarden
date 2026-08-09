import { reactive } from 'vue'
import { api } from '../lib/api.js'
export const session = reactive({ loaded: false, authenticated: false, setupRequired: false, user: null })
export async function loadSession() {
  try {
    const data = await api('/api/session')
    session.authenticated = data.authenticated
    session.user = data.user || null
    session.setupRequired = Boolean(data.setup_required)
  } finally { session.loaded = true }
}
export function setUser(user) { session.loaded = true; session.authenticated = Boolean(user); session.user = user || null; if (user) session.setupRequired = false }
