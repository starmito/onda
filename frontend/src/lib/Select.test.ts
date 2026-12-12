import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, unmount, tick } from 'svelte';
import Select from './Select.svelte';

type Option = { value: string; label: string; disabled?: boolean; icon?: string };

const options: Option[] = [
  { value: 'wav', label: 'WAV' },
  { value: 'mp3', label: 'MP3' },
  { value: 'flac', label: 'FLAC' },
];

const groups = [
  {
    label: 'Roformer',
    options: [
      { value: 'bs_roformer', label: 'BS-Roformer' },
      { value: 'viperx', label: 'ViperX' },
    ],
  },
  {
    label: 'Demucs',
    options: [{ value: 'htdemucs', label: 'HTDemucs' }],
  },
];

let target: HTMLDivElement;

function render(props: Record<string, unknown> = {}) {
  return mount(Select, { target, props: { options, ...props } });
}

function trigger(): HTMLButtonElement {
  return target.querySelector('.select-trigger') as HTMLButtonElement;
}

function panel(): HTMLElement | null {
  return target.querySelector('[role="listbox"]');
}

function optionEls(): HTMLButtonElement[] {
  return Array.from(target.querySelectorAll('[role="option"]')) as HTMLButtonElement[];
}

async function openWithClick() {
  trigger().click();
  await tick();
}

async function pressKey(key: string) {
  const el = (document.activeElement as HTMLElement) ?? trigger();
  el.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true }));
  await tick();
}

beforeEach(() => {
  document.body.innerHTML = '';
  target = document.createElement('div');
  document.body.appendChild(target);
});

afterEach(() => {
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

describe('Select', () => {
  it('abre y cierra con clic en el disparador', async () => {
    const app = render();
    expect(panel()).toBeNull();

    await openWithClick();
    expect(panel()).not.toBeNull();
    expect(trigger().getAttribute('aria-expanded')).toBe('true');

    trigger().click();
    await tick();
    expect(panel()).toBeNull();
    expect(trigger().getAttribute('aria-expanded')).toBe('false');

    unmount(app);
  });

  it('selecciona una opción y emite el valor correcto', async () => {
    const onchange = vi.fn();
    const app = render({ onchange });

    await openWithClick();
    const mp3 = optionEls().find((el) => el.dataset.value === 'mp3');
    mp3?.click();
    await tick();

    expect(onchange).toHaveBeenCalledWith('mp3');
    expect(trigger().textContent).toContain('MP3');
    expect(panel()).toBeNull();

    unmount(app);
  });

  it('con teclado ArrowDown + Enter selecciona la primera opción', async () => {
    const onchange = vi.fn();
    const app = render({ onchange });

    trigger().focus();
    await pressKey('ArrowDown');
    expect(panel()).not.toBeNull();

    await pressKey('Enter');
    expect(onchange).toHaveBeenCalledWith('wav');
    expect(panel()).toBeNull();

    unmount(app);
  });

  it('deshabilitado no abre el panel', async () => {
    const app = render({ disabled: true });

    trigger().click();
    await tick();

    expect(panel()).toBeNull();
    expect(trigger().disabled).toBe(true);

    unmount(app);
  });

  it('renderiza el valor inicial y los grupos', async () => {
    const app = render({ value: 'viperx', options: [], groups });

    expect(trigger().textContent).toContain('ViperX');

    await openWithClick();
    const renderedGroups = target.querySelectorAll('[role="group"]');
    expect(renderedGroups).toHaveLength(2);
    expect(renderedGroups[0].getAttribute('aria-label')).toBe('Roformer');
    const selected = optionEls().find((el) => el.getAttribute('aria-selected') === 'true');
    expect(selected?.dataset.value).toBe('viperx');

    unmount(app);
  });

  it('clic fuera cierra el panel', async () => {
    const app = render();

    await openWithClick();
    expect(panel()).not.toBeNull();

    document.body.dispatchEvent(new MouseEvent('mousedown', { bubbles: true }));
    await tick();

    expect(panel()).toBeNull();

    unmount(app);
  });
});
