package parser

import (
	"testing"
)

func Test_twitter_getToken(t *testing.T) {
	tw := twitter{}
	tests := []struct {
		name    string
		tweetID string
		want    string
	}{
		{"普通推文ID", "1849000000000000000", "4hcsz1indrr"},
		{"第一条用户链接", "2136092479770497077", "56eqd8txfv"},
		{"第二条用户链接", "2136324147009724818", "56fgkh8fji1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tw.getToken(tt.tweetID); got != tt.want {
				t.Errorf("getToken() = %q, want %q", got, tt.want)
			}
		})
	}
}

func Test_twitter_extractTweetId(t *testing.T) {
	tw := twitter{}
	tests := []struct {
		name    string
		url     string
		want    string
		wantErr bool
	}{
		{"x.com 标准链接", "https://x.com/elonmusk/status/1849000000000000000", "1849000000000000000", false},
		{"twitter.com 标准链接", "https://twitter.com/elonmusk/status/1849000000000000000", "1849000000000000000", false},
		{"带查询参数", "https://x.com/user/status/1849000000000000000?s=20", "1849000000000000000", false},
		{"mobile.twitter.com", "https://mobile.twitter.com/user/status/1849000000000000000", "1849000000000000000", false},
		{"无效链接", "https://x.com/user/likes", "", true},
		{"空字符串", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tw.extractTweetId(tt.url)
			if (err != nil) != tt.wantErr {
				t.Errorf("extractTweetId() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("extractTweetId() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_parseFxTwitterResponse_video(t *testing.T) {
	body := []byte(`{
		"code": 200,
		"tweet": {
			"id": "2136092479770497077",
			"text": "muse的视频质量真好啊",
			"author": {
				"id": "1394447078923726852",
				"name": "火火闯 X 记",
				"screen_name": "biquanjinmayi",
				"avatar_url": "https://pbs.twimg.com/avatar.jpg"
			},
			"media": {
				"all": [{
					"type": "video",
					"url": "https://video.twimg.com/low.mp4",
					"thumbnail_url": "https://pbs.twimg.com/thumb.jpg",
					"formats": [
						{"url": "https://video.twimg.com/low.mp4", "container": "mp4", "bitrate": 256000},
						{"url": "https://video.twimg.com/high.mp4", "container": "mp4", "bitrate": 2176000},
						{"url": "https://video.twimg.com/stream.m3u8", "container": "m3u8", "bitrate": 0}
					]
				}]
			}
		}
	}`)

	got, err := parseFxTwitterResponse(body)
	if err != nil {
		t.Fatalf("parseFxTwitterResponse() error = %v", err)
	}
	if got.Title != "muse的视频质量真好啊" || got.VideoUrl != "https://video.twimg.com/high.mp4" {
		t.Fatalf("unexpected parse result: %+v", got)
	}
	if got.CoverUrl != "https://pbs.twimg.com/thumb.jpg" || got.Author.Uid != "1394447078923726852" {
		t.Fatalf("unexpected metadata: %+v", got)
	}
}

func Test_parseFxTwitterResponse_images(t *testing.T) {
	body := []byte(`{
		"tweet": {
			"text": "图片推文",
			"author": {"screen_name": "user"},
			"media": {
				"photos": [
					{"type": "photo", "url": "https://pbs.twimg.com/one.jpg"},
					{"type": "photo", "url": "https://pbs.twimg.com/two.jpg"}
				]
			}
		}
	}`)

	got, err := parseFxTwitterResponse(body)
	if err != nil {
		t.Fatalf("parseFxTwitterResponse() error = %v", err)
	}
	if len(got.Images) != 2 || got.CoverUrl != "https://pbs.twimg.com/one.jpg" {
		t.Fatalf("unexpected image parse result: %+v", got)
	}
	if got.Author.Name != "user" {
		t.Fatalf("unexpected author fallback: %+v", got.Author)
	}
}

func Test_parseFxTwitterResponse_withoutMedia(t *testing.T) {
	body := []byte(`{"tweet":{"text":"没有媒体"}}`)
	if _, err := parseFxTwitterResponse(body); err == nil {
		t.Fatal("parseFxTwitterResponse() error = nil, want an error")
	}
}
