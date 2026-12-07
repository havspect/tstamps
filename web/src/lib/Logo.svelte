<script lang="ts">
  let { size = 20 }: { size?: number } = $props()
</script>

<svg
  class="brand-logo"
  width={size}
  height={size}
  viewBox="0 0 28 28"
  aria-hidden="true"
  focusable="false"
>
  <rect x="0" y="0" width="8" height="8" rx="1.5" fill="#2f5d50" />
  <rect x="10" y="0" width="8" height="8" rx="1.5" fill="#2f5d50" />
  <rect x="20" y="0" width="8" height="8" rx="1.5" fill="#2f5d50" />
  <rect x="0" y="10" width="8" height="8" rx="1.5" fill="#c07b2c" />
  <rect x="10" y="10" width="8" height="18" rx="1.5" fill="#2f5d50" />
  <rect x="20" y="20" width="8" height="8" rx="1.5" fill="#3f6fb0" />
</svg>

<style>
  .brand-logo {
    display: block;
    flex-shrink: 0;
  }
</style>
