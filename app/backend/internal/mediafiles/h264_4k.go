package mediafiles

import "github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"

// h264FourK is the h264_4k trait. Real 4K is HEVC, VP9 or AV1; H.264 at
// 2160p is almost always a 1080p source scaled up (anime web releases at
// about 1.3 GB an episode), with the odd real encode of a UHD disc among
// them, so Pick rules mark it down rather than refuse it.
func h264FourK(p releasename.Result) (bool, string) {
	return p.Resolution.Value >= 2160 && p.Codec.Value == "h264" && p.Codec.Conf == releasename.Sure,
		"is 4K coded as H.264 (likely a 1080p source scaled up)"
}
