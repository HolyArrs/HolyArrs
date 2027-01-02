import { describe, expect, it } from 'vitest';
import { fileSteps, seasonFileIds, type RenameStep } from './organise.ts';

const step = (file_id: number, from: string) => ({ file_id, from }) as RenameStep;
const ep = (...files: (number | undefined)[]) => ({ slots: files.map((file_id) => ({ file_id })) });
const ids = (steps: RenameStep[]) => steps.map((s) => s.file_id);

describe("a season's Rename tab", () => {
	const plan = [step(1, 'Show/1x01.mkv'), step(2, 'Show/002.mkv'), step(3, 'Show/Show.2024-03-05.mkv'), step(4, 'Show/Show.S01E04.mkv'), step(5, 'Show/Show.S02E01.mkv')];

	it('lists files whose old names carry no SxxExx', () => {
		expect(ids(fileSteps(plan, seasonFileIds([ep(1), ep(2), ep(3)])))).toEqual([1, 2, 3]);
	});
	it('goes by the episode that holds the file, not the season in its old name', () => {
		// File 4 is named season 1 and was matched by hand to season 2.
		expect(ids(fileSteps(plan, seasonFileIds([ep(1)])))).toEqual([1]);
		expect(ids(fileSteps(plan, seasonFileIds([ep(4), ep(5)])))).toEqual([4, 5]);
	});
	it('leaves out episodes the chosen order leaves out', () => {
		expect(seasonFileIds([ep(1), { ...ep(2), outside_order: true }])).toEqual([1]);
	});
	it('takes a file covering two episodes once', () => {
		expect(seasonFileIds([ep(1), ep(1)])).toEqual([1]);
	});
	it("takes every Version's file", () => {
		expect(seasonFileIds([ep(1, 2), ep(undefined, 3)])).toEqual([1, 2, 3]);
	});
	it('lists nothing for a season without files, and everything with no season given', () => {
		expect(fileSteps(plan, seasonFileIds([ep(undefined), ep()]))).toEqual([]);
		expect(fileSteps(plan, seasonFileIds([]))).toEqual([]);
		expect(fileSteps(plan, undefined)).toEqual(plan);
	});
});
