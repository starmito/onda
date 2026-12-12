<script lang="ts">
  import { IconOnda } from './icons';
  import { impactArrows, impactLabel, type ImpactKind } from './flagImpact';

  interface Props {
    kind: ImpactKind;
    value: number;
    measured: boolean;
  }

  let { kind, value, measured }: Props = $props();

  const CHIP_ICON = `<svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="7" y="7" width="10" height="10" rx="2" /><path d="M9 2v3" /><path d="M15 2v3" /><path d="M9 19v3" /><path d="M15 19v3" /><path d="M2 9h3" /><path d="M2 15h3" /><path d="M19 9h3" /><path d="M19 15h3" /></svg>`;

  let icon = $derived(kind === 'quality' ? IconOnda : CHIP_ICON);
  let arrows = $derived(impactArrows(value));
  let label = $derived(impactLabel(kind, value, measured));
  let title = $derived(
    measured ? label : `${label} · valor estimado, no medido`,
  );
</script>

<span
  class="impact-badge"
  class:quality={kind === 'quality'}
  class:vram={kind === 'vram'}
  title={title}
  aria-label={title}
  role="img"
>
  <span class="impact-icon" aria-hidden="true">{@html icon}</span>
  {#if value === 0}
    <span class="impact-zero">sin efecto</span>
  {:else}
    <span class="impact-arrows" aria-hidden="true">{arrows}</span>
  {/if}
  {#if !measured && value !== 0}
    <span class="impact-est">est.</span>
  {/if}
</span>

<style>
  .impact-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    font-size: 0.75rem;
    line-height: 1;
    padding: 0.15rem 0.4rem;
    border-radius: 999px;
    border: 1px solid rgba(127, 127, 127, 0.35);
    color: inherit;
  }

  .impact-badge.quality {
    color: #81c784;
  }

  .impact-badge.vram {
    color: #ffb74d;
  }

  .impact-icon {
    display: inline-flex;
    align-items: center;
  }

  .impact-icon :global(svg) {
    width: 1rem;
    height: 1rem;
  }

  .impact-arrows {
    font-weight: 700;
    letter-spacing: 0.05em;
  }

  .impact-est {
    font-size: 0.65rem;
    opacity: 0.8;
    text-transform: none;
  }

  .impact-zero {
    font-size: 0.65rem;
    opacity: 0.8;
  }
</style>
