// HolyArrsDev: the kept bell's line break in the title page hero (moved out of TitlePage.svelte for its 800-line cap). It only opens a new line when the buttons before it fit on one; if they have already wrapped, the bell joins their last line rather than starting a third.
export function lineBreak(el: HTMLElement) {
	const row = el.parentElement;
	if (!row || typeof ResizeObserver === 'undefined') return;
	const check = () => {
		const first = row.firstElementChild;
		let prev = el.previousElementSibling;
		while (prev && !prev.getBoundingClientRect().height) prev = prev.previousElementSibling;
		el.classList.toggle('off', !!first && !!prev && prev.getBoundingClientRect().top >= first.getBoundingClientRect().bottom);
	};
	const ro = new ResizeObserver(check);
	ro.observe(row);
	check();
	return { destroy: () => ro.disconnect() };
}
