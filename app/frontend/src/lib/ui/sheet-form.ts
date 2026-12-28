import { onDestroy } from 'svelte';

/** Svelte action for a form in a Sheet: the sheet opens with the form's first box focused instead of its close button. */
export function firstField(node: HTMLElement) {
	const first = node.querySelector<HTMLElement>('input:not([type=hidden]):not([disabled]), select:not([disabled]), textarea:not([disabled])');
	if (first) first.autofocus = true;
}

/** For a button that changes a form's values: tells the form (and a Sheet with keepTyped) as typing in a box would. */
export function changed(el: EventTarget | null | undefined) {
	el?.dispatchEvent(new Event('input', { bubbles: true }));
}

/**
 * Keeps a slow save to the form it was pressed in: its answer may come after Cancel, after another form was opened or
 * after the page was left. Call while the page is set up.
 */
export function formOpenings(isOpen: () => boolean) {
	let opening = 0;
	let left = false;
	onDestroy(() => (left = true));
	return {
		/** Call each time the form is opened. */
		opened: () => void opening++,
		/** Call when Save is pressed, before the first wait. */
		sent() {
			const mine = opening;
			return {
				/** No form was opened since: the fields and the busy state are still this save's. */
				latest: () => mine === opening,
				/** The form Save was pressed in is still on screen. */
				shown: () => mine === opening && !left && isOpen()
			};
		}
	};
}
