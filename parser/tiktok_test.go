package parser

import (
	"strings"
	"testing"
)

const tikTokMobilePage = `<script type="application/json" id="__UNIVERSAL_DATA_FOR_REHYDRATION__">
{"__DEFAULT_SCOPE__":{"webapp.reflow.video.detail":{"statusCode":0,"itemInfo":{"itemStruct":{
	"id":"1234567890123456789","desc":"分享文案",
	"author":{"id":"456","nickname":"作者","avatarThumb":"https://cdn.example.com/avatar.jpg"},
	"video":{"cover":"https://cdn.example.com/cover.jpg","playAddr":"https://cdn.example.com/video.mp4?a=1&b=2","downloadAddr":"https://cdn.example.com/download.mp4"}
}}}}}</script>`

func TestTikTokVideo(t *testing.T) {
	info, err := parseTikTokPage([]byte(tikTokMobilePage), "1234567890123456789")
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "分享文案" || info.Author.Name != "作者" || info.Author.Uid != "456" || info.Author.Avatar != "https://cdn.example.com/avatar.jpg" {
		t.Errorf("unexpected metadata: %+v", info)
	}
	if info.VideoUrl != "https://cdn.example.com/video.mp4?a=1&b=2" || info.CoverUrl != "https://cdn.example.com/cover.jpg" || len(info.Images) != 0 {
		t.Errorf("unexpected video: %+v", info)
	}
	page := strings.Replace(tikTokMobilePage, "playAddr", "missing", 1)
	info, err = parseTikTokPage([]byte(page), "")
	if err != nil || info.VideoUrl != "https://cdn.example.com/download.mp4" {
		t.Errorf("download fallback: %+v, %v", info, err)
	}
}

func TestTikTokPhotoPost(t *testing.T) {
	page := `<script id="__UNIVERSAL_DATA_FOR_REHYDRATION__">
	{"__DEFAULT_SCOPE__":{"webapp.video-detail":{"itemInfo":{"itemStruct":{
		"id":"123","video":{"playAddr":"https://cdn.example.com/preview.mp4"},
		"imagePost":{"images":[
			{"imageURL":{"urlList":["javascript:bad","https://cdn.example.com/one.jpg"]}},
			{"imageURL":{"urlList":["https://cdn.example.com/two.jpg","https://cdn.example.com/backup.jpg"]}}
		]}
	}}}}}</script>`
	info, err := parseTikTokPage([]byte(page), "123")
	if err != nil {
		t.Fatal(err)
	}
	if info.VideoUrl != "" || len(info.Images) != 2 || info.CoverUrl != "https://cdn.example.com/one.jpg" || info.Images[1].Url != "https://cdn.example.com/two.jpg" {
		t.Errorf("unexpected photo post: %+v", info)
	}
}

func TestTikTokUnavailable(t *testing.T) {
	for _, page := range []string{
		"<html>login</html>",
		strings.Replace(tikTokMobilePage, `"statusCode":0`, `"statusCode":10216`, 1),
		strings.Replace(tikTokMobilePage, "1234567890123456789", "987", 1),
		strings.ReplaceAll(tikTokMobilePage, "https:", "file:"),
	} {
		if _, err := parseTikTokPage([]byte(page), "1234567890123456789"); err == nil {
			t.Errorf("accepted invalid page: %s", page)
		}
	}
	for _, id := range []string{"0", "../123", "abc", "123?x=1", "123456789012345678901"} {
		if _, err := ParseVideoId(SourceTikTok, id); err == nil {
			t.Errorf("accepted invalid ID %q", id)
		}
	}
}
