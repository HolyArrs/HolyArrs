// The quality part of a playback headline: the file's resolution and, unless the
// video is known to be copied, the height it is sent at.

export type PlayQuality = { source_resolution?: string; output_height?: number; video_decision?: string };

/** Whether the video is sent as it is in the file. */
function videoCopied(d: PlayQuality | undefined): boolean {
	return ['copy', 'directplay', 'directstream'].includes(d?.video_decision?.toLowerCase() ?? '');
}

/** The sent height to show: none when the video is copied and the file's resolution is known. */
export function sentHeight(d: PlayQuality | undefined): string {
	if (!d?.output_height || (videoCopied(d) && d.source_resolution)) return '';
	return d.output_height + 'p';
}

/** "1080P → 720p" unless the video is known to be copied; then just "1080P". */
export function qualityLine(d: PlayQuality | undefined): string {
	return [d?.source_resolution?.toUpperCase() ?? '', sentHeight(d)].filter(Boolean).join(' → ');
}
