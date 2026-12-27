// Which Version may be removed, and which one becomes main.

// Main can go when its files are gone and another Version can take its place,
// or when it has no file and another Version holds one.
export function canRemoveCopy(main: boolean, missing: boolean, has: boolean, others: boolean, filledElsewhere: boolean): boolean {
	return !main || (others && missing) || (!has && !missing && filledElsewhere);
}

// The server hands Main to the oldest Version holding a file, else the oldest.
export function nextMain<V extends { id: number }>(versions: V[], removed: number, filled: (v: V) => boolean): V | undefined {
	const rest = versions.filter((o) => o.id !== removed).sort((a, b) => a.id - b.id);
	return rest.find(filled) ?? rest[0];
}
