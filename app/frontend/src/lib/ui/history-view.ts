import { flushSync } from 'svelte';
import { snapshot } from '$app/navigation';
import { session } from '#lib/core/session.svelte.ts';

const views = new Map<string, unknown>();
let account: string | null = null;

function activeAccount(): string | null {
	const { state, id, role, via, perms, maxRating } = session.s;
	const next = state === 'signed_in' ? JSON.stringify([id, role, via, perms, maxRating]) : null;
	if (next !== account) {
		views.clear();
		account = next;
	}
	return account;
}

/** Keeps rendered list data in this tab's memory. Only the lookup key and view settings go into history. */
export function snapshotView<State, Data>(options: {
	id: string;
	capture: () => State;
	data: () => Data | undefined;
	restore: (state: State, data?: Data) => void;
	scroller?: () => HTMLElement | null;
}): void {
	snapshot({
		id: options.id,
		capture: () => {
			let key: string | undefined;
			if (activeAccount() !== null) {
				const data = options.data();
				if (data !== undefined) {
					key = crypto.getRandomValues(new Uint32Array(4)).join('.');
					views.set(key, data);
					if (views.size > 8) views.delete(views.keys().next().value!);
				}
			}
			const el = options.scroller?.();
			const position = el ? { left: el.scrollLeft, top: Math.max(0, el.scrollTop) } : undefined;
			return { state: options.capture(), key, position };
		},
		restore: (saved) => {
			if (!saved || !('state' in saved)) return;
			const data = (activeAccount() !== null && saved.key ? views.get(saved.key) : undefined) as Data | undefined;
			if (data === undefined || !saved.position) {
				options.restore(saved.state, data);
				return;
			}
			// Make the cached rows and their position visible in the same frame.
			flushSync(() => options.restore(saved.state, data));
			options.scroller?.()?.scrollTo({ ...saved.position, behavior: 'instant' });
		}
	});
}
