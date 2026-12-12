/**
 * Queue state derived from disk.
 *
 * These are pure functions: they take the current filesystem results (groups
 * of stems) and the backend job list and compute the status that the UI must
 * show.  Keeping them testable and separate from Svelte reactivity makes the
 * "completed = stems exist on disk" rule explicit.
 */

import type { ResultsGroup, QueueJob, InputEntry } from './api';
import type { QueueFile } from './queueDefaults';
import { getDefaultChecked } from './queueDefaults';

const COPY_RE = /^(.*)\s\(copia(\d+)\)$/;
const PITCH_SUFFIX_RE = /_pitch[+-]?\d+$/;
const PITCH_SPACE_RE = /\s\(pitch\s*[+-]?\d+\)$/;

/** Normalises a song/file name for exact comparison (never prefix matching). */
export function normalizeSongName(name: string): string {
  return name.trim();
}

/**
 * True when two names refer to the same song.
 *
 * Compares the full normalised name, so `"ojos negros"` does not match
 * `"ojos negros remix"` even though one is a prefix of the other.
 */
export function sameSongName(a: string, b: string): boolean {
  return normalizeSongName(a) === normalizeSongName(b);
}

/** Returns the base song name for a result group, stripping copy/pitch suffixes. */
export function groupBaseName(name: string): string {
  const copyMatch = name.match(COPY_RE);
  if (copyMatch) return copyMatch[1].trim();
  if (PITCH_SUFFIX_RE.test(name)) return name.replace(PITCH_SUFFIX_RE, '').trim();
  if (PITCH_SPACE_RE.test(name)) return name.replace(PITCH_SPACE_RE, '').trim();
  return name.trim();
}

/** True when any non-empty result group belongs to the given song. */
export function isSongDoneOnDisk(song: string, groups: ResultsGroup[]): boolean {
  return groups.some((g) => g.files.length > 0 && groupBaseName(g.song) === song);
}

/**
 * Decides the checkbox state after a job status change.
 *
 * `blocked_no_gpu` is special: the VRAM overlay offers «Continuar de todos
 * modos», so unchecking the row behind the user's back leaves that button
 * without a selection. Any other status keeps the existing default rule.
 */
export function checkedAfterJobStatusChange(
  previousStatus: string,
  nextStatus: string,
  checked: boolean,
  userTouched: boolean | undefined,
): boolean {
  if (previousStatus === nextStatus) return checked;
  if (userTouched) return checked;
  if (nextStatus === 'blocked_no_gpu') return checked;
  return getDefaultChecked(nextStatus);
}

const ACTIVE_JOB_STATUSES: QueueJob['status'][] = ['processing', 'waiting', 'blocked_no_gpu'];

export interface QueueFileStatusUpdate {
  status: QueueFile['status'];
  checked: boolean;
  /** Progress to show in the row. Filled from active jobs or disk state. */
  progress: number;
}

/**
 * Derives the queue row status from disk and backend jobs.
 *
 * Active backend jobs take precedence: if a song has a job that is waiting,
 * processing or blocked, the row reflects that job and its real progress.
 * Only when there is no active job for that song can the disk state mark the
 * row as "done" (100 %).  If there is no active job and no stems on disk, the
 * row falls back to "waiting" so the user can reprocess it.
 */
export function deriveQueueFileStatus(
  qf: QueueFile,
  groups: ResultsGroup[],
  jobs: QueueJob[],
): QueueFileStatusUpdate {
  const song = songNameForQueueFile(qf);
  const job = jobs.find((j) => sameSongName(j.song, song));

  if (job && ACTIVE_JOB_STATUSES.includes(job.status)) {
    return {
      status: job.status,
      checked: getDefaultChecked(job.status),
      progress: job.progress ?? 0,
    };
  }

  // Un job terminado en error no debe parecer "waiting": si no dejó stems
  // válidos en disco, la fila muestra el error. Si los dejó, el disco manda
  // y la fila se marca done.
  if (job?.status === 'error' && !isSongDoneOnDisk(song, groups)) {
    return { status: 'error', checked: getDefaultChecked('error'), progress: 0 };
  }

  if (isSongDoneOnDisk(song, groups)) {
    return { status: 'done', checked: getDefaultChecked('done'), progress: 100 };
  }

  return { status: 'waiting', checked: getDefaultChecked('waiting'), progress: 0 };
}

/** Extracts the song name from a queue file (input path or file name). */
export function songNameForQueueFile(qf: QueueFile): string {
  const raw = qf.path?.split('/').pop() || qf.file.name;
  return raw.replace(/\.[^.]+$/, '');
}

/** Splits the checked rows into those that can run and those missing a path. */
export interface QueueSelection {
  /** Rows the user has checked, regardless of whether they have a path. */
  checked: QueueFile[];
  /** Checked rows that have a server path and can be launched. */
  withPath: QueueFile[];
  /** Checked rows that still lack a path (e.g. a lost upload response). */
  missingPath: QueueFile[];
}

/**
 * Classifies the current selection.
 *
 * A row can be `checked` but have no `path` when it was created in the browser
 * and the upload response was lost. Treating that as "nothing selected" lies to
 * the user, so callers get the three groups separately and can report honestly.
 */
export function classifyQueueSelection(queueFiles: QueueFile[]): QueueSelection {
  const checked = queueFiles.filter((qf) => qf.checked);
  const withPath = checked.filter((qf) => Boolean(qf.path));
  const missingPath = checked.filter((qf) => !qf.path);
  return { checked, withPath, missingPath };
}

function matchesInput(qf: QueueFile, input: InputEntry): boolean {
  if (qf.path && input.path && qf.path === input.path) return true;
  return sameSongName(qf.file.name, input.name);
}

/**
 * Fills in the `path` of checked rows that were left without one.
 *
 * When a browser row lost its upload response, the file may already be on disk
 * and listed by `/api/inputs`. Matching by exact name lets us recover the path
 * instead of asking the user to upload it again. Row identity (`id`, `checked`,
 * `userTouched`) is preserved.
 */
export function adoptMissingPaths(queueFiles: QueueFile[], inputs: InputEntry[]): QueueFile[] {
  if (inputs.length === 0) return queueFiles;

  let changed = false;
  const updated = queueFiles.map((qf) => {
    if (qf.path) return qf;
    const match = inputs.find((input) => input.path && sameSongName(qf.file.name, input.name));
    if (!match) return qf;
    changed = true;
    return { ...qf, path: match.path };
  });
  return changed ? updated : queueFiles;
}

/**
 * Merges `/api/inputs` into the queue without duplicating rows.
 *
 * Existing rows are updated in place (keeping `id`, `checked`, `userTouched`
 * and status) when an input matches by path or by exact name; only genuinely
 * new inputs become new rows.
 */
export function mergeQueueInputs(queueFiles: QueueFile[], inputs: InputEntry[]): QueueFile[] {
  if (inputs.length === 0) return queueFiles;

  let result = adoptMissingPaths(queueFiles, inputs);
  let changed = result !== queueFiles;

  for (const input of inputs) {
    if (!input.path) continue;
    const idx = result.findIndex((qf) => matchesInput(qf, input));
    if (idx !== -1) {
      // Keep the path the row already has. In the native app that path may be
      // the server-side upload (needed for inference) while the input listing
      // returns a local path; overwriting it would break separation. Missing
      // paths are already adopted above by `adoptMissingPaths`.
      continue;
    }

    const id =
      typeof crypto !== 'undefined' && crypto.randomUUID
        ? crypto.randomUUID()
        : `${Date.now()}-${Math.random()}-${input.name}`;
    result = [
      ...result,
      {
        file: new File([], input.name),
        id,
        status: 'waiting',
        checked: getDefaultChecked('waiting'),
        userTouched: false,
        path: input.path,
      },
    ];
    changed = true;
  }

  return changed ? result : queueFiles;
}

/** Returns the next available `(copiaNN)` name for a song, never overwriting an existing group. */
export function nextCopyGroupName(
  baseSong: string,
  groups: ResultsGroup[],
  reserved?: Set<string>,
): string {
  const names = new Set(groups.map((g) => g.song));
  if (reserved) {
    reserved.forEach((n) => names.add(n));
  }

  let maxCopy = 0;
  for (const name of names) {
    if (groupBaseName(name) !== baseSong) continue;
    if (name === baseSong) {
      maxCopy = Math.max(maxCopy, 0);
      continue;
    }
    const match = name.match(COPY_RE);
    if (match) {
      maxCopy = Math.max(maxCopy, parseInt(match[2], 10));
    }
  }

  const next = maxCopy + 1;
  const suffix = `(copia${String(next).padStart(2, '0')})`;
  return `${baseSong} ${suffix}`;
}

/**
 * Chooses the output group name for a separation run.
 *
 * If the base song group does not exist yet, it is used as-is.  If any group
 * for the song already exists, a fresh `(copiaNN)` name is returned so the
 * new run does not overwrite previous stems.
 */
export function resolveOutputGroupName(
  baseSong: string,
  groups: ResultsGroup[],
  reserved?: Set<string>,
): string {
  const names = new Set(groups.map((g) => g.song));
  if (reserved) {
    reserved.forEach((n) => names.add(n));
  }

  if (!names.has(baseSong) && groupBaseName(baseSong) === baseSong) {
    return baseSong;
  }

  return nextCopyGroupName(baseSong, groups, reserved);
}
