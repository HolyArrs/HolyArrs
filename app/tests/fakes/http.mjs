// Small helpers every fake server uses.

/** @param {import('node:http').IncomingMessage} req @returns {Promise<string>} */
export function body(req) {
	return new Promise((resolve) => {
		let b = '';
		req.on('data', (/** @type {Buffer} */ c) => (b += c));
		req.on('end', () => resolve(b));
	});
}

/** @param {import('node:http').ServerResponse} res @param {number} code @param {unknown} obj */
export function send(res, code, obj, type = 'application/json') {
	res.writeHead(code, { 'Content-Type': type });
	res.end(typeof obj === 'string' ? obj : JSON.stringify(obj));
}

export const squash = (/** @type {string} */ s) => s.toLowerCase().replace(/[^a-z0-9]+/g, '');

/**
 * A posted form with its uploads: the fields as text and the files byte for byte.
 * @param {import('node:http').IncomingMessage} req
 * @returns {Promise<{ fields: URLSearchParams, files: { name: string, data: Buffer }[] }>}
 */
export async function upload(req) {
	/** @type {Buffer[]} */
	const chunks = [];
	for await (const c of req) chunks.push(c);
	const all = Buffer.concat(chunks);
	const boundary = /multipart\/form-data;.*boundary="?([^";]+)/.exec(req.headers['content-type'] ?? '')?.[1];
	if (!boundary) return { fields: new URLSearchParams(String(all)), files: [] };
	const fields = new URLSearchParams();
	const files = [];
	const edge = Buffer.from(`--${boundary}`);
	for (let at = all.indexOf(edge); ; ) {
		const from = at + edge.length + 2;
		at = all.indexOf(edge, from);
		if (at < 0) return { fields, files };
		const body = all.indexOf('\r\n\r\n', from);
		const head = String(all.subarray(from, body));
		const data = all.subarray(body + 4, at - 2);
		const name = /filename="([^"]*)"/.exec(head)?.[1];
		if (name === undefined) fields.append(/name="([^"]*)"/.exec(head)?.[1] ?? '', String(data));
		else files.push({ name, data });
	}
}
