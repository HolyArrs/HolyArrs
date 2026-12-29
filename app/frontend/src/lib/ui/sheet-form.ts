/** Svelte action for a form in a Sheet: the sheet opens with the form's first box focused instead of its close button. */
export function firstField(node: HTMLElement) {
	const first = node.querySelector<HTMLElement>('input:not([type=hidden]):not([disabled]), select:not([disabled]), textarea:not([disabled])');
	if (first) first.autofocus = true;
}

/** For a button that changes a form's values: tells the form (and a Sheet with keepTyped) as typing in a box would. */
export function changed(el: EventTarget | null | undefined) {
	el?.dispatchEvent(new Event('input', { bubbles: true }));
}
