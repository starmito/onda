<script lang="ts">
	import { IconMenu, IconUser, IconTone, IconBPM, IconDAW, IconMIDI, IconSpectrogram, IconExport, IconHelp, IconSettings, IconFlagES, IconFlagEN } from './icons';

	/**
	 * Sidebar.svelte — Sidebar vertical colapsable al estilo vocalremover.org
	 *
	 * Props (Svelte 5 $props):
	 *   activeTab  : string     — id del tab activo
	 *   collapsed  : boolean    — colapsado/expandido
	 *   ontoggle   : () => void — colapsar/expandir
	 *   ontabchange: (string) => void — cambiar tab activo
	 */
	let {
		activeTab = '',
		collapsed = false,
		presets = [] as { id: string; name: string; icon?: string }[],
		ontoggle = () => {},
		ontabchange = (tabId: string) => {},
	}: {
		activeTab?: string;
		collapsed?: boolean;
		presets?: { id: string; name: string; icon?: string }[];
		ontoggle?: () => void;
		ontabchange?: (tabId: string) => void;
	} = $props();

	const customItem = { id: 'personalizado', name: 'Personalizado', icon: IconUser };

	const staticItems = [
		{ id: 'pitch',       name: 'Cambiar Tono',        icon: IconTone },
		{ id: 'editor',      name: 'Editar Audio',        icon: IconDAW },
		{ id: 'export',      name: 'Unir y exportar',     icon: IconExport },
		{ id: 'bpm',         name: 'Detectar velocidad',  icon: IconBPM },
		{ id: 'daw',         name: 'DAW',                 icon: IconDAW },
		{ id: 'midi',        name: 'Piano Roll',          icon: IconMIDI },
		{ id: 'spectrogram', name: 'Espectrograma',       icon: IconSpectrogram },
	];

	const bottomItems = [
		{ id: 'help',     name: 'Ayuda',               icon: IconHelp },
		{ id: 'settings', name: 'Ajustes',             icon: IconSettings },
	];

	function handleClick(tabId: string) {
		ontabchange(tabId);
	}

	let lang = $state('es');
</script>

<aside class="sidebar" class:collapsed>
	<!-- Botón toggle arriba del todo -->
	<button class="toggle-btn" onclick={ontoggle} aria-label={collapsed ? 'Expandir sidebar' : 'Colapsar sidebar'}>
		<span class="icon-only">{@html IconMenu}</span>
		<span class="label-text">Menú</span>
	</button>

	<!-- Presets (desde backend) -->
	{#each presets as item (item.id)}
		<button
			class="nav-item top-item"
			class:active={activeTab === item.id}
			onclick={() => handleClick(item.id)}
		>
			<span class="icon-only">{@html item.icon}</span>
			<span class="label-text">{item.name}</span>
		</button>
	{/each}

	<!-- Personalizado -->
	<button
		class="nav-item top-item"
		class:active={activeTab === customItem.id}
		onclick={() => handleClick(customItem.id)}
	>
		<span class="icon-only">{@html customItem.icon}</span>
		<span class="label-text">{customItem.name}</span>
	</button>

	<!-- Separador -->
	<div class="separator" role="separator"></div>

	<!-- Items estáticos (pitch, bpm, daw) -->
	{#each staticItems as item (item.id)}
		<button
			class="nav-item top-item"
			class:active={activeTab === item.id}
			onclick={() => handleClick(item.id)}
		>
			<span class="icon-only">{@html item.icon}</span>
			<span class="label-text">{item.name}</span>
		</button>
	{/each}

	<!-- Spacer para empujar bottomItems al fondo -->
	<div class="spacer"></div>

	<!-- Separador -->
	<div class="separator" role="separator"></div>

	<!-- Items del fondo -->
	{#each bottomItems as item (item.id)}
		<button
			class="nav-item bottom-item"
			class:active={activeTab === item.id}
			onclick={() => handleClick(item.id)}
		>
			<span class="icon-only">{@html item.icon}</span>
			<span class="label-text">{item.name}</span>
		</button>
	{/each}

	<!-- Selector de idioma -->
	<div class="lang-selector">
		<span class="icon-only">{@html lang === 'es' ? IconFlagES : IconFlagEN}</span>
		<span class="label-text">{lang === 'es' ? 'ES' : 'EN'}</span>
	</div>
</aside>

<style>
	.sidebar {
		display: flex;
		flex-direction: column;
		width: var(--sidebar-w);
		height: 100%;
		background: linear-gradient(
			to right,
			var(--accent) 0%,
			var(--accent-bg) 35%,
			var(--bg-primary) 100%
		);
		overflow-x: hidden;
		overflow-y: auto;
		transition: width 0.2s ease, background 0.2s ease;
		flex-shrink: 0;
	}

	.sidebar.collapsed {
		width: var(--sidebar-w-collapsed);
				background: linear-gradient(
					to right,
					var(--accent) 0%,
					var(--accent-bg) 45%,
					var(--bg-primary) 100%
				);
	}

	/* ---------- Botón toggle ---------- */
	.toggle-btn {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
		padding: 1.125rem 0.25rem 0.875rem;
		background: none;
		border: none;
		color: var(--text-secondary);
		font-size: 1.5rem;
		cursor: pointer;
		transition: background 0.15s;
		font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
		font-weight: 600;
		letter-spacing: 0.03em;
	}

	.toggle-btn:hover {
		background: var(--bg-hover);
	}

	/* ---------- Items de navegación ---------- */
	.nav-item {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
		padding: 0.75rem 0.25rem;
		background: none;
		border: none;
		border-left: none;
		border-bottom: 2px solid transparent;
		color: var(--text-secondary);
		font-size: 0.7rem;
		cursor: pointer;
		transition: background 0.15s, color 0.15s, border-color 0.15s;
		text-align: center;
		box-sizing: border-box;
		font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
		font-weight: 500;
		letter-spacing: 0.02em;
	}

	.nav-item:hover {
			background: var(--accent-subtle);
		}

		.nav-item.active {
			background: var(--accent-bg);
		border-bottom-color: var(--accent);
		color: var(--text-primary);
	}

	.top-item {
		padding: 1rem 0.25rem 0.75rem;
		gap: 0.375rem;
	}

	/* ---------- SVG icon sizing ---------- */
	.icon-only :global(svg) {
		width: 1.375rem;
		height: 1.375rem;
		display: block;
	}

	/* Top items get MUCH larger icons */
	.top-item .icon-only :global(svg) {
		width: 2.25rem;
		height: 2.25rem;
	}

	/* Bottom items stay smaller */
	.bottom-item .icon-only :global(svg) {
		width: 1.25rem;
		height: 1.25rem;
	}

	/* ---------- Icono y texto ---------- */
	.icon-only {
		font-size: 1.25rem;
		line-height: 1;
		display: flex;
		align-items: center;
		justify-content: center;
	}

	/* Top items: larger text, 2-line wrapping */
	.top-item .label-text {
		font-size: 0.75rem;
		line-height: 1.2;
		max-width: 6.25rem;
		word-break: break-word;
		overflow: hidden;
		text-align: center;
		display: block;
		white-space: normal;
	}

	/* Bottom items: smaller text, single line */
	.bottom-item .label-text {
		font-size: 0.6rem;
		line-height: 1.2;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		max-width: 100%;
	}

	/* Default label text (for toggle, language) */
	.label-text {
		font-size: 0.625rem;
		line-height: 1.2;
		overflow: hidden;
		text-overflow: ellipsis;
		max-width: 100%;
		white-space: nowrap;
		font-family: 'Segoe UI', system-ui, -apple-system, sans-serif;
		font-weight: 500;
		letter-spacing: 0.02em;
	}

	/* Cuando colapsado: ocultar texto */
	.collapsed .label-text {
		display: none;
	}

	.collapsed .nav-item {
		padding: 0.625rem 0;
	}

	.collapsed .toggle-btn {
		justify-content: center;
		padding: 0.875rem 0;
	}

	.collapsed .lang-selector {
		justify-content: center;
		padding: 0.625rem 0;
	}

	/* ---------- Separador ---------- */
	.separator {
		height: 1px;
		background: var(--bg-hover);
		margin: 0.25rem 1rem;
		flex-shrink: 0;
	}

	/* ---------- Spacer ---------- */
	.spacer {
		flex: 1;
		min-height: 1.25rem;
	}

	/* ---------- Selector de idioma ---------- */
	.lang-selector {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		width: 100%;
		padding: 0.5rem 0.25rem 1rem;
		color: var(--text-muted);
		font-size: 0.625rem;
		cursor: default;
	}

	/* En pantallas estrechas la barra no puede comerse el contenido:
	   se queda en iconos y las etiquetas desaparecen. Va al final y con
	   especificidad suficiente para ganar a .top-item .label-text. */
	@media (max-width: 900px) {
		.sidebar {
			width: var(--sidebar-w-collapsed);
		}
		.sidebar .label-text,
		.sidebar .top-item .label-text,
		.sidebar .bottom-item .label-text {
			display: none;
		}
	}
</style>
