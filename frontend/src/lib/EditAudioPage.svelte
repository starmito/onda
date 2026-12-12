<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import EditAudioWorkspace from './EditAudioWorkspace.svelte';
	import {
		createEditProject,
		getEditProject,
		listEditProjects,
		listEditSources,
		updateEditProject,
		type EditProjectSummary,
		type EditSourcesResponse,
	} from './editAudio/api';
	import type { EditProject } from './editAudio/model';

	interface Props {
		onnotify?: (message: string, type?: 'info' | 'error') => void;
	}

	let { onnotify = () => {} }: Props = $props();

	function blankProject(): EditProject {
		return {
			schema: 1,
			id: '',
			name: 'Proyecto sin título',
			sampleRate: 44100,
			duration: 0,
			tracks: [],
			createdAt: '',
			updatedAt: '',
		};
	}

	let sources = $state<EditSourcesResponse | null>(null);
	let projects = $state<EditProjectSummary[]>([]);
	let project = $state<EditProject>(blankProject());
	let status = $state('Sin guardar');
	let saving = $state(false);
	let loadError = $state('');
	let pickId = $state('');

	let saveTimer: ReturnType<typeof setTimeout> | null = null;
	let saveAgain = false;

	onMount(async () => {
		await Promise.all([loadSources(), refreshProjects()]);
	});

	onDestroy(() => {
		clearSaveTimer();
	});

	function clearSaveTimer() {
		if (saveTimer !== null) {
			clearTimeout(saveTimer);
			saveTimer = null;
		}
	}

	async function loadSources() {
		try {
			sources = await listEditSources();
			loadError = '';
		} catch (error) {
			loadError = error instanceof Error ? error.message : String(error);
			onnotify(`No se pudieron cargar los stems: ${loadError}`, 'error');
		}
	}

	async function refreshProjects() {
		try {
			projects = await listEditProjects();
		} catch {
			// The list is a convenience: keep the editor usable if it fails.
		}
	}

	function handleChange(next: EditProject, immediate = false) {
		// El workspace mantiene su propia copia del proyecto. Tras el primer
		// guardado el id llega en la respuesta, pero esa copia puede seguir sin
		// él; sin heredarlo, el siguiente cambio crearía un proyecto nuevo.
		project = { ...next, id: next.id || project.id };
		status = 'Sin guardar';
		clearSaveTimer();
		if (immediate) {
			void saveNow();
			return;
		}
		saveTimer = setTimeout(() => {
			saveTimer = null;
			void saveNow();
		}, 2000);
	}

	async function saveNow(): Promise<boolean> {
		if (saving) {
			saveAgain = true;
			return false;
		}
		if (project.tracks.length === 0 || project.duration <= 0) {
			status = 'Sin guardar';
			return false;
		}
		saving = true;
		status = 'Guardando…';
		try {
			const saved = project.id
				? await updateEditProject(project.id, project)
				: await createEditProject(project);
			project = saved;
			status = 'Guardado';
			pickId = saved.id;
			await refreshProjects();
			return true;
		} catch (error) {
			status = 'Error al guardar';
			onnotify(error instanceof Error ? error.message : String(error), 'error');
			return false;
		} finally {
			saving = false;
			if (saveAgain) {
				saveAgain = false;
				void saveNow();
			}
		}
	}

	function handleSave() {
		clearSaveTimer();
		void saveNow();
	}

	function handleSaveAs() {
		const name = window.prompt('Nombre del nuevo proyecto', project.name || 'Proyecto');
		if (name === null) return;
		const trimmed = name.trim();
		if (!trimmed) return;
		project = { ...blankProject(), name: trimmed, tracks: project.tracks, duration: project.duration };
		status = 'Sin guardar';
		clearSaveTimer();
		void saveNow();
	}

	async function loadProject() {
		if (!pickId) return;
		try {
			project = await getEditProject(pickId);
			status = 'Guardado';
			clearSaveTimer();
		} catch (error) {
			onnotify(error instanceof Error ? error.message : String(error), 'error');
		}
	}

	function newProject() {
		project = blankProject();
		status = 'Sin guardar';
		pickId = '';
		clearSaveTimer();
	}
</script>

<section class="edit-audio-page">
	<div class="project-bar">
		<div class="project-group">
			<label for="edit-project-select">Proyectos</label>
			<select id="edit-project-select" bind:value={pickId}>
				<option value="">—</option>
				{#each projects as item (item.id)}
					<option value={item.id}>{item.name}</option>
				{/each}
			</select>
			<button class="btn" onclick={loadProject} disabled={!pickId}>Cargar</button>
			<button class="btn" onclick={newProject}>Nuevo</button>
		</div>
		{#if loadError}
			<span class="error">No se pudieron listar los stems: {loadError}</span>
		{/if}
	</div>

	<div class="workspace-host">
		<EditAudioWorkspace
			{project}
			{sources}
			{status}
			{saving}
			onchange={handleChange}
			onsave={handleSave}
			onsaveas={handleSaveAs}
			{onnotify}
		/>
	</div>
</section>

<style>
	.edit-audio-page {
		display: flex;
		flex-direction: column;
		flex: 1;
		min-height: 0;
	}

	.project-bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem;
		padding-bottom: 0.5rem;
	}

	.project-group {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-size: 0.8rem;
		color: var(--text-secondary);
	}

	.project-group select {
		padding: 0.3rem 0.5rem;
		border-radius: 6px;
		border: 1px solid var(--bg-hover);
		background: var(--bg-primary);
		color: var(--text-primary);
	}

	.btn {
		padding: 0.35rem 0.7rem;
		border: 1px solid var(--bg-hover);
		border-radius: 6px;
		background: var(--bg-primary);
		color: var(--text-primary);
		cursor: pointer;
		font-size: 0.8rem;
	}

	.btn:hover:not(:disabled) {
		background: var(--bg-hover);
	}

	.btn:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}

	.error {
		color: var(--danger, #e74c3c);
		font-size: 0.75rem;
	}

	.workspace-host {
		flex: 1;
		min-height: 0;
		display: flex;
	}
</style>
