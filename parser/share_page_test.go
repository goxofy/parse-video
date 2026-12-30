package parser

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSharePageRedirects(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != DefaultUserAgent {
			t.Errorf("unexpected user agent: %q", r.UserAgent())
		}
		switch r.Host + r.URL.RequestURI() {
		case "www.rednote.com/discovery/item/456?xsec_token=demo%3D&xsec_source=pc_feed":
			http.Redirect(w, r, "http://www.xiaohongshu.com"+r.URL.RequestURI(), http.StatusFound)
		case "www.xiaohongshu.com/discovery/item/456?xsec_token=demo%3D&xsec_source=pc_feed":
			fmt.Fprint(w, redBookDualStreamHTML)
		case "xhslink.com/o/abc":
			http.Redirect(w, r, "http://www.xiaohongshu.com/discovery/item/123?xsec_token=demo&xsec_source=share", http.StatusFound)
		case "www.xiaohongshu.com/discovery/item/123?xsec_token=demo&xsec_source=share":
			fmt.Fprint(w, redBookMobileHTML)
		case "vm.tiktok.com/abc/":
			http.Redirect(w, r, "http://www.tiktok.com/@test.name/video/1234567890123456789", http.StatusFound)
		case "www.tiktok.com/@test.name/video/1234567890123456789":
			fmt.Fprint(w, tikTokMobilePage)
		case "vt.tiktok.com/bad/":
			http.Redirect(w, r, "http://www.xiaohongshu.com/", http.StatusFound)
		case "xhslink.cn/o/expired":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, redBookMobileHTML)
		default:
			t.Errorf("unexpected destination: %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer proxy.Close()
	t.Cleanup(resetProxy)
	if err := InitProxy(proxy.URL); err != nil {
		t.Fatal(err)
	}
	for input, title := range map[string]string{
		"http://www.rednote.com/discovery/item/456?xsec_token=demo%3D&xsec_source=pc_feed": "双流视频笔记",
		"分享 http://xhslink.com/o/abc 复制打开":                                                 "移动端笔记标题",
		"http://www.xiaohongshu.com/discovery/item/123?xsec_token=demo&xsec_source=share":  "移动端笔记标题",
		"http://vm.tiktok.com/abc/":                                                        "分享文案",
		"分享 http://www.tiktok.com/@test.name/video/1234567890123456789。":                   "分享文案",
	} {
		info, err := ParseVideoShareUrlByRegexp(input)
		if err != nil || info.Title != title {
			t.Errorf("parse %q: %+v, %v", input, info, err)
		}
	}
	if _, err := ParseVideoShareUrl("http://vt.tiktok.com/bad/"); !errors.Is(err, errUntrustedTarget) {
		t.Errorf("cross-platform redirect: %v", err)
	}
	if _, err := ParseVideoShareUrl("http://xhslink.cn/o/expired"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("unexpected status error: %v", err)
	}
}

func TestSharePageHosts(t *testing.T) {
	for raw, source := range map[string]string{
		"https://www.tiktok.com/t/abc/":              SourceTikTok,
		"https://vt.tiktok.com/abc/":                 SourceTikTok,
		"https://www.xiaohongshu.com/explore/abc":    SourceRedBook,
		"https://rednote.com/discovery/item/123":     SourceRedBook,
		"https://www.rednote.com/discovery/item/123": SourceRedBook,
		"https://rednote.com.example.org/":           "",
		"https://notrednote.com/":                    "",
		"https://xhslink.cn/o/abc":                   SourceRedBook,
		"https://tiktok.com.example.org/":            "",
		"https://notxiaohongshu.com/":                "",
		"https://xhslink.com@example.org/":           "",
	} {
		if got := shareURLSource(raw); got != source {
			t.Errorf("shareURLSource(%q) = %q, want %q", raw, got, source)
		}
	}
}
