package parser

import (
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const tikTokPlaybackCookie = "tt_chain_token"

// TikTok 使用匿名访客标识维持播放 Cookie。只在内存中复用这两个值，
// 每次解析使用自己的快照，避免并发刷新导致播放地址与 Cookie 不配对。
type tikTokSession struct {
	visitor  *http.Cookie
	playback *http.Cookie
}

var anonymousTikTokSession atomic.Pointer[tikTokSession]

type tikTokPageJar struct {
	session tikTokSession
	active  bool
	changed bool
}

func (j *tikTokPageJar) Cookies(u *url.URL) []*http.Cookie {
	j.active = u.Scheme == "https" && httpHostname(u) == "www.tiktok.com" && tikTokPostPath.MatchString(u.Path)
	if !j.active {
		return nil
	}
	var cookies []*http.Cookie
	for _, c := range []*http.Cookie{j.session.visitor, j.session.playback} {
		if c != nil && (c.Expires.IsZero() || c.Expires.After(time.Now())) {
			cookies = append(cookies, c)
		}
	}
	return cookies
}

func (j *tikTokPageJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if !j.active || u.Scheme != "https" || httpHostname(u) != "www.tiktok.com" {
		return
	}
	for _, c := range cookies {
		if c.Path != "/" || !strings.EqualFold(strings.TrimPrefix(c.Domain, "."), "tiktok.com") || c.Valid() != nil {
			continue
		}
		var dst **http.Cookie
		switch c.Name {
		case "ttwid":
			dst = &j.session.visitor
		case tikTokPlaybackCookie:
			dst = &j.session.playback
		default:
			continue
		}
		j.changed = true
		if c.MaxAge < 0 || c.Value == "" {
			*dst = nil
			continue
		}
		expires := c.Expires
		if c.MaxAge > 0 {
			expires = time.Now().Add(time.Duration(min(c.MaxAge, 365*24*60*60)) * time.Second)
		}
		*dst = &http.Cookie{Name: c.Name, Value: c.Value, Expires: expires}
	}
}

func (j *tikTokPageJar) videoHeaders(videoURL string) *VideoHeaders {
	c := j.session.playback
	if !j.active || c == nil || (!c.Expires.IsZero() && !c.Expires.After(time.Now())) {
		return nil
	}
	u, err := url.Parse(videoURL)
	if err != nil || u.Scheme != "https" || !hostMatches(httpHostname(u), "tiktok.com") {
		return nil
	}
	return &VideoHeaders{Cookie: c.Name + "=" + c.Value}
}
