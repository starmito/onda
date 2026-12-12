import { API_BASE } from '../api';
import type { EditProject, TrackSource } from './model';

export interface EditSourceStem {
	stem: string;
	duration: number;
	url: string;
}

export interface EditSourceSubgroup {
	name: string;
	stems: EditSourceStem[];
}

export interface EditSourceSong {
	song: string;
	subgroups: EditSourceSubgroup[];
}

export interface EditSourcesResponse {
	songs: EditSourceSong[];
}

export interface EditProjectSummary {
	id: string;
	name: string;
	updatedAt: string;
}

async function editFetch<T>(input: string, init?: RequestInit): Promise<T> {
	const res = await fetch(input, init);
	if (!res.ok) {
		let message = `Error ${res.status}`;
		try {
			const body = (await res.json()) as { error?: string };
			if (body?.error) message = body.error;
		} catch {
			// Keep the generic status message.
		}
		throw new Error(message);
	}
	return (await res.json()) as T;
}

export async function listEditSources(): Promise<EditSourcesResponse> {
	return editFetch<EditSourcesResponse>(`${API_BASE}/api/edit-audio/sources`);
}

export async function listEditProjects(): Promise<EditProjectSummary[]> {
	return editFetch<EditProjectSummary[]>(`${API_BASE}/api/edit-audio/projects`);
}

export async function getEditProject(id: string): Promise<EditProject> {
	return editFetch<EditProject>(`${API_BASE}/api/edit-audio/projects/${encodeURIComponent(id)}`);
}

export async function createEditProject(project: EditProject): Promise<EditProject> {
	return editFetch<EditProject>(`${API_BASE}/api/edit-audio/projects`, {
		method: 'POST',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(project),
	});
}

export async function updateEditProject(id: string, project: EditProject): Promise<EditProject> {
	return editFetch<EditProject>(`${API_BASE}/api/edit-audio/projects/${encodeURIComponent(id)}`, {
		method: 'PUT',
		headers: { 'Content-Type': 'application/json' },
		body: JSON.stringify(project),
	});
}

/**
 * Resolves the servable URL for a track source using the sources catalog. It
 * returns null when the stem is no longer available on disk.
 */
export function resolveTrackUrl(source: TrackSource, sources: EditSourcesResponse | null): string | null {
	if (!sources) return null;
	const song = sources.songs.find((entry) => entry.song === source.song);
	if (!song) return null;
	const subgroupName = source.subgroup ?? 'Original';
	const subgroup = song.subgroups.find((entry) => entry.name === subgroupName);
	if (!subgroup) return null;
	const stem = subgroup.stems.find((entry) => entry.stem === source.stem);
	return stem?.url ?? null;
}
