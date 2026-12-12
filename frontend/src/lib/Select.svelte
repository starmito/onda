<script lang="ts">
  import { tick } from 'svelte';
  import { IconChevronDown, IconCheck } from './icons';

  type Option = {
    value: string;
    label: string;
    disabled?: boolean;
    icon?: string;
  };
  type Group = { label: string; options: Option[] };

  let {
    value = $bindable(''),
    options = [] as Option[],
    groups = [] as Group[],
    onchange = undefined as ((v: string) => void) | undefined,
    disabled = false,
    placeholder = '',
    id = '',
    name = '',
    class: className = '',
    ariaLabel = '',
    title = '',
  } = $props();

  const selectId = $props.id();
  const listboxId = `onda-select-listbox-${selectId}`;

  let open = $state(false);
  let activeIndex = $state(-1);
  let triggerEl: HTMLButtonElement | undefined = $state();
  let rootEl: HTMLDivElement | undefined = $state();
  let optionEls: HTMLButtonElement[] = [];

  const flatOptions = $derived(
    groups.length ? groups.flatMap((group) => group.options) : options,
  );

  const selectedLabel = $derived.by(() => {
    const found = flatOptions.find((option) => option.value === value);
    if (found) return found.label;
    return value || placeholder;
  });

  function groupOffset(groupIndex: number): number {
    let offset = 0;
    for (let i = 0; i < groupIndex; i += 1) offset += groups[i].options.length;
    return offset;
  }

  function firstEnabled(): number {
    return flatOptions.findIndex((option) => !option.disabled);
  }

  function lastEnabled(): number {
    for (let i = flatOptions.length - 1; i >= 0; i -= 1) {
      if (!flatOptions[i].disabled) return i;
    }
    return -1;
  }

  function nextEnabled(from: number, direction: 1 | -1): number {
    const count = flatOptions.length;
    if (count === 0) return -1;
    let index = from;
    for (let step = 0; step < count; step += 1) {
      index = (index + direction + count) % count;
      if (!flatOptions[index].disabled) return index;
    }
    return from;
  }

  async function focusActive() {
    await tick();
    const el = optionEls[activeIndex];
    if (!el) return;
    el.focus();
    el.scrollIntoView?.({ block: 'nearest' });
  }

  async function openMenu() {
    if (disabled || open) return;
    open = true;
    const selected = flatOptions.findIndex(
      (option) => option.value === value && !option.disabled,
    );
    activeIndex = selected >= 0 ? selected : firstEnabled();
    await focusActive();
  }

  function closeMenu(refocus = true) {
    if (!open) return;
    open = false;
    activeIndex = -1;
    if (refocus) triggerEl?.focus();
  }

  function choose(option: Option | undefined) {
    if (!option || option.disabled) return;
    value = option.value;
    onchange?.(option.value);
    closeMenu();
  }

  function toggle() {
    if (open) closeMenu();
    else void openMenu();
  }

  async function moveTo(index: number) {
    if (index < 0) return;
    activeIndex = index;
    await focusActive();
  }

  function handleTriggerKeydown(event: KeyboardEvent) {
    if (disabled) return;
    if (!open) {
      if (
        event.key === 'ArrowDown' ||
        event.key === 'ArrowUp' ||
        event.key === 'Enter' ||
        event.key === ' '
      ) {
        event.preventDefault();
        void openMenu();
      }
      return;
    }
    handleListKeydown(event);
  }

  function handleListKeydown(event: KeyboardEvent) {
    switch (event.key) {
      case 'ArrowDown':
        event.preventDefault();
        void moveTo(nextEnabled(activeIndex, 1));
        break;
      case 'ArrowUp':
        event.preventDefault();
        void moveTo(nextEnabled(activeIndex, -1));
        break;
      case 'Home':
        event.preventDefault();
        void moveTo(firstEnabled());
        break;
      case 'End':
        event.preventDefault();
        void moveTo(lastEnabled());
        break;
      case 'Enter':
      case ' ':
        event.preventDefault();
        choose(flatOptions[activeIndex]);
        break;
      case 'Escape':
        event.preventDefault();
        closeMenu();
        break;
      case 'Tab':
        closeMenu();
        break;
      default:
        break;
    }
  }

  function handleWindowMousedown(event: MouseEvent) {
    if (!open) return;
    if (rootEl && event.target instanceof Node && rootEl.contains(event.target)) return;
    closeMenu(false);
  }
</script>

<svelte:window onmousedown={handleWindowMousedown} />

<div class="select-root {className}" bind:this={rootEl}>
  <button
    type="button"
    class="select-trigger"
    class:open
    bind:this={triggerEl}
    {id}
    {name}
    {title}
    {disabled}
    role="combobox"
    aria-haspopup="listbox"
    aria-expanded={open}
    aria-controls={listboxId}
    aria-label={ariaLabel || undefined}
    onclick={toggle}
    onkeydown={handleTriggerKeydown}
  >
    <span class="select-value">{selectedLabel}</span>
    <span class="select-chevron" aria-hidden="true">{@html IconChevronDown}</span>
  </button>

  {#if open}
    <div
      class="select-panel"
      id={listboxId}
      role="listbox"
      tabindex="-1"
      aria-label={ariaLabel || undefined}
      onkeydown={handleListKeydown}
    >
      {#if groups.length > 0}
        {#each groups as group, groupIndex (group.label)}
          <div class="select-group" role="group" aria-label={group.label}>
            <div class="select-group-label">{group.label}</div>
            {#each group.options as option, optionIndex (option.value)}
              {@const index = groupOffset(groupIndex) + optionIndex}
              <button
                type="button"
                class="select-option"
                class:selected={option.value === value}
                class:active={index === activeIndex}
                role="option"
                aria-selected={option.value === value}
                disabled={option.disabled}
                tabindex="-1"
                data-value={option.value}
                bind:this={optionEls[index]}
                onclick={() => choose(option)}
                onmousemove={() => (activeIndex = index)}
              >
                <span class="select-option-label">{option.label}</span>
                {#if option.icon}
                  <span class="select-option-icon" aria-hidden="true">{@html option.icon}</span>
                {/if}
                {#if option.value === value}
                  <span class="select-check" aria-hidden="true">{@html IconCheck}</span>
                {/if}
              </button>
            {/each}
          </div>
        {/each}
      {:else}
        {#each options as option, index (option.value)}
          <button
            type="button"
            class="select-option"
            class:selected={option.value === value}
            class:active={index === activeIndex}
            role="option"
            aria-selected={option.value === value}
            disabled={option.disabled}
            tabindex="-1"
            data-value={option.value}
            bind:this={optionEls[index]}
            onclick={() => choose(option)}
            onmousemove={() => (activeIndex = index)}
          >
            <span class="select-option-label">{option.label}</span>
            {#if option.icon}
              <span class="select-option-icon" aria-hidden="true">{@html option.icon}</span>
            {/if}
            {#if option.value === value}
              <span class="select-check" aria-hidden="true">{@html IconCheck}</span>
            {/if}
          </button>
        {/each}
      {/if}
    </div>
  {/if}
</div>

<style>
  .select-root {
    position: relative;
    display: inline-block;
    vertical-align: middle;
  }

  .select-trigger {
    position: relative;
    display: inline-flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    width: 100%;
    background-color: var(--bg-surface);
    color: var(--text-primary);
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    padding: 0.45rem 2rem 0.45rem 0.7rem;
    font: inherit;
    line-height: 1.2;
    text-align: left;
    cursor: pointer;
    transition: border-color 0.15s, box-shadow 0.15s;
  }

  .select-trigger:focus-visible,
  .select-trigger.open {
    border-color: var(--accent);
    outline: none;
    box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 30%, transparent);
  }

  .select-trigger:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .select-value {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .select-chevron {
    position: absolute;
    right: 0.6rem;
    top: 50%;
    display: inline-flex;
    width: 0.75rem;
    height: 0.75rem;
    transform: translateY(-50%);
    color: var(--text-secondary);
    pointer-events: none;
  }

  .select-chevron :global(svg) {
    width: 100%;
    height: 100%;
  }

  .select-panel {
    position: absolute;
    left: 0;
    top: calc(100% + 0.25rem);
    z-index: 1000;
    min-width: 100%;
    max-width: min(28rem, 90vw);
    max-height: 18rem;
    overflow-y: auto;
    background-color: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: 0.4rem;
    box-shadow: 0 10px 30px rgba(0, 0, 0, 0.45);
    padding: 0.25rem;
  }

  .select-group + .select-group {
    margin-top: 0.25rem;
  }

  .select-group-label {
    padding: 0.35rem 0.7rem 0.2rem;
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.03em;
    color: var(--text-secondary);
  }

  .select-group .select-option {
    padding-left: 1.1rem;
  }

  .select-option {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    width: 100%;
    padding: 0.5rem 0.7rem;
    border: none;
    border-radius: 0.3rem;
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    text-align: left;
    cursor: pointer;
  }

  .select-option:hover,
  .select-option.active,
  .select-option:focus-visible {
    background-color: var(--bg-hover);
    outline: none;
  }

  .select-option.selected {
    color: var(--accent);
  }

  .select-option:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }

  .select-option-label {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .select-option-icon,
  .select-check {
    display: inline-flex;
    width: 1rem;
    height: 1rem;
    flex-shrink: 0;
  }

  .select-option-icon :global(svg),
  .select-check :global(svg) {
    width: 100%;
    height: 100%;
  }
</style>
