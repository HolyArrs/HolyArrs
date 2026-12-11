// Sharing a theme: a .json file, or a share code short enough for a chat message ("ha-theme:" + the file
// squeezed with deflate-raw, in URL-safe base64). Import takes any of these, plus pasted JSON, and runs the
// same check as every other theme, so a shared theme can never bring more than colours and a few choices.

import { checkTheme, SCHEMA, type Checked, type ThemeFile } from './theme-file.ts';

export const SHARE_PREFIX = 'ha-theme:';

/** Makes the share code for a theme. */
export async function toShareCode(t: ThemeFile): Promise<string> {
	const bytes = new TextEncoder().encode(JSON.stringify(t));
	const packed = await squeeze(bytes, new CompressionStream('deflate-raw'));
	return SHARE_PREFIX + base64url(packed);
}

/** Reads what a person pasted or picked: a share code, theme JSON, or a file's text. */
export async function readShared(input: string): Promise<Checked> {
	const text = input.trim();
	if (!text.toLowerCase().startsWith(SHARE_PREFIX)) return checkTheme(text);
	const body = text.slice(SHARE_PREFIX.length).replace(/\s+/g, '');
	// A code can never unpack to more than a theme file may be, so a crafted one cannot fill the memory.
	if (!/^[A-Za-z0-9_-]+$/.test(body) || body.length > SCHEMA.maxBytes * 2) return { ok: false, error: 'not a theme file' };
	let bytes: Uint8Array;
	try {
		bytes = await squeeze(unbase64url(body), new DecompressionStream('deflate-raw'), SCHEMA.maxBytes);
	} catch (e) {
		return { ok: false, error: e instanceof RangeError ? 'too big' : 'not a theme file' };
	}
	return checkTheme(new TextDecoder().decode(bytes));
}

/** The theme as a pretty .json file, ready to download. */
export function themeFileText(t: ThemeFile): string {
	return JSON.stringify(t, null, '\t') + '\n';
}

/** A safe file name for a theme: its id plus .json. */
export function themeFileName(t: ThemeFile): string {
	return `${t.id || 'theme'}.holyarrs-theme.json`;
}

/** Starts the download of a theme file in the browser. */
export function downloadTheme(t: ThemeFile) {
	const url = URL.createObjectURL(new Blob([themeFileText(t)], { type: 'application/json' }));
	const a = Object.assign(document.createElement('a'), { href: url, download: themeFileName(t) });
	document.body.append(a);
	a.click();
	a.remove();
	setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function squeeze(bytes: Uint8Array, stream: CompressionStream | DecompressionStream, max = Infinity): Promise<Uint8Array> {
	const writer = stream.writable.getWriter();
	void writer.write(bytes as Uint8Array<ArrayBuffer>).then(() => writer.close()).catch(() => {});
	const reader = stream.readable.getReader();
	const parts: Uint8Array[] = [];
	let size = 0;
	for (;;) {
		const { done, value } = await reader.read();
		if (done) break;
		size += value.length;
		if (size > max) {
			void reader.cancel();
			throw new RangeError('too big');
		}
		parts.push(value);
	}
	const out = new Uint8Array(size);
	let at = 0;
	for (const p of parts) {
		out.set(p, at);
		at += p.length;
	}
	return out;
}

function base64url(bytes: Uint8Array): string {
	let s = '';
	for (const b of bytes) s += String.fromCharCode(b);
	return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

function unbase64url(s: string): Uint8Array {
	const bin = atob(s.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (s.length % 4)) % 4));
	return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}
