<script lang="ts">
  import { readBootstrap } from './bootstrap'

  // The server marks the shell only when --legal-dir is configured, so an
  // instance without legal pages never links to a 404. The bootstrap says so
  // first; the meta tag is the fallback for a server that predates it.
  const bootstrap = readBootstrap()
  const configured =
    bootstrap?.legal ??
    (typeof document !== 'undefined' && document.querySelector('meta[name="tstamps-legal"]') !== null)
</script>

{#if configured}
  <a href="/imprint">Impressum</a>
  <a href="/privacy">Datenschutz</a>
{/if}
