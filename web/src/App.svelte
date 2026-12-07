<script lang="ts">
  import { onMount } from 'svelte'
  import type { Component } from 'svelte'
  // The shell owns the toast host, so its element definition belongs here.
  import '@awesome.me/webawesome/dist/components/toast/toast.js'
  import { router } from './lib/router.svelte'
  import { safeNext } from './lib/router-url'
  import { session } from './lib/session.svelte'
  import { notify } from './lib/toast'
  import { demo } from './lib/demo'
  import Link from './lib/Link.svelte'
  import Logo from './lib/Logo.svelte'
  import LegalLinks from './lib/LegalLinks.svelte'
  import Button from './lib/ui/Button.svelte'
  // The public homepage is the landing page: keep it in the initial chunk so it
  // paints without a second request. Every other screen loads on demand.
  import Home from './pages/Home.svelte'

  type PageModule = { default: Component }
  type PageLoader = () => Promise<PageModule>

  const routes: Record<string, PageLoader> = {
    '/': async () => ({ default: Home }),
    '/login': () => import('./pages/Login.svelte'),
    '/password': () => import('./pages/Password.svelte'),
    '/signup': () => import('./pages/Signup.svelte'),
    '/signup/verify': () => import('./pages/SignupVerify.svelte'),
    '/timeline': () => import('./pages/Timeline.svelte'),
    '/my-hours': () => import('./pages/MyHours.svelte'),
    '/vacations': () => import('./pages/Vacations.svelte'),
    '/reports': () => import('./pages/Reports.svelte'),
    '/plan': () => import('./pages/Plan.svelte'),
    '/admin/users': () => import('./pages/AdminUsers.svelte'),
    '/admin/teams': () => import('./pages/AdminTeams.svelte'),
    '/admin/projects': () => import('./pages/AdminProjects.svelte'),
    '/admin/entries': () => import('./pages/AdminEntries.svelte'),
    '/oauth/authorize': () => import('./pages/OAuthAuthorize.svelte'),
    '/auth/device': () => import('./pages/DeviceApprove.svelte'),
    '/tokens': () => import('./pages/Tokens.svelte'),
    '/me/tokens': () => import('./pages/Tokens.svelte'),
  }
  const notFound: PageLoader = () => import('./pages/NotFound.svelte')
  const workspaceSelect: PageLoader = () => import('./pages/WorkspaceSelect.svelte')

  let ready = $state(false)
  // A hosted server without /w/{slug} in the URL has no workspace yet: "/" is
  // the public homepage, "/login" asks for the slug, and the signup pages create
  // a workspace before one exists.
  const hostedRoot = $derived(router.hosted && router.base === '')
  const selectingWorkspace = $derived(hostedRoot && router.path === '/login')
  const hostedPublic = $derived(
    hostedRoot &&
      (router.path === '/' ||
        router.path === '/login' ||
        router.path === '/signup' ||
        router.path === '/signup/verify'),
  )

  onMount(async () => {
    if (!hostedRoot) {
      try {
        await session.load()
      } catch {
        // Offline: show the login screen rather than guess at a session.
      }
    }
    ready = true
  })

  const user = $derived(session.user)
  const leads = $derived(user?.memberships?.some((m) => m.role === 'lead') ?? false)
  const publicHome = $derived(router.path === '/' && !router.base)
  // Do not mount a page the shell is about to redirect away from: it would
  // fetch with the wrong role and flash its content for a frame. The homepage
  // is public, so it skips this check entirely.
  const allowed = $derived.by(() => {
    if (hostedRoot) return hostedPublic
    if (!user) return router.path === '/login' || (router.path === '/' && !router.hosted)
    if (session.mustChangePassword) return router.path === '/password'
    if (router.path === '/login' || router.path === '/password' || (router.path === '/' && router.hosted)) return false
    if (router.path.startsWith('/admin')) return user.is_admin
    if (router.path === '/reports') return user.is_admin || leads
    return true
  })

  // The chunk is loaded before its component is set, so a custom element is
  // always defined before the page renders. Each load takes a fresh id and a
  // late result from an earlier click is dropped.
  let Page = $state<Component | null>(null)
  let loading = $state(true)
  let failed = $state(false)
  let requestID = 0

  const pageLoader = $derived(
    selectingWorkspace ? workspaceSelect : (routes[router.path] ?? notFound),
  )
  // The public homepage skips the loader: it is already in this chunk.
  const rendersRoute = $derived(!publicHome && (selectingWorkspace || (ready && allowed)))

  async function loadPage(load: PageLoader) {
    const id = ++requestID
    Page = null
    loading = true
    failed = false
    try {
      const module = await load()
      if (id !== requestID) return
      Page = module.default
    } catch {
      if (id !== requestID) return
      failed = true
    } finally {
      if (id === requestID) loading = false
    }
  }

  $effect(() => {
    if (!rendersRoute) {
      requestID += 1
      Page = null
      loading = false
      failed = false
      return
    }
    void loadPage(pageLoader)
  })

  // One guard for the whole shell: no session -> login; a reset password ->
  // the password screen; a signed-in user on an auth screen -> the timeline.
  // The homepage is public for everyone, signed in or not.
  $effect(() => {
    if (!ready) return
    const path = router.path
    if (hostedRoot) {
      if (!hostedPublic) router.navigate('/', { replace: true })
    } else if (!user) {
      const landing = path === '/' && !router.hosted
      const isAuthRoute = path === '/oauth/authorize' || path === '/auth/device'
      if (path !== '/login' && !landing) {
        if (isAuthRoute) {
          const target = `/login?next=${encodeURIComponent(router.path + router.search)}`
          router.navigate(target, { replace: true })
        } else {
          router.navigate('/login', { replace: true })
        }
      }
    } else if (session.mustChangePassword) {
      if (path !== '/password') router.navigate('/password', { replace: true })
    } else if (path.startsWith('/admin') && !user.is_admin) {
      router.navigate('/timeline', { replace: true })
    } else if (path === '/reports' && !user.is_admin && !leads) {
      router.navigate('/timeline', { replace: true })
    } else if (path === '/login') {
      router.navigate(safeNext(router.search), { replace: true })
    } else if (path === '/password' || (path === '/' && router.hosted)) {
      router.navigate('/timeline', { replace: true })
    }
  })

  async function logout() {
    try {
      await session.logout()
      router.navigate('/login', { replace: true })
    } catch (error) {
      notify(error instanceof Error ? error.message : 'Could not log out. Try again.', { variant: 'danger' })
    }
  }
</script>

{#snippet routeBody()}
  {#if Page}
    <Page />
  {:else if failed}
    <div class="page-state">
      <p>This page did not load.</p>
      <Button variant="secondary" onclick={() => loadPage(pageLoader)}>Try again</Button>
    </div>
  {:else if loading}
    <div class="page-state" role="status">Loading…</div>
  {/if}
{/snippet}

{#if selectingWorkspace}
  {@render routeBody()}
  <footer class="legal">
    <LegalLinks />
  </footer>
{:else if publicHome}
  <!-- Public homepage, also the hosted root: never wait on the session. -->
  <Home />
{:else}
  {#if demo.accounts.length}
    <div class="demo-banner" role="status">
      Live demo — fictional data. Everything resets at the top of the hour, so you may be signed out.
    </div>
  {/if}
  <header class="app-bar">
    <Link href={user ? '/timeline' : '/'} class="brand">
      <Logo size={20} />
      <span>Tstamps</span>
    </Link>
    {#if user && !session.mustChangePassword}
      <nav>
        <Link href="/timeline">Timeline</Link>
        <Link href="/my-hours">My hours</Link>
        <Link href="/vacations">Vacations</Link>
        <Link href="/plan">Plan</Link>
        {#if user.is_admin || leads}
          <Link href="/reports">Reports</Link>
        {/if}
        {#if user.is_admin}
          <Link href="/admin/users">Admin</Link>
        {/if}
        <a href="/docs/">Docs</a>
      </nav>
      <div class="who">
        <span>{user.name} · {user.timezone}</span>
        <Link href="/tokens">Tokens</Link>
        <Button variant="secondary" onclick={logout}>Log out</Button>
      </div>
    {/if}
  </header>

  <main
    class:wide={router.path === '/timeline' ||
      router.path === '/reports' ||
      router.path === '/my-hours' ||
      router.path === '/plan'}
  >
    {#if ready && allowed}
      {@render routeBody()}
    {/if}
  </main>

  <footer class="legal">
    <LegalLinks />
  </footer>
{/if}

<wa-toast placement="top-end"></wa-toast>

<style>
  .demo-banner {
    padding: var(--space-2) var(--space-4);
    border-bottom: 1px solid var(--border);
    background: var(--success-bg);
    color: var(--accent-strong);
    font-size: 0.875rem;
    text-align: center;
  }

  .page-state {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-5) var(--space-4);
    color: var(--muted);
  }
</style>
