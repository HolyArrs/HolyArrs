import { createRawSnippet } from 'svelte';
import { render } from 'svelte/server';
import { describe, expect, it } from 'vitest';
import SettingsCard from './SettingsCard.svelte';

const advanced = createRawSnippet(() => ({ render: () => '<i>inside</i>' }));
const summary = (advancedName?: string) =>
	render(SettingsCard, { props: { title: 'Card', advanced, advancedName } }).body.match(/<summary[^>]*>.*?<span[^>]*>(.*?)<\/span><\/summary>/s)?.[1];

describe('SettingsCard Advanced', () => {
	it('says what is inside when it has a name', () => {
		expect(summary('search timing')).toBe('Advanced: search timing');
	});
	it('stays plain without one', () => {
		expect(summary()).toBe('Advanced');
	});
});
