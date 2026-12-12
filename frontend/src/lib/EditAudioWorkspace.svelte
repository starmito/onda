<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import WaveSurfer from 'wavesurfer.js';
	import {
		DEFAULT_FADE,
		clamp,
		silenceSegments,
		type EditProject,
		type Region,
		type Track,
	} from './editAudio/model';
	import { EditAudioEngine, type EngineTrack } from './editAudio/engine';
	import { resolveTrackUrl, type EditSourceStem, type EditSourcesResponse } from './editAudio/api';
	import {
		IconPlay,
		IconPause,
		IconSquare,
		IconPlus,
		IconSave,
		IconTrash,
		IconBan,
		IconMusic,
	} from './icons';

	interface Props {
		project: EditProject;
		sources: EditSourcesResponse | null;
		status: string;
		saving: boolean;
		onchange: (project: EditProject, immediate?: boolean) => void;
		onsave: () => void;
		onsaveas: () => void;
		onnotify: (message: string, type?: 'info' | 'error') => void;
	}

	let {
		project,
		sources,
		status,
		saving,
		onchange,
		onsave,
		onsaveas,
		onnotify,
	}: Props = $props();

	let current = $state<EditProject>(untrack(() => project));
	let tool = $state<'select' | 'silence'>('select');
	let zoom = $state(1);
	let isPlaying = $state(false);
	let playhead = $state(0);
	let selected = $state<{ trackId: string; regionId: string } | null>(null);
	let drag = $state<{ trackId: string; start: number; end: number } | null>(null);
	let importOpen = $state(false);
	let selectedSong = $state('');
	let selectedSubgroup = $state('Original');
	let selectedStems = $state<Record<string, boolean>>({});
	let loadProgress = $state<Record<string, number>>({});
	let trackErrors = $state<Record<string, string>>({});

	// El padre puede reemplazar el proyecto (cargar de la lista o «Guardar como»).
	// La copia local no sigue la prop por sí sola: sincroniza al cambiar de id.
	$effect(() => {
		if (project.id !== current.id) {
			current = project;
			selected = null;
			playhead = 0;
		}
	});

	const engine = new EditAudioEngine();
	let clock: number | null = null;
	let mounted = false;

	// Keep local state in sync when the parent loads or swaps a project.
	$effect(() => {
		if (mounted) current = project;
	});

	const trackUrls = $derived.by(() => {
		const map: Record<string, string | null> = {};
		for (const track of current.tracks) {
			map[track.id] = resolveTrackUrl(track.source, sources);
		}
		return map;
	});

	const currentSong = $derived(sources?.songs.find((song) => song.song === selectedSong) ?? null);
	const currentSubgroups = $derived(currentSong?.subgroups ?? []);
	const currentSubgroup = $derived(
		currentSubgroups.find((subgroup) => subgroup.name === selectedSubgroup) ?? currentSubgroups[0] ?? null,
	);
	const currentStems = $derived(currentSubgroup?.stems ?? []);
	const selectedStemList = $derived(currentStems.filter((stem) => selectedStems[stem.stem]));
	const hasTracks = $derived(current.tracks.length > 0);
	const duration = $derived(current.duration > 0 ? current.duration : 0);

	onMount(() => {
		mounted = true;
		window.addEventListener('keydown', handleKeydown);
		return () => {
			window.removeEventListener('keydown', handleKeydown);
			stopClock();
		};
	});

	onDestroy(() => {
		engine.destroy();
	});

	function handleKeydown(event: KeyboardEvent) {
		const target = event.target as HTMLElement | null;
		const tag = target?.tagName?.toLowerCase();
		if (tag === 'input' || tag === 'select' || tag === 'textarea') return;
		if (event.key === 'Delete' || event.key === 'Backspace') {
			if (selected) {
				event.preventDefault();
				deleteSelected();
			}
		}
	}

	function cloneProject(source: EditProject): EditProject {
		return {
			...source,
			tracks: source.tracks.map((track) => ({
				...track,
				source: { ...track.source },
				regions: track.regions.map((region) => ({ ...region })),
			})),
		};
	}

	function newId(prefix: string): string {
		return `${prefix}-${Math.random().toString(36).slice(2, 10)}`;
	}

	function updateTrack(trackId: string, mutate: (track: Track) => void, immediate = false) {
		const next = cloneProject(current);
		const track = next.tracks.find((item) => item.id === trackId);
		if (!track) return;
		mutate(track);
		current = next;
		onchange(next, immediate);
	}

	function formatTime(seconds: number): string {
		const safe = Number.isFinite(seconds) && seconds > 0 ? seconds : 0;
		const minutes = Math.floor(safe / 60);
		const secs = Math.floor(safe % 60);
		return `${minutes}:${secs.toString().padStart(2, '0')}`;
	}

	function percent(value: number): number {
		if (!duration) return 0;
		return (clamp(value, 0, duration) / duration) * 100;
	}

	function stemLabel(name: string): string {
		return name.replace(/\.[^.]+$/, '');
	}

	function timeFromEvent(event: MouseEvent, element: HTMLElement): number {
		const rect = element.getBoundingClientRect();
		const ratio = rect.width > 0 ? (event.clientX - rect.left) / rect.width : 0;
		return clamp(ratio, 0, 1) * duration;
	}

	function handlePointerDown(event: PointerEvent, track: Track) {
		const element = event.currentTarget as HTMLElement;
		const time = timeFromEvent(event, element);
		if (tool === 'silence') {
			drag = { trackId: track.id, start: time, end: time };
			try {
				element.setPointerCapture?.(event.pointerId);
			} catch {
				// Pointer capture is best-effort.
			}
			event.preventDefault();
			return;
		}

		const hit = silenceSegments(track, duration).find((region) => time >= region.start && time <= region.end);
		selected = hit ? { trackId: track.id, regionId: hit.id } : null;
		seekTo(time);
	}

	function handlePointerMove(event: PointerEvent, track: Track) {
		if (!drag || drag.trackId !== track.id) return;
		const element = event.currentTarget as HTMLElement;
		drag = { ...drag, end: timeFromEvent(event, element) };
	}

	function handlePointerUp(event: PointerEvent, track: Track) {
		if (!drag || drag.trackId !== track.id) return;
		const element = event.currentTarget as HTMLElement;
		const end = timeFromEvent(event, element);
		const start = drag.start;
		drag = null;
		const from = Math.min(start, end);
		const to = Math.max(start, end);
		if (to - from < 0.01) return;

		const id = newId('region');
		const fade = Math.min(DEFAULT_FADE, (to - from) / 2);
		const region: Region = { id, start: from, end: to, action: 'silence', fadeIn: fade, fadeOut: fade };
		updateTrack(track.id, (item) => {
			item.regions = [...item.regions, region];
		});
		selected = { trackId: track.id, regionId: id };
	}

	function deleteSelected() {
		if (!selected) return;
		const { trackId, regionId } = selected;
		selected = null;
		updateTrack(trackId, (track) => {
			track.regions = track.regions.filter((region) => region.id !== regionId);
		}, true);
	}

	function deleteTrack(trackId: string) {
		const next = cloneProject(current);
		next.tracks = next.tracks.filter((track) => track.id !== trackId);
		engine.unload(trackId);
		if (selected?.trackId === trackId) selected = null;
		current = next;
		onchange(next, true);
	}

	function buildEngineTracks(): EngineTrack[] {
		const tracks: EngineTrack[] = [];
		for (const track of current.tracks) {
			const url = trackUrls[track.id];
			if (!url) {
				trackErrors = { ...trackErrors, [track.id]: 'Audio no disponible' };
				continue;
			}
			tracks.push({
				id: track.id,
				url,
				gainDb: track.gainDb,
				pan: track.pan,
				mute: track.mute,
				solo: track.solo,
				regions: track.regions,
			});
		}
		return tracks;
	}

	async function ensureLoaded(tracks: EngineTrack[]) {
		for (const track of tracks) {
			if (engine.isLoaded(track.id)) continue;
			try {
				await engine.loadTrack(track, (progress) => {
					loadProgress = {
						...loadProgress,
						[progress.trackId]: progress.total > 0 ? progress.loaded / progress.total : 0.5,
					};
				});
				loadProgress = { ...loadProgress, [track.id]: 1 };
				const nextErrors = { ...trackErrors };
				delete nextErrors[track.id];
				trackErrors = nextErrors;
			} catch (error) {
				trackErrors = { ...trackErrors, [track.id]: error instanceof Error ? error.message : String(error) };
			}
		}
	}

	async function togglePlay() {
		if (isPlaying) {
			engine.pause();
			playhead = engine.currentTime;
			isPlaying = false;
			stopClock();
			return;
		}
		const tracks = buildEngineTracks();
		if (tracks.length === 0) {
			onnotify('No hay pistas con audio disponible. Importa stems para reproducir.', 'error');
			return;
		}
		try {
			await engine.ensureContext();
			await ensureLoaded(tracks);
			engine.play(tracks, playhead, duration);
			isPlaying = true;
			startClock();
		} catch (error) {
			onnotify(error instanceof Error ? error.message : String(error), 'error');
		}
	}

	function handleStop() {
		engine.stop();
		isPlaying = false;
		playhead = 0;
		stopClock();
	}

	function seekTo(time: number) {
		const target = clamp(time, 0, duration);
		playhead = target;
		engine.seek(target);
	}

	function startClock() {
		stopClock();
		const tick = () => {
			playhead = engine.currentTime;
			if (duration > 0 && playhead >= duration - 0.001) {
				engine.stop();
				isPlaying = false;
				playhead = 0;
				stopClock();
				return;
			}
			if (isPlaying) clock = requestAnimationFrame(tick);
		};
		clock = requestAnimationFrame(tick);
	}

	function stopClock() {
		if (clock !== null) {
			cancelAnimationFrame(clock);
			clock = null;
		}
	}

	function onToolChange(next: 'select' | 'silence') {
		tool = next;
		if (next === 'silence') selected = null;
	}

	function openImport() {
		if (sources && sources.songs.length > 0) {
			selectedSong = sources.songs[0].song;
			selectedSubgroup = sources.songs[0].subgroups[0]?.name ?? 'Original';
		}
		selectedStems = {};
		importOpen = true;
	}

	function onSongChange(event: Event) {
		selectedSong = (event.currentTarget as HTMLSelectElement).value;
		const song = sources?.songs.find((entry) => entry.song === selectedSong);
		selectedSubgroup = song?.subgroups[0]?.name ?? 'Original';
		selectedStems = {};
	}

	function onSubgroupChange(event: Event) {
		selectedSubgroup = (event.currentTarget as HTMLSelectElement).value;
		selectedStems = {};
	}

	function toggleStem(stem: string) {
		selectedStems = { ...selectedStems, [stem]: !selectedStems[stem] };
	}

	function importSelected() {
		const stems: EditSourceStem[] = selectedStemList;
		if (stems.length === 0) {
			onnotify('Selecciona al menos un stem.', 'error');
			return;
		}
		const next = cloneProject(current);
		if (!next.name || next.name === 'Proyecto sin título') {
			next.name = `${selectedSong} · ${selectedSubgroup}`;
		}
		let maxDuration = next.duration;
		for (const stem of stems) {
			const subgroup = selectedSubgroup === 'Original' ? null : selectedSubgroup;
			const duplicate = next.tracks.some(
				(track) =>
					track.source.song === selectedSong &&
					track.source.subgroup === subgroup &&
					track.source.stem === stem.stem,
			);
			if (duplicate) continue;
			next.tracks.push({
				id: newId('track'),
				name: stemLabel(stem.stem),
				source: { song: selectedSong, subgroup, stem: stem.stem },
				gainDb: 0,
				pan: 0,
				mute: false,
				solo: false,
				regions: [],
			});
			if (stem.duration > maxDuration) maxDuration = stem.duration;
		}
		next.duration = maxDuration > 0 ? maxDuration : Math.max(next.duration, 1);
		current = next;
		selectedStems = {};
		importOpen = false;
		onchange(next, true);
	}

	function waveform(node: HTMLElement, params: { url: string }) {
		let ws: WaveSurfer | null = null;
		let currentUrl = '';

		function create(url: string) {
			ws?.destroy();
			node.innerHTML = '';
			currentUrl = url;
			ws = WaveSurfer.create({
				container: node,
				height: 64,
				waveColor: 'var(--accent)',
				progressColor: 'var(--accent-light)',
				cursorColor: 'transparent',
				normalize: true,
				interact: false,
			});
			ws.load(url);
		}

		if (params.url) create(params.url);

		return {
			update(next: { url: string }) {
				if (!next.url) {
					ws?.destroy();
					ws = null;
					node.innerHTML = '';
					currentUrl = '';
					return;
				}
				if (next.url !== currentUrl) create(next.url);
			},
			destroy() {
				ws?.destroy();
				ws = null;
			},
		};
	}
</script>

<section class="edit-audio">
	<div class="transport">
		<div class="transport-controls">
			<button class="btn icon-btn" onclick={togglePlay} title={isPlaying ? 'Pausar' : 'Reproducir'} aria-label={isPlaying ? 'Pausar' : 'Reproducir'}>
				{#if isPlaying}{@html IconPause}{:else}{@html IconPlay}{/if}
			</button>
			<button class="btn icon-btn" onclick={handleStop} title="Detener" aria-label="Detener">
				{@html IconSquare}
			</button>
			<span class="time" data-testid="time-display">{formatTime(playhead)} / {formatTime(duration)}</span>
		</div>

		<div class="tools">
			<button class="btn" class:active={tool === 'select'} onclick={() => onToolChange('select')}>Seleccionar</button>
			<button class="btn" class:active={tool === 'silence'} onclick={() => onToolChange('silence')}>
				{@html IconBan} Silenciar
			</button>
		</div>

		<div class="zoom">
			<label for="edit-zoom">Zoom</label>
			<input id="edit-zoom" type="range" min="1" max="8" step="1" bind:value={zoom} />
		</div>

		<div class="actions">
			<button class="btn primary" onclick={openImport}>{@html IconPlus} Importar stems</button>
			<button class="btn" onclick={onsave} disabled={saving || !hasTracks}>{@html IconSave} Guardar</button>
			<button class="btn" onclick={onsaveas} disabled={!hasTracks}>Guardar como</button>
			<span class="status" class:saving>{status}</span>
		</div>
	</div>

	{#if importOpen}
		<div class="import-panel">
			<div class="import-row">
				<label>
					Canción
					<select value={selectedSong} onchange={onSongChange}>
						{#each sources?.songs ?? [] as song (song.song)}
							<option value={song.song}>{song.song}</option>
						{/each}
					</select>
				</label>
				<label>
					Subgrupo
					<select value={selectedSubgroup} onchange={onSubgroupChange}>
						{#each currentSubgroups as subgroup (subgroup.name)}
							<option value={subgroup.name}>{subgroup.name}</option>
						{/each}
					</select>
				</label>
				<button class="btn" onclick={() => (importOpen = false)}>Cancelar</button>
			</div>
			<div class="stem-list">
				{#each currentStems as stem (stem.stem)}
					<label class="stem-option">
						<input type="checkbox" checked={!!selectedStems[stem.stem]} onchange={() => toggleStem(stem.stem)} />
						<span>{stem.stem}</span>
						<span class="stem-duration">{formatTime(stem.duration)}</span>
					</label>
				{:else}
					<p class="muted">No hay stems en este subgrupo.</p>
				{/each}
			</div>
			<div class="import-actions">
				<button class="btn primary" onclick={importSelected} disabled={selectedStemList.length === 0}>
					Importar {selectedStemList.length > 0 ? `(${selectedStemList.length})` : ''}
				</button>
			</div>
		</div>
	{/if}

	{#if !hasTracks}
		<div class="empty-state">
			{@html IconMusic}
			<h2>No hay pistas todavía</h2>
			<p>Importa los stems de una canción para verlos como pistas sincronizadas y silenciar tramos sin desplazar el audio.</p>
			<button class="btn primary" onclick={openImport}>{@html IconPlus} Importar stems</button>
		</div>
	{:else}
		<div class="editor-scroll">
			<div class="editor" style={`--zoom:${zoom}`}>
				<div class="lane-header">
					<div class="track-heading">Pistas</div>
					<div class="timeline-heading">
						<span>{current.name}</span>
						<span class="muted">{formatTime(duration)} · {current.tracks.length} pistas</span>
					</div>
				</div>

				{#each current.tracks as track (track.id)}
					<div class="track-controls">
						<div class="track-title">
							<span class="track-name" title={track.name}>{track.name}</span>
							<button class="mini danger" onclick={() => deleteTrack(track.id)} title="Quitar pista" aria-label={`Quitar ${track.name}`}>
								{@html IconTrash}
							</button>
						</div>
						<div class="mix-buttons">
							<button class="mini" class:active={track.mute} onclick={() => updateTrack(track.id, (t) => (t.mute = !t.mute))} title="Silenciar pista">M</button>
							<button class="mini" class:active={track.solo} onclick={() => updateTrack(track.id, (t) => (t.solo = !t.solo))} title="Solo">S</button>
						</div>
						<label class="slider-label">
							Ganancia
							<input
								type="range"
								min="-60"
								max="12"
								step="1"
								value={track.gainDb}
								oninput={(e) => updateTrack(track.id, (t) => (t.gainDb = Number((e.currentTarget as HTMLInputElement).value)))}
							/>
							<span class="value">{track.gainDb} dB</span>
						</label>
						<label class="slider-label">
							Pan
							<input
								type="range"
								min="-1"
								max="1"
								step="0.05"
								value={track.pan}
								oninput={(e) => updateTrack(track.id, (t) => (t.pan = Number((e.currentTarget as HTMLInputElement).value)))}
							/>
							<span class="value">{track.pan.toFixed(2)}</span>
						</label>
					</div>

					<div class="lane" data-track-id={track.id} style={`width:${zoom * 100}%`}>
						{#if trackUrls[track.id]}
							<div class="wave" use:waveform={{ url: trackUrls[track.id] as string }}></div>
						{:else}
							<div class="wave-missing">Audio no disponible</div>
						{/if}
						{#if trackErrors[track.id]}
							<div class="lane-error">{trackErrors[track.id]}</div>
						{/if}
						{#if loadProgress[track.id] !== undefined && loadProgress[track.id] < 1}
							<div class="lane-loading">Cargando… {Math.round((loadProgress[track.id] ?? 0) * 100)}%</div>
						{/if}
						<div
							class="lane-overlay"
							data-testid={`lane-overlay-${track.id}`}
							role="application"
							aria-label={`Línea de tiempo de ${track.name}`}
							onpointerdown={(event) => handlePointerDown(event, track)}
							onpointermove={(event) => handlePointerMove(event, track)}
							onpointerup={(event) => handlePointerUp(event, track)}
						>
							{#each track.regions as region (region.id)}
								<div
									class="region region-{region.action}"
									class:selected={selected?.trackId === track.id && selected?.regionId === region.id}
									style={`left:${percent(region.start)}%;width:${percent(region.end) - percent(region.start)}%`}
									title={`${region.action} ${region.start.toFixed(2)}s – ${region.end.toFixed(2)}s`}
								></div>
							{/each}
							{#if drag && drag.trackId === track.id}
								<div
									class="region region-silence dragging"
									style={`left:${percent(Math.min(drag.start, drag.end))}%;width:${percent(Math.max(drag.start, drag.end)) - percent(Math.min(drag.start, drag.end))}%`}
								></div>
							{/if}
						</div>
					</div>
				{/each}

				<div class="playhead" style={`left:calc(15rem + (100% - 15rem) * ${duration ? playhead / duration : 0})`}></div>
			</div>
		</div>
	{/if}

	{#if selected}
		<div class="selection-bar">
			<span>Región seleccionada · {selected.regionId}</span>
			<button class="btn danger" onclick={deleteSelected}>{@html IconTrash} Eliminar región (Supr)</button>
		</div>
	{/if}
</section>

<style>
	.edit-audio {
		display: flex;
		flex-direction: column;
		height: 100%;
		min-height: 0;
		color: var(--text-primary);
	}

	.transport {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem 1.25rem;
		padding: 0.75rem 1rem;
		border-bottom: 1px solid var(--bg-hover);
		background: var(--bg-secondary);
	}

	.transport-controls,
	.tools,
	.zoom,
	.actions {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.actions {
		margin-left: auto;
		flex-wrap: wrap;
	}

	.time {
		font-variant-numeric: tabular-nums;
		font-weight: 600;
		color: var(--text-secondary);
	}

	.btn {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		padding: 0.4rem 0.7rem;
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

	.btn.active,
	.btn.primary {
		background: var(--accent);
		border-color: var(--accent);
		color: #fff;
	}

	.btn.danger {
		border-color: var(--danger, #e74c3c);
		color: var(--danger, #e74c3c);
	}

	.btn :global(svg),
	.mini :global(svg) {
		width: 1rem;
		height: 1rem;
	}

	.icon-btn {
		padding: 0.45rem;
	}

	.status {
		font-size: 0.75rem;
		color: var(--text-muted);
	}

	.status.saving {
		color: var(--accent-light, var(--accent));
	}

	.import-panel {
		padding: 0.75rem 1rem;
		border-bottom: 1px solid var(--bg-hover);
		background: var(--bg-tertiary, var(--bg-secondary));
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
	}

	.import-row {
		display: flex;
		flex-wrap: wrap;
		gap: 0.75rem;
		align-items: end;
	}

	.import-row label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		font-size: 0.75rem;
		color: var(--text-secondary);
	}

	.import-row select {
		padding: 0.35rem 0.5rem;
		border-radius: 6px;
		border: 1px solid var(--bg-hover);
		background: var(--bg-primary);
		color: var(--text-primary);
	}

	.stem-list {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(13rem, 1fr));
		gap: 0.35rem 1rem;
		max-height: 12rem;
		overflow: auto;
	}

	.stem-option {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-size: 0.8rem;
	}

	.stem-duration {
		margin-left: auto;
		color: var(--text-muted);
		font-variant-numeric: tabular-nums;
	}

	.import-actions {
		display: flex;
		justify-content: flex-end;
	}

	.empty-state {
		flex: 1;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding: 2rem;
		text-align: center;
		color: var(--text-secondary);
	}

	.empty-state :global(svg) {
		width: 3rem;
		height: 3rem;
		color: var(--accent);
	}

	.empty-state h2 {
		margin: 0;
		font-size: 1.15rem;
		color: var(--text-primary);
	}

	.empty-state p {
		max-width: 34rem;
		margin: 0;
		font-size: 0.85rem;
	}

	.editor-scroll {
		flex: 1;
		min-height: 0;
		overflow: auto;
	}

	.editor {
		position: relative;
		display: grid;
		grid-template-columns: 15rem 1fr;
		min-width: 100%;
	}

	.lane-header,
	.track-controls,
	.lane {
		border-bottom: 1px solid var(--bg-hover);
	}

	.lane-header {
		display: contents;
	}

	.track-heading {
		padding: 0.5rem 0.75rem;
		font-weight: 600;
		font-size: 0.8rem;
		color: var(--text-secondary);
		border-right: 1px solid var(--bg-hover);
	}

	.timeline-heading {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		padding: 0.5rem 0.75rem;
		font-size: 0.8rem;
		overflow: hidden;
	}

	.track-controls {
		padding: 0.4rem 0.6rem;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		border-right: 1px solid var(--bg-hover);
		background: var(--bg-secondary);
	}

	.track-title {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.track-name {
		font-weight: 600;
		font-size: 0.8rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.mix-buttons {
		display: flex;
		gap: 0.25rem;
	}

	.mini {
		border: 1px solid var(--bg-hover);
		border-radius: 4px;
		background: var(--bg-primary);
		color: var(--text-secondary);
		cursor: pointer;
		font-size: 0.7rem;
		padding: 0.15rem 0.35rem;
	}

	.mini.active {
		background: var(--accent);
		border-color: var(--accent);
		color: #fff;
	}

	.mini.danger {
		color: var(--danger, #e74c3c);
	}

	.slider-label {
		display: grid;
		grid-template-columns: auto 1fr auto;
		align-items: center;
		gap: 0.35rem;
		font-size: 0.65rem;
		color: var(--text-muted);
	}

	.slider-label input[type='range'] {
		width: 100%;
	}

	.value {
		font-variant-numeric: tabular-nums;
	}

	.lane {
		position: relative;
		height: 88px;
		min-width: 100%;
		background: var(--bg-primary);
	}

	.wave {
		position: absolute;
		inset: 0;
	}

	.wave-missing {
		position: absolute;
		inset: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		font-size: 0.8rem;
		color: var(--danger, #e74c3c);
	}

	.lane-overlay {
		position: absolute;
		inset: 0;
		touch-action: none;
		cursor: crosshair;
	}

	.region {
		position: absolute;
		top: 6px;
		bottom: 6px;
		border-radius: 3px;
		pointer-events: none;
	}

	.region-silence {
		background: rgba(231, 76, 60, 0.35);
		border: 1px solid rgba(231, 76, 60, 0.8);
	}

	.region-silence.selected {
		background: rgba(231, 76, 60, 0.55);
		box-shadow: 0 0 0 2px var(--text-primary) inset;
	}

	.region-silence.dragging {
		opacity: 0.6;
	}

	.lane-error {
		position: absolute;
		right: 0.5rem;
		top: 0.25rem;
		font-size: 0.7rem;
		color: var(--danger, #e74c3c);
		background: var(--bg-primary);
		padding: 0.1rem 0.3rem;
		border-radius: 3px;
	}

	.lane-loading {
		position: absolute;
		left: 0.5rem;
		top: 0.25rem;
		font-size: 0.7rem;
		color: var(--text-muted);
		background: var(--bg-primary);
		padding: 0.1rem 0.3rem;
		border-radius: 3px;
	}

	.playhead {
		position: absolute;
		top: 0;
		bottom: 0;
		width: 2px;
		background: var(--accent-light, var(--accent));
		pointer-events: none;
		z-index: 3;
	}

	.selection-bar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 0.5rem 1rem;
		border-top: 1px solid var(--bg-hover);
		background: var(--bg-secondary);
		font-size: 0.8rem;
		color: var(--text-secondary);
	}

	.muted {
		color: var(--text-muted);
	}

	@media (max-width: 900px) {
		.editor {
			grid-template-columns: 10rem 1fr;
		}

		.playhead {
			left: calc(10rem + (100% - 10rem) * var(--playhead, 0));
		}

		.actions {
			margin-left: 0;
		}
	}
</style>
