<script lang="ts">
  import { onMount } from 'svelte'
  import { api, problemMessage } from '../lib/api'
  import type { components } from '../lib/api/schema'
  import { deviceTimezone, formatDuration, todayIn } from '../lib/format'
  import { router } from '../lib/router.svelte'
  import {
    bucketRange,
    csvHref,
    pivot,
    planByProject,
    presetRange,
    rangeFromQuery,
    summarize,
    weekStartOf,
    type BucketBy,
    type PlannedProject,
    type RangePreset,
    type ReportRow,
  } from '../lib/reports'
  import { session } from '../lib/session.svelte'
  import ReportTable from '../lib/ReportTable.svelte'
  import Button from '../lib/ui/Button.svelte'
  import Input from '../lib/ui/Input.svelte'
  import Select from '../lib/ui/Select.svelte'
  import '@awesome.me/webawesome/dist/components/option/option.js'

  type Project = components['schemas']['ProjectResponse']
  type Team = components['schemas']['TeamResponse']

  // A team filter is a team id; anything else is not a filter this page can use.
  function readTeam(query: URLSearchParams): string {
    const team = query.get('team')
    return team && /^\d+$/.test(team) ? team : ''
  }

  const user = session.user
  const isAdmin = user?.is_admin ?? false
  const zone = deviceTimezone()
  // The filters live in the URL, so a reload, a shared link and the back button
  // show the same view. Read them once when the page is created; the effect
  // below re-reads them when history moves under the page.
  const initial = rangeFromQuery(router.query(), zone)

  let preset = $state<RangePreset>(initial.preset)
  let from = $state(initial.from)
  let to = $state(initial.to)
  let by = $state<BucketBy>(initial.by)
  let teamID = $state(readTeam(router.query()))

  let rows = $state<ReportRow[]>([])
  let planned = $state<Map<number, PlannedProject>>(new Map())
  let projects = $state<Project[]>([])
  let adminTeams = $state<Team[]>([])
  let loading = $state(true)
  let error = $state('')

  // appliedSearch is the query string this page last read or wrote. It keeps the
  // query effect from reloading the view the page itself just changed.
  let appliedSearch = router.search

  const teams = $derived(
    isAdmin
      ? adminTeams.map((team) => ({ id: team.id, name: team.name, archived: team.archived_at !== null }))
      : (user?.memberships ?? [])
          .filter((member) => member.role === 'lead')
          .map((member) => ({ id: member.team_id, name: member.team, archived: false })),
  )
  const buckets = $derived(bucketRange(from, to, by))
  const grouped = $derived(pivot(rows, planned))
  const summary = $derived(summarize(grouped))
  const today = todayIn(zone)
  // Project colors are the timeline's, so the same project reads the same in both views.
  const colors = $derived(new Map(projects.map((project) => [project.id, project.color])))
  const csv = $derived(csvHref({ from, to, teamID }, router.base))
  const filename = $derived(`reports-${from}-to-${to}.csv`)

  function rangeError(left: string, right: string): string {
    const f = Date.parse(`${left}T00:00:00Z`)
    const t = Date.parse(`${right}T00:00:00Z`)
    if (Number.isNaN(f) || Number.isNaN(t)) return 'Choose a valid start and end date.'
    if (t <= f) return 'The end date must be after the start date; the end is exclusive.'
    if (t - f > 366 * 86_400_000) return 'Choose a range of at most 366 days.'
    return ''
  }

  async function loadTeams() {
    const { data, error: problem, response } = await api.GET('/api/v1/teams')
    if (problem) error = problemMessage(problem, response)
    else adminTeams = data ?? []
  }

  async function load() {
    error = rangeError(from, to)
    if (error) return
    loading = true
    const query: { from: string; to: string; by: BucketBy; team_id?: number } = { from, to, by }
    // The plan API starts a range at the first Monday on or before it, and a
    // plan cell is one ISO week.
    const planQuery: { from: string; to: string; team_id?: number } = { from: weekStartOf(from), to }
    if (teamID) query.team_id = Number(teamID)
    if (query.team_id) planQuery.team_id = query.team_id

    const [reportRes, projectRes, planRes] = await Promise.all([
      api.GET('/api/v1/reports', { params: { query } }),
      api.GET('/api/v1/projects', { params: { query: isAdmin ? { all: true } : {} } }),
      by === 'day' ? Promise.resolve(null) : api.GET('/api/v1/plan', { params: { query: planQuery } }),
    ])
    if (reportRes.error) {
      error = problemMessage(reportRes.error, reportRes.response)
      rows = []
    } else {
      rows = reportRes.data?.rows ?? []
    }
    projects = projectRes.data ?? []
    // A failed plan read leaves the report readable, just without drift lines.
    planned = planRes && !planRes.error ? planByProject(planRes.data?.cells ?? [], buckets) : new Map()
    loading = false
  }

  function choosePreset(value: string) {
    preset = value as RangePreset
    if (preset === 'custom') {
      writeQuery()
      return
    }
    const range = presetRange(preset, zone)
    from = range.from
    to = range.to
    by = range.by
    writeQuery()
    void load()
  }

  // writeQuery puts the filters in the URL. A named preset keeps the range out
  // of the URL: it is relative to today, so the reader gets their own week.
  function writeQuery(): void {
    router.setQuery({
      preset,
      by,
      from: preset === 'custom' ? from : null,
      to: preset === 'custom' ? to : null,
      team: teamID || null,
    })
    appliedSearch = router.search
  }

  // readQuery copies the URL onto the state. Values the page cannot use are
  // dropped, and the caller writes the result back so the URL stays truthful.
  function readQuery(): void {
    const next = rangeFromQuery(router.query(), zone)
    preset = next.preset
    from = next.from
    to = next.to
    by = next.by
    teamID = readTeam(router.query())
  }

  // Back and forward change the URL under the page. The page's own filter
  // changes are already applied, and a move to another screen leaves that
  // screen's URL alone, so both cases return without a reload.
  $effect(() => {
    const current = router.search
    if (router.path !== '/reports' || current === appliedSearch) return
    readQuery()
    writeQuery()
    void load()
  })

  onMount(() => {
    writeQuery()
    void load()
    if (isAdmin) void loadTeams()
  })
</script>

<h1>Reports</h1>

{#if error}
  <p class="error" role="alert">{error}</p>
{/if}

{#if !loading || grouped.length > 0}
  <dl class="kpis" aria-label="Report summary">
    <div>
      <dt>Total logged</dt>
      <dd>{formatDuration(summary.total)}</dd>
    </div>
    <div>
      <dt>People</dt>
      <dd>{summary.people}<span class="kpi-note">with hours</span></dd>
    </div>
    <div>
      <dt>Average per person</dt>
      <dd>{formatDuration(summary.perPerson)}</dd>
    </div>
    <div>
      <dt>Busiest project</dt>
      <dd>
        {#if summary.busiest}
          <span class="kpi-project">
            {summary.busiest.project}{#if summary.busiest.archived}<span class="badge">archived</span>{/if}
          </span>
          <span class="kpi-note">{Math.round(summary.busiest.share * 100)}% of hours</span>
        {:else}
          <span class="kpi-empty">—</span>
        {/if}
      </dd>
    </div>
  </dl>
{/if}

<form class="toolbar" onsubmit={(event) => { event.preventDefault(); writeQuery(); void load() }}>
  <div class="field">
    <span class="field-label">Group by</span>
    <div class="tabs" role="group" aria-label="Group by">
      <Button variant="secondary" active={by === 'day'} onclick={() => { by = 'day'; writeQuery(); void load() }}>Day</Button>
      <Button variant="secondary" active={by === 'week'} onclick={() => { by = 'week'; writeQuery(); void load() }}>Week</Button>
      <Button variant="secondary" active={by === 'month'} onclick={() => { by = 'month'; writeQuery(); void load() }}>Month</Button>
    </div>
  </div>
  <Select
    id="report-range"
    label="Range"
    bind:value={preset}
    onchange={(event) => choosePreset(event.currentTarget.value)}
  >
    <wa-option value="this-week">This week</wa-option>
    <wa-option value="last-week">Last week</wa-option>
    <wa-option value="this-month">This month</wa-option>
    <wa-option value="last-month">Last month</wa-option>
    <wa-option value="this-year">This year</wa-option>
    <wa-option value="custom">Custom…</wa-option>
  </Select>
  {#if preset === 'custom'}
    <Input id="report-from" label="From" type="date" bind:value={from} required />
    <Input id="report-to" label="To" type="date" bind:value={to} required />
    <Button type="submit" disabled={loading}>Apply</Button>
  {/if}
  {#if teams.length > 1}
    <Select
      id="report-team"
      label="Team"
      bind:value={teamID}
      onchange={(event) => { teamID = event.currentTarget.value; writeQuery(); void load() }}
    >
      <wa-option value="">All teams</wa-option>
      {#each teams as team (team.id)}
        <wa-option value={String(team.id)}>{team.name}{team.archived ? ' (archived)' : ''}</wa-option>
      {/each}
    </Select>
  {/if}
  <a class="csv" href={csv} download={filename}>Download CSV</a>
</form>

{#if loading}
  <p>Loading report…</p>
{:else if grouped.length === 0}
  <p>No hours in this range.</p>
{:else}
  <ReportTable projects={grouped} {buckets} {colors} {today} />
{/if}
