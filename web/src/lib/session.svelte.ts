import { api, problemMessage } from './api'
import type { components } from './api/schema'
import { readBootstrap } from './bootstrap'

export type Me = components['schemas']['MeResponse']

// The shell stamps the session into the page, so the first load paints without
// asking /api/v1/me. The dev server stamps session_loaded: false, so dev and
// anonymous sessions take the fetch path.
const bootstrap = readBootstrap()
let user = $state<Me | null>(bootstrap?.session_loaded ? (bootstrap.user ?? null) : null)
let loaded = $state(bootstrap?.session_loaded === true)
// The shell answered the first load(). A later load() is an explicit refresh
// after a change the shell could not know about, such as a new password.
let skipNextFetch = bootstrap?.session_loaded === true

export const session = {
  get user(): Me | null {
    return user
  },
  // loaded is true once the signed-in state is known, from the shell or from
  // /api/v1/me.
  get loaded(): boolean {
    return loaded
  },
  get mustChangePassword(): boolean {
    return user?.must_change_password ?? false
  },

  // load fetches the signed-in user; a 401 is an anonymous session, not an error.
  async load(): Promise<Me | null> {
    if (skipNextFetch) {
      skipNextFetch = false
      return user
    }
    const { data, response } = await api.GET('/api/v1/me')
    loaded = true
    if (data) {
      user = data
      return user
    }
    user = null
    if (response.status !== 401) throw new Error(`could not load session (${response.status})`)
    return null
  },

  async login(email: string, password: string): Promise<void> {
    const { data, error, response } = await api.POST('/api/v1/auth/login', {
      body: { email, password },
    })
    if (error) throw new Error(problemMessage(error, response))
    user = data ?? null
    loaded = true
  },

  async logout(): Promise<void> {
    const { error, response } = await api.POST('/api/v1/auth/logout')
    // 401 means the session is already gone; that is a successful logout.
    if (error && response.status !== 401) throw new Error(problemMessage(error, response))
    user = null
    loaded = true
  },

  // expire forgets a session the server no longer accepts: it expired, an admin
  // signed the user out, or a demo reset wiped it. A later load() asks the
  // server again instead of trusting a stale shell bootstrap.
  expire(): void {
    user = null
    loaded = true
    skipNextFetch = false
  },
}
