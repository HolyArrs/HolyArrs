import { afterEach, describe, expect, it, vi } from 'vitest';
import { LiveJobs } from './live-jobs.svelte.ts';
import { lang } from '#lib/core/i18n/i18n.svelte.ts';

const start = { value: lang.value, words: lang.words };
afterEach(() => {
	lang.value = start.value;
	lang.words = start.words;
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

// Every word file of one language, merged.
const de = Object.assign({}, ...Object.values(import.meta.glob<{ default: Record<string, string> }>('../core/i18n/test-words/de/*.json', { eager: true })).map((f) => f.default));

describe('job names', () => {
	it('names the import from other apps, with or without a running job', () => {
		const lj = new LiveJobs();
		expect(lj.nameOf('migrate_move')).toBe('Import from Old Apps');
		expect(lj.nameOf('migrate_undo')).toBe('Undo import');
		expect(lj.nameOf('something_new')).toBe('something new');
	});

	it('shows the names the server sends in the picked language', () => {
		const lj = new LiveJobs();
		lj.active = [{ id: 1, kind: 'feed_check', label: 'Feed check', state: 'running', progress: 0, queued_at: '', by_person: false }];
		lj.learn([]);
		lang.value = 'de';
		lang.words = { ...lang.words, ...de };
		expect(lj.nameOf('feed_check')).toBe(de['server.health.feed-check']);
		expect(lj.nameOf('migrate_move')).toBe(de['core.settings.move.label']);
		expect(lj.nameOf('feed_check')).not.toBe('Feed check');
	});

	it('skips interval ticks while document is hidden and updates when visible', () => {
		vi.useFakeTimers();
		let hidden = true;
		const listeners = new Map<string, () => void>();
		vi.stubGlobal('document', {
			get hidden() { return hidden; },
			addEventListener: (k: string, fn: () => void) => listeners.set(k, fn),
			removeEventListener: (k: string) => listeners.delete(k)
		});
		const lj = new LiveJobs();
		const loadSpy = vi.spyOn(lj, 'load').mockResolvedValue();
		const initial = lj.tick;
		lj.start();
		vi.advanceTimersByTime(3000);
		expect(lj.tick).toBe(initial);
		hidden = false;
		listeners.get('visibilitychange')?.();
		expect(lj.tick).toBeGreaterThanOrEqual(initial);
		lj.stop();
		expect(listeners.size).toBe(0);
		loadSpy.mockRestore();
	});
});
