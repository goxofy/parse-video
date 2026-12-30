package parser

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestTikTokAnonymousSession(t *testing.T) {
	page, _ := url.Parse("https://www.tiktok.com/@test/video/123")
	const video = "https://v16.us.tiktok.com/video.mp4"
	jar := &tikTokPageJar{}
	if len(jar.Cookies(page)) != 0 {
		t.Fatal("first request should be anonymous")
	}
	jar.SetCookies(page, []*http.Cookie{
		{Name: "ttwid", Value: "visitor", Domain: ".tiktok.com", Path: "/"},
		{Name: "tt_chain_token", Value: "media", Domain: ".tiktok.com", Path: "/", MaxAge: 60},
		{Name: "tt_csrf_token", Value: "unrelated", Domain: ".tiktok.com", Path: "/"},
		{Name: "sessionid", Value: "private", Domain: ".tiktok.com", Path: "/"},
	})
	next := &tikTokPageJar{session: jar.session}
	if cookies := next.Cookies(page); len(cookies) != 2 || cookies[0].Name != "ttwid" || cookies[1].Value != "media" {
		t.Fatal("expected only the anonymous visitor and media cookies to be reused")
	}
	data, err := json.Marshal(VideoParseInfo{VideoUrl: video, VideoHeaders: next.videoHeaders(video)})
	if err != nil || !bytes.Contains(data, []byte(`"video_headers":{"Cookie":"tt_chain_token=media"}`)) {
		t.Fatalf("missing playback header: %v", err)
	}
	for _, key := range []string{"visitor", "private", "unrelated", "Referer"} {
		if bytes.Contains(data, []byte(key)) {
			t.Fatalf("serialized unexpected field: %s", key)
		}
	}
	for _, target := range []string{"", "https://tiktok.com.example.org/", "http://video.tiktok.com/", "https://user@video.tiktok.com/"} {
		if next.videoHeaders(target) != nil {
			t.Errorf("unexpected cookie for %q", target)
		}
	}
	next.SetCookies(page, []*http.Cookie{{Name: "tt_chain_token", Value: "renewed", Domain: "tiktok.com", Path: "/"}})
	if next.videoHeaders(video).Cookie != "tt_chain_token=renewed" || jar.videoHeaders(video).Cookie != "tt_chain_token=media" {
		t.Fatal("updating a session changed an in-flight request")
	}
}

func TestTikTokCookieScopeAndExpiry(t *testing.T) {
	page, _ := url.Parse("https://www.tiktok.com/@test/video/123")
	const video = "https://v16.us.tiktok.com/video.mp4"
	for _, raw := range []string{"http://www.tiktok.com/@test/video/123", "https://vm.tiktok.com/abc/", "https://www.tiktok.com/", "https://other.tiktok.com/@test/video/123"} {
		u, _ := url.Parse(raw)
		jar := &tikTokPageJar{session: tikTokSession{playback: &http.Cookie{Name: tikTokPlaybackCookie, Value: "demo"}}}
		if len(jar.Cookies(u)) != 0 || jar.videoHeaders(video) != nil {
			t.Errorf("leaked anonymous cookie to %s", raw)
		}
		jar.SetCookies(u, []*http.Cookie{{Name: tikTokPlaybackCookie, Value: "other", Domain: "tiktok.com", Path: "/"}})
		if jar.changed {
			t.Errorf("accepted cookie from %s", raw)
		}
	}
	for _, cookie := range []*http.Cookie{
		{Name: tikTokPlaybackCookie, Value: "old", Domain: ".tiktok.com", Path: "/", Expires: time.Now().Add(-time.Minute)},
		{Name: tikTokPlaybackCookie, Value: "removed", Domain: ".tiktok.com", Path: "/", MaxAge: -1},
		{Name: tikTokPlaybackCookie, Value: "wrong-domain", Domain: "example.org", Path: "/"},
	} {
		jar := &tikTokPageJar{}
		jar.Cookies(page)
		jar.SetCookies(page, []*http.Cookie{cookie})
		if len(jar.Cookies(page)) != 0 || jar.videoHeaders(video) != nil {
			t.Fatal("expired or invalid cookie reused")
		}
	}
	data, err := json.Marshal(VideoParseInfo{})
	if err != nil || bytes.Contains(data, []byte("video_headers")) {
		t.Error("video_headers must be omitted for other parse results")
	}
}
