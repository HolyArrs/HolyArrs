import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import StreamDetails from './StreamDetails.svelte';
import { qualityLine, sentHeight } from './playback-quality.ts';

describe('qualityLine', () => {
	it('shows the height a re-encoded video is sent at', () => {
		expect(qualityLine({ source_resolution: '1080p', output_height: 720, video_decision: 'transcode' })).toBe('1080P → 720p');
	});
	it('leaves out the height when the video is copied', () => {
		expect(qualityLine({ source_resolution: '1080p', output_height: 1080, video_decision: 'copy' })).toBe('1080P');
		expect(qualityLine({ source_resolution: '4k', output_height: 2160, video_decision: 'Copy' })).toBe('4K');
		expect(qualityLine({ source_resolution: '1080p', output_height: 1080, video_decision: 'directplay' })).toBe('1080P');
		expect(qualityLine({ source_resolution: '1080p', output_height: 1080, video_decision: 'directstream' })).toBe('1080P');
	});
	it('keeps the height when no decision is known', () => {
		expect(qualityLine({ source_resolution: '1080p', output_height: 720 })).toBe('1080P → 720p');
	});
	it('keeps the sent height when it is all that is known', () => {
		expect(qualityLine({ output_height: 1080, video_decision: 'copy' })).toBe('1080p');
	});
	it('gives Details the same sent height', () => {
		expect(sentHeight({ source_resolution: '4k', output_height: 2160, video_decision: 'copy' })).toBe('');
		expect(sentHeight({ source_resolution: '4k', output_height: 1080, video_decision: 'transcode' })).toBe('1080p');
	});
	it('is empty with nothing known', () => {
		expect(qualityLine(undefined)).toBe('');
	});
});

describe('StreamDetails', () => {
	it('shows only the file resolution for a copied video', () => {
		const { body } = render(StreamDetails, { props: { details: { source_resolution: '4k', output_height: 2160, video_decision: 'copy', buffer_ms: 0, buffer_events: 0 } } });
		expect(body).toContain('4K');
		expect(body).not.toContain('2160p');
	});
	it('shows the sent height for a re-encoded video', () => {
		const { body } = render(StreamDetails, { props: { details: { source_resolution: '4k', output_height: 1080, video_decision: 'transcode', buffer_ms: 0, buffer_events: 0 } } });
		expect(body).toContain('4K → 1080p');
	});
});
