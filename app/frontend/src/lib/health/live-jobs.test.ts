import { describe, expect, it } from 'vitest';
import { LiveJobs } from './live-jobs.svelte.ts';

describe('job names', () => {
	it('names the import from other apps, with or without a running job', () => {
		const lj = new LiveJobs();
		expect(lj.nameOf('migrate_move')).toBe('Import from other apps');
		expect(lj.nameOf('migrate_undo')).toBe('Undo import');
		expect(lj.nameOf('something_new')).toBe('something new');
	});
});
