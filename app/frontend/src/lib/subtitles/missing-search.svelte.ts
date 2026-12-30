// Shared tracker for active Missing Subtitles searches so progress stays visible
// when navigating away from the Missing Subtitles page and returning.
import { api } from '../core/api.ts';
import { live } from '../core/live.svelte.ts';
import { jobsDone } from './api.ts';

const STORAGE_KEY = 'holyarrs.missingSubs.search';
const ACTIVE_LIMIT = 1000;

interface SavedSearch {
	jobIds: number[];
	jobStates: Record<number, string>;
}

function readStorage(): SavedSearch | null {
	try {
		if (typeof sessionStorage === 'undefined') return null;
		const raw = sessionStorage.getItem(STORAGE_KEY);
		if (!raw) return null;
		const parsed = JSON.parse(raw) as Partial<SavedSearch>;
		if (!Array.isArray(parsed.jobIds)) return null;
		const jobIds = parsed.jobIds.filter((id): id is number => typeof id === 'number' && Number.isInteger(id) && id > 0);
		if (!jobIds.length) return null;
		const jobStates: Record<number, string> = {};
		if (parsed.jobStates && typeof parsed.jobStates === 'object') {
			for (const [k, v] of Object.entries(parsed.jobStates)) {
				const id = Number(k);
				if (Number.isInteger(id) && typeof v === 'string') jobStates[id] = v;
			}
		}
		return { jobIds, jobStates };
	} catch {
		return null;
	}
}

function writeStorage(jobIds: number[], jobStates: Record<number, string>) {
	try {
		if (typeof sessionStorage === 'undefined') return;
		if (!jobIds.length || jobsDone(jobIds, jobStates) >= jobIds.length) {
			sessionStorage.removeItem(STORAGE_KEY);
			return;
		}
		sessionStorage.setItem(STORAGE_KEY, JSON.stringify({ jobIds, jobStates }));
	} catch {
		// Storage may be unavailable or full; in-memory tracking still works.
	}
}

export class MissingSubtitleSearch {
	jobIds = $state<number[]>([]);
	jobStates = $state<Record<number, string>>({});
	pending = $state(false);
	private hydrated = false;
	private offJob: (() => void) | null = null;
	private syncing = false;

	get done(): number {
		return jobsDone(this.jobIds, this.jobStates);
	}

	get running(): boolean {
		return this.jobIds.length > 0 && this.done < this.jobIds.length;
	}

	get busy(): boolean {
		return this.pending || this.running;
	}

	hydrate() {
		if (this.hydrated) return;
		this.hydrated = true;
		const saved = readStorage();
		if (!saved) return;
		this.jobIds = saved.jobIds;
		this.jobStates = saved.jobStates;
		this.ensureListener();
	}

	track(ids: number[], replace = false) {
		this.hydrated = true;
		const clean = [...new Set(ids.filter((id) => Number.isInteger(id) && id > 0))];
		if (replace) {
			this.jobIds = clean;
			this.jobStates = {};
		} else {
			const next = [...this.jobIds];
			for (const id of clean) if (!next.includes(id)) next.push(id);
			this.jobIds = next;
		}
		writeStorage(this.jobIds, this.jobStates);
		this.ensureListener();
	}

	reconcileActive(activeIds: number[]) {
		this.hydrate();
		const activeSet = new Set(activeIds.filter((id) => Number.isInteger(id) && id > 0));
		if (this.jobIds.length > 0) {
			const next: Record<number, string> = { ...this.jobStates };
			for (const id of this.jobIds) {
				if (activeSet.has(id)) {
					if (next[id] !== 'running') next[id] = 'queued';
				} else if (activeIds.length < ACTIVE_LIMIT) {
					if (!['done', 'failed', 'cancelled'].includes(next[id] ?? '')) next[id] = 'done';
				}
			}
			this.jobStates = next;
			writeStorage(this.jobIds, this.jobStates);
			this.ensureListener();
			return;
		}
		if (activeSet.size > 0) {
			this.track([...activeSet], true);
		}
	}

	resetForTest() {
		this.stopListener();
		this.jobIds = [];
		this.jobStates = {};
		this.pending = false;
		this.hydrated = false;
		this.syncing = false;
		writeStorage([], {});
	}

	async sync() {
		this.hydrate();
		if (this.syncing) return;
		this.syncing = true;
		try {
			const r = await api.get<{ active_job_ids?: number[] }>('/subtitles/missing?active_only=1');
			this.reconcileActive(r.active_job_ids ?? []);
		} catch {
			// The next tick retries.
		} finally {
			this.syncing = false;
		}
	}

	private ensureListener() {
		if (!this.running) {
			this.stopListener();
			return;
		}
		if (this.offJob) return;
		this.offJob = live.on('job', (d) => {
			const j = d as { id?: number; state?: string };
			if (!j?.id || !j.state || !this.jobIds.includes(j.id)) return;
			this.jobStates = { ...this.jobStates, [j.id]: j.state };
			writeStorage(this.jobIds, this.jobStates);
			if (!this.running) this.stopListener();
		});
	}

	private stopListener() {
		if (this.offJob) {
			this.offJob();
			this.offJob = null;
		}
	}
}

export const missingSubSearch = new MissingSubtitleSearch();
