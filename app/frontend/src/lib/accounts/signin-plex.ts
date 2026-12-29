// Plex sign-in: opens Plex in a window and polls until the person approves.
import { ApiError } from '../core/api.ts';
import { session, type SignInResult } from '../core/session.svelte.ts';
import { closePlexWindow, openPlexWindow, sendToPlex } from './plex-window.ts';

export interface PlexHooks {
	setup: boolean;
	waiting: (on: boolean) => void;
	done: (r: SignInResult) => void;
	failed: (err: unknown) => void;
	timedOut: () => void;
}

const TIMEOUT_MS = 9 * 60 * 1000;

/** Starts a Plex sign-in. The returned stop() ends the polling. */
export function plexSignIn(h: PlexHooks): { stop: () => void } {
	let timer: ReturnType<typeof setInterval> | undefined;
	let win: Window | null = null;
	let stopped = false;
	const stop = () => {
		stopped = true;
		clearInterval(timer);
		timer = undefined;
		closePlexWindow(win);
	};
	void run();
	return { stop };

	async function run() {
		const setup = h.setup;
		// Open the window while the click still counts, then point it at Plex.
		win = openPlexWindow('plex-sign-in');
		try {
			const p = await (setup ? session.setupPlexStart() : session.plexStart());
			if (stopped) {
				closePlexWindow(win);
				return;
			}
			sendToPlex(win, p.auth_url);
			h.waiting(true);
			const started = Date.now();
			clearInterval(timer);
			timer = setInterval(async () => {
				if (stopped) {
					clearInterval(timer);
					timer = undefined;
					return;
				}
				if (Date.now() - started > TIMEOUT_MS) {
					stop();
					h.waiting(false);
					h.timedOut();
					return;
				}
				try {
					const r = await (setup ? session.setupPlexFinish(p.id) : session.plexFinish(p.id));
					if (stopped) return;
					if (r === 'waiting') return;
					stopped = true;
					clearInterval(timer);
					timer = undefined;
					h.waiting(false);
					closePlexWindow(win);
					h.done(r);
				} catch (err) {
					if (stopped) return;
					stopped = true;
					clearInterval(timer);
					timer = undefined;
					h.waiting(false);
					closePlexWindow(win);
					if (setup && err instanceof ApiError && err.status === 409) void session.load();
					h.failed(err);
				}
			}, 2000);
		} catch (err) {
			if (stopped) {
				closePlexWindow(win);
				return;
			}
			stopped = true;
			closePlexWindow(win);
			if (setup && err instanceof ApiError && err.status === 409) void session.load();
			h.failed(err);
		}
	}
}
