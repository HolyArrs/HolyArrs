import { walkPort } from '../fakes/index.mjs';

/** What setups/books-walk-server.mjs runs: the switches, a program it built (or a program's full path), a config folder, more variables and arguments. */
export interface WalkStart {
	flags?: string;
	program?: string;
	config?: string;
	env?: Record<string, string>;
	args?: string[];
	/** Answer as soon as a page is up, for a start that ends in a refusal. */
	wait?: 'ready' | 'alive';
}

export interface WalkState {
	running: boolean;
	pid: number;
	flags: string;
	program: string;
	config: string;
	/** How each earlier run ended, oldest first. */
	ended: { program: string; code: number | null; signal: string | null }[];
}

async function control<T>(name: string, data: object = {}): Promise<T> {
	const r = await fetch(`http://127.0.0.1:${walkPort}/${name}`, { method: 'POST', body: JSON.stringify(data) });
	const out = (await r.json()) as T & { error?: string };
	if (!r.ok) throw new Error(`walk server, ${name}: ${out.error}`);
	return out;
}

/** The program under the walk: each call answers once it is done. */
export const walk = {
	state: () => control<WalkState>('state'),
	/** Asks the program to stop, as a container does. */
	stop: () => control<WalkState>('stop'),
	/** Ends the program at once, with no time to tidy up. */
	kill: () => control<WalkState>('kill'),
	/** Starts it; what is left out stays as it was. */
	start: (o: WalkStart = {}) => control<WalkState>('start', o),
	/** Stops it and starts it with these changes. */
	restart: async (o: WalkStart = {}) => {
		await control('stop');
		return control<WalkState>('start', o);
	},
	/** Builds a program, from this repo or from the source folder of another version. */
	build: (o: { name: string; from?: string; version?: string }) => control<{ name: string; version: string }>('build', o)
};
