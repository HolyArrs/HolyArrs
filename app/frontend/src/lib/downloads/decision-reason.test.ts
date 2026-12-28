import { describe, expect, it } from 'vitest';
import { inReview, reviewReason } from './decision-reason.ts';
import { problem } from './problem.ts';
import type { Decision, DownloadRow } from '../core/types.ts';

const decision = (o: Partial<Decision> = {}) => ({ slot_id: 1, title_id: 2, title: 'Iron Lullaby', kind: 'movie', version: 'Main', versions: 1, why: 'ran_out', reason: '', has_copy: false, since: '', ...o }) as Decision;
const row = (o: Partial<DownloadRow> = {}) => ({ id: 7, phase: 'failed', state: 'failed', label: 'Failed', text: '', progress: 0, active: false, name: 'Iron.Lullaby', ...o }) as DownloadRow;

describe('the reason a Review row shows', () => {
	it('is the reason itself, never an import that did not happen', () => {
		const reason = 'The download failed and no other Release passed the Pick rules (3 found, 3 refused).';
		const r = inReview(row(), [decision({ reason })]);
		expect(r.phase).toBe('needs_a_decision');
		expect(problem(r)).toEqual({ text: 'import blocked', tone: 'fail', said: reason });
	});
	it('falls back on what kind of stop it is when no reason was saved', () => {
		expect(reviewReason([decision()])).toContain('ran out of Releases');
		expect(reviewReason([decision({ why: 'taken' })])).toContain('Another app took the files');
	});
	it('is said once for a pack whose episodes share it', () => {
		const reason = 'The archive files look damaged or incomplete, so they could not be unpacked.';
		expect(reviewReason([decision({ why: 'conflict', reason }), decision({ slot_id: 2, why: 'conflict', reason })])).toBe(reason);
	});
	it('stays Import blocked for a pack whose files stopped on different reasons', () => {
		const pack = [1, 2].map((n) => decision({ slot_id: n, kind: 'show', why: 'conflict', reason: `The file for S01E0${n} could not be placed: no room.` }));
		expect(reviewReason(pack)).toBe('');
		expect(problem(inReview(row(), pack))?.said).toBeFalsy();
	});
	it('names a reason for a pack that has no stuck import', () => {
		const reason = 'Searched again and no Release passed the Pick rules (0 found, 0 refused).';
		expect(reviewReason([decision({ reason }), decision({ slot_id: 2, why: 'not_sent', reason: 'Not sent: no tags.' })])).toBe(reason);
	});
	it('reaches a row the server already placed in Review', () => {
		expect(inReview(row({ phase: 'needs_a_decision' }), [decision()]).reviewWhy).toContain('ran out of Releases');
	});
	it('leaves a row alone with no decision or while it is moving', () => {
		const still = row();
		expect(inReview(still, undefined)).toBe(still);
		const moving = row({ phase: 'downloading', active: true });
		expect(inReview(moving, [decision()])).toBe(moving);
	});
});
