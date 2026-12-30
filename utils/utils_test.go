package utils

import "testing"

func TestRegexpMatchShareURL(t *testing.T) {
	for _, raw := range []string{
		"https://www.tiktok.com/@test.name_01/video/1234567890123456789?lang=en",
		"https://www.tiktok.com/@name/photo/123",
		"https://www.xiaohongshu.com/explore/abc?xsec_token=a-b_C%3D&xsec_source=share",
		"http://xhslink.com/o/abc",
		"https://v.douyin.com/ABC/",
		"https://www.bilibili.com/video/BV1xx411c7mD/?p=2",
		"https://weibo.com/123/abc",
		"https://www.youtube.com/watch?v=abc-d_efghi&t=3",
		"https://x.com/user/status/123",
	} {
		got, err := RegexpMatchUrlFromString("分享 " + raw + "，复制打开")
		if err != nil || got != raw {
			t.Errorf("got %q, %v; want %q", got, err, raw)
		}
	}
}
