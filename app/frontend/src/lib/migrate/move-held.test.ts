import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import MoveStep from './MoveStep.svelte';
import { HELD_NOTE } from './move.ts';

const show = (note: string, lost = false) => render(MoveStep, { props: { dry: null, running: true, progress: 0.4, note, lost, onshow: () => {} } }).body;

describe('an import held by hands-off mode', () => {
	it('says it waits and links to where the mode is turned off', () => {
		const html = show(HELD_NOTE);
		expect(html).toContain('Hands-off mode is on, so this import waits.');
		expect(html).toContain('/settings/library-folders');
		expect(html).toContain('Waiting');
		expect(html).not.toContain('Importing');
		expect(html).not.toContain('The import keeps going.');
		expect(html).not.toContain(HELD_NOTE);
	});

	it.each(['120 of 1550 imported', ''])('says nothing of it while the import runs (%s)', (note) => {
		const html = show(note);
		expect(html).toContain('Importing');
		expect(html).toContain('The import keeps going.');
		expect(html).not.toContain('Hands-off mode');
	});

	it('shows only the lost connection while HolyArrs cannot be reached', () => {
		expect(show(HELD_NOTE, true)).not.toContain('Hands-off mode');
	});
});
