// The demo shell carries its public sign-ins, in the bootstrap or, for a server
// that predates it, as a meta tag; other servers do not, so every check below is
// simply "is this a demo".

import { readBootstrap } from './bootstrap'

export type DemoAccount = {
  email: string
  name: string
  role: string
  password: string
}

export function parseAccounts(content: string | null | undefined): DemoAccount[] {
  if (!content) return []
  try {
    const parsed: unknown = JSON.parse(content)
    return Array.isArray(parsed) ? (parsed as DemoAccount[]) : []
  } catch {
    return []
  }
}

function readAccounts(): DemoAccount[] {
  const bootstrap = readBootstrap()
  if (bootstrap?.demo) return bootstrap.demo
  if (typeof document === 'undefined') return []
  return parseAccounts(document.querySelector<HTMLMetaElement>('meta[name="tstamps-demo"]')?.content)
}

export const demo = { accounts: readAccounts() }
