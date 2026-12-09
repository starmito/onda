<script lang="ts">
  import { onMount } from 'svelte';
  import type { WhatsNewSection } from './api';
  import { IconClose } from './icons';

  interface Props {
    version: string;
    date?: string;
    sections: WhatsNewSection[];
    onClose: () => void;
    onDismiss: () => void;
  }

  let { version, date = '', sections, onClose, onDismiss }: Props = $props();

  let checked = $state(false);
  let closeBtn = $state<HTMLButtonElement | null>(null);

  function handleKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.preventDefault();
      onClose();
    }
  }

  function handleUnderstood() {
    if (checked) {
      onDismiss();
    } else {
      onClose();
    }
  }

  onMount(() => {
    closeBtn?.focus();
    window.addEventListener('keydown', handleKeydown);
    return () => window.removeEventListener('keydown', handleKeydown);
  });
</script>

<div class="whatsnew-overlay" role="dialog" aria-modal="true" aria-labelledby="whatsnew-title">
  <div class="whatsnew-panel">
    <div class="whatsnew-header">
      <div class="whatsnew-heading">
        <h2 id="whatsnew-title">Novedades de Onda</h2>
        <p class="whatsnew-version">
          {version}{#if date} · {date}{/if}
        </p>
      </div>
      <button
        class="whatsnew-close"
        aria-label="Cerrar aviso"
        onclick={onClose}
        bind:this={closeBtn}
      >
        {@html IconClose}
      </button>
    </div>

    <div class="whatsnew-body">
      {#each sections as section}
        <section class="whatsnew-section">
          <h3>{section.title}</h3>
          <ul>
            {#each section.items as item}
              <li>{item}</li>
            {/each}
          </ul>
        </section>
      {/each}
    </div>

    <div class="whatsnew-actions">
      <label class="whatsnew-checkbox">
        <input type="checkbox" bind:checked />
        <span>No volver a mostrar hasta la próxima actualización</span>
      </label>
      <button class="whatsnew-understood" onclick={handleUnderstood}>Entendido</button>
    </div>
  </div>
</div>

<style>
  .whatsnew-overlay {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.7);
    z-index: 1200;
    display: flex;
    align-items: center;
    justify-content: center;
    animation: whatsnew-fade-in 0.15s ease;
  }

  .whatsnew-panel {
    background: var(--bg-surface, #1e1e2e);
    border: 1px solid var(--border, #333);
    border-radius: 12px;
    width: 90vw;
    max-width: 560px;
    max-height: 80vh;
    display: flex;
    flex-direction: column;
    padding: 20px;
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.5);
    color: var(--text-primary);
  }

  .whatsnew-header {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 12px;
    margin-bottom: 12px;
  }

  .whatsnew-heading h2 {
    margin: 0;
    font-size: 1.15rem;
    color: var(--accent, #6c5ce7);
  }

  .whatsnew-version {
    margin: 4px 0 0;
    font-size: 0.8rem;
    color: var(--text-muted);
  }

  .whatsnew-close {
    background: transparent;
    border: none;
    color: var(--text-muted);
    font-size: 1.1rem;
    cursor: pointer;
    padding: 4px 8px;
    line-height: 1;
  }

  .whatsnew-close:hover {
    color: var(--text-primary);
  }

  .whatsnew-body {
    overflow-y: auto;
    margin-bottom: 16px;
    padding-right: 4px;
  }

  .whatsnew-section h3 {
    margin: 14px 0 6px;
    font-size: 0.95rem;
    color: var(--text-primary);
  }

  .whatsnew-section ul {
    margin: 0;
    padding-left: 20px;
  }

  .whatsnew-section li {
    margin-bottom: 6px;
    font-size: 0.9rem;
    line-height: 1.45;
    color: var(--text-secondary);
  }

  .whatsnew-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    border-top: 1px solid var(--border, #333);
    padding-top: 14px;
  }

  .whatsnew-checkbox {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 0.85rem;
    color: var(--text-secondary);
    cursor: pointer;
  }

  .whatsnew-understood {
    background: var(--accent, #6c5ce7);
    color: #fff;
    border: none;
    border-radius: 8px;
    padding: 8px 18px;
    font-size: 0.9rem;
    cursor: pointer;
    margin-left: auto;
  }

  .whatsnew-understood:hover {
    filter: brightness(1.1);
  }

  @keyframes whatsnew-fade-in {
    from {
      opacity: 0;
    }
    to {
      opacity: 1;
    }
  }
</style>
