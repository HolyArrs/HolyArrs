import { afterNavigate } from '$app/navigation';

// Register while the page is created, then wait for its asynchronously loaded
// Library controls to mount. History navigation keeps its restored position.
export function createLibraryLanding() {
	let restoring = false;
	afterNavigate(({ type }) => { restoring = type === 'popstate'; });
	return (node: HTMLElement) => {
		if (location.hash !== '#h-library') return;
		const frame = requestAnimationFrame(() => {
			if (!restoring) node.scrollIntoView({ block: 'start', behavior: 'instant' });
		});
		return { destroy: () => cancelAnimationFrame(frame) };
	};
}
