package parser

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const youTubeTestID = "aB0_-123456"

type youTubeTestTransport http.HandlerFunc

func (handler youTubeTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	handler(w, req)
	return w.Result(), nil
}

func TestYouTubeParseLinks(t *testing.T) {
	var shorts bool
	transport := youTubeTestTransport(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Hostname() {
		case "m.youtube.com":
			if !shorts || r.URL.Path != "/shorts/"+youTubeTestID {
				t.Errorf("意外的 Shorts 请求: %s", r.URL)
			}
			fmt.Fprint(w, `{"reelWatchEndpoint":{"videoId":"other123456","playerParams":"other"}},
				{"reelWatchEndpoint":{"videoId":"aB0_-123456","playerParams":"short%3D"}}`)
			return
		case "manifest.googlevideo.com":
			switch r.URL.Path {
			case "/playlist.m3u8":
				fmt.Fprint(w, "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100000\nhttps://manifest.googlevideo.com/video.m3u8\n")
			case "/video.m3u8":
				fmt.Fprint(w, "#EXTM3U\n#EXTINF:1,\nhttps://r1.googlevideo.com/segment.ts?sig=a%2Bb\n")
			default:
				t.Errorf("意外的 HLS 请求: %s", r.URL)
			}
			return
		case "r1.googlevideo.com":
			if strings.HasSuffix(r.URL.Path, "/segment.ts") {
				w.WriteHeader(http.StatusPartialContent)
				fmt.Fprint(w, strings.Repeat(string([]byte{0x47})+strings.Repeat("\x00", 187), 3))
				return
			}
			if r.Header.Get("Range") != "bytes=0-1023" || r.URL.RawQuery != "x=1&sig=a%2Bb" {
				t.Errorf("播放探测请求错误: %s", r.URL)
			}
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "\x00\x00\x00\x18ftypisom")
			return
		}
		var req struct {
			VideoID string `json:"videoId"`
			Params  string `json:"params"`
			Context struct {
				Client youTubeClient `json:"client"`
			} `json:"context"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("请求 JSON 无效: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		client := req.Context.Client
		if r.URL.Hostname() != "youtubei.googleapis.com" {
			t.Errorf("播放器请求 host = %q, want youtubei.googleapis.com", r.URL.Hostname())
		}
		if shorts && client.Name == "ANDROID" && req.Params != "short%3D" {
			t.Errorf("错误的 Shorts 播放参数: %q", req.Params)
		}
		if r.Method != http.MethodPost || req.VideoID != youTubeTestID ||
			(client.Name != "ANDROID" && client.Name != "IOS_PRODUCER") ||
			(client.Name == "ANDROID" && !strings.Contains(r.UserAgent(), "Android")) ||
			r.Header.Get("X-YouTube-Client-Version") != client.Version {
			t.Errorf("播放器请求不正确: %s %+v", r.Method, req)
		}
		fmt.Fprint(w, `{
			"playabilityStatus":{"status":"OK"},
			"videoDetails":{"videoId":"aB0_-123456","title":"测试视频","author":"频道","channelId":"UC123",
				"thumbnail":{"thumbnails":[{"width":480,"url":"https://i.ytimg.com/cover.jpg"},{"width":120,"url":"small"}]}},
			"streamingData":{"formats":[
				{"height":1080,"mimeType":"video/mp4","signatureCipher":"s=xxx"},
				{"height":720,"mimeType":"video/mp4; codecs=\"avc1, mp4a\"","url":"https://r1.googlevideo.com/videoplayback?x=1&sig=a%2Bb"},
				{"height":360,"mimeType":"video/mp4","url":"https://r1.googlevideo.com/low"}],
				"hlsManifestUrl":"https://manifest.googlevideo.com/playlist.m3u8"}
		}`)
	})

	// 保留实际注册的域名和入口，仅替换 HTTP 传输层。
	original := videoSourceInfoMapping[SourceYouTube]
	entry := original
	share, ok := entry.VideoShareUrlParser.(youTube)
	byID, idOK := entry.VideoIdParser.(youTube)
	if !ok || !idOK {
		t.Fatal("YouTube 分享链接或 ID 解析器未注册")
	}
	share.transport, byID.transport = transport, transport
	entry.VideoShareUrlParser, entry.VideoIdParser = share, byID
	videoSourceInfoMapping[SourceYouTube] = entry
	t.Cleanup(func() { videoSourceInfoMapping[SourceYouTube] = original })

	for _, input := range []string{
		"https://youtube.com/watch?v=aB0_-123456",
		"https://www.youtube.com/watch?list=abc&v=aB0_-123456&t=42",
		"https://m.youtube.com/shorts/aB0_-123456/?si=demo",
		"分享 https://www.youtube.com/shorts/aB0_-123456 复制打开",
		"https://youtu.be/aB0_-123456?si=demo&t=2",
		youTubeTestID,
	} {
		t.Run(input, func(t *testing.T) {
			shorts = strings.Contains(input, "/shorts/")
			var info *VideoParseInfo
			var err error
			if input == youTubeTestID {
				info, err = ParseVideoId(SourceYouTube, input)
			} else {
				info, err = ParseVideoShareUrlByRegexp(input)
			}
			if err != nil {
				t.Fatal(err)
			}
			wantURL := "https://r1.googlevideo.com/videoplayback?x=1&sig=a%2Bb"
			if shorts {
				wantURL = "https://manifest.googlevideo.com/playlist.m3u8"
			}
			if info.Title != "测试视频" || info.Author.Name != "频道" || info.Author.Uid != "UC123" ||
				info.CoverUrl != "https://i.ytimg.com/cover.jpg" || info.Images == nil || len(info.Images) != 0 ||
				info.VideoUrl != wantURL {
				t.Errorf("解析结果不正确: %+v", info)
			}
		})
	}
}

func TestYouTubeRejectInvalidInput(t *testing.T) {
	y := youTube{transport: youTubeTestTransport(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("无效输入不应发出 HTTP 请求")
	})}
	for _, input := range []string{
		"https://notyoutube.com/watch?v=aB0_-123456",
		"https://youtube.com.example.org/watch?v=aB0_-123456",
		"https://youtu.be@evil.example/aB0_-123456",
		"ftp://youtube.com/watch?v=aB0_-123456",
		"https://youtube.com/watch?list=aB0_-123456",
		"https://youtube.com/playlist?v=aB0_-123456",
		"https://youtube.com/shorts/aB0_-123456/extra",
		"https://youtu.be/aB0_-1234567",
		"https://youtu.be/short",
	} {
		if _, err := y.parseShareUrl(context.Background(), input); err == nil || strings.Contains(err.Error(), "请求") {
			t.Errorf("应在请求前拒绝 %q，实际: %v", input, err)
		}
	}
	for _, id := range []string{"", "short", "aB0_-12345+", "aB0_-123456&v=abc"} {
		if _, err := y.parseVideoID(context.Background(), id); err == nil || !strings.Contains(err.Error(), "ID") {
			t.Errorf("应拒绝无效视频 ID %q，实际: %v", id, err)
		}
	}
}

func TestYouTubeHLSFallback(t *testing.T) {
	const manifest = "https://manifest.googlevideo.com/playlist.m3u8"
	for _, tc := range []struct{ name, wantErr string }{
		{"playable", ""}, {"mp4 forbidden", ""}, {"video forbidden", "视频分片: HTTP 403"},
		{"empty", "未收到有效媒体数据"}, {"html", "未收到有效媒体数据"},
		{"audio forbidden", "音频分片: HTTP 403"}, {"bad redirect", "HTTP 302"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var clients []string
			var audioRead bool
			y := youTube{transport: youTubeTestTransport(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/shorts/" + youTubeTestID:
					w.WriteHeader(http.StatusNotFound)
				case "/youtubei/v1/player":
					client := r.Header.Get("X-YouTube-Client-Name")
					clients = append(clients, client)
					streams := `{"adaptiveFormats":[{"mimeType":"video/mp4","url":"https://r1.googlevideo.com/silent"}]}`
					if client == "92" {
						streams = `{"hlsManifestUrl":"` + manifest + `"}`
					} else if tc.name == "mp4 forbidden" {
						streams = `{"formats":[{"mimeType":"video/mp4","url":"https://r1.googlevideo.com/denied"}]}`
					}
					fmt.Fprintf(w, `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"aB0_-123456","title":"Shorts"},"streamingData":%s}`, streams)
				case "/denied":
					w.WriteHeader(http.StatusForbidden)
				case "/playlist.m3u8":
					fmt.Fprint(w, `#EXTM3U
#EXT-X-MEDIA:URI="https://manifest.googlevideo.com/a",TYPE=AUDIO,GROUP-ID="233"
#EXT-X-STREAM-INF:BANDWIDTH=297446,AUDIO="233"
https://manifest.googlevideo.com/v
`)
				case "/v", "/a":
					fmt.Fprintf(w, "#EXTM3U\n#EXTINF:3.6,\nhttps://r1.googlevideo.com%s.ts?sig=secret\n", r.URL.Path)
				case "/v.ts":
					switch tc.name {
					case "video forbidden":
						w.WriteHeader(http.StatusForbidden)
					case "bad redirect":
						http.Redirect(w, r, "https://evil.example/secret", http.StatusFound)
					case "empty":
						return
					case "html":
						fmt.Fprint(w, "<html>Forbidden</html>")
					default:
						fmt.Fprint(w, strings.Repeat("G"+strings.Repeat("\x00", 187), 3))
					}
				case "/a.ts":
					audioRead = true
					if tc.name == "audio forbidden" {
						w.WriteHeader(http.StatusForbidden)
						return
					}
					fmt.Fprint(w, "ID3\x03\x00\x00\x00\x00\x00\x00\xff\xf1\x50\x80\x01\x7f\xfc")
				default:
					t.Errorf("意外请求: %s", r.URL)
				}
			})}
			info, err := y.parseShareUrl(context.Background(), "https://youtube.com/shorts/"+youTubeTestID)
			if tc.wantErr != "" {
				if info != nil || err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), "secret") {
					t.Fatalf("预期错误 %q，实际: %+v, %v", tc.wantErr, info, err)
				}
			} else if err != nil || info.VideoUrl != manifest || info.Title != "Shorts" || !audioRead || len(clients) == 0 || clients[0] != "92" {
				t.Fatalf("后备解析失败: %+v, %v, clients=%v", info, err, clients)
			}
		})
	}
}

type youTubeLiveTransport func(*http.Request) (*http.Response, error)

func (f youTubeLiveTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestYouTubeShortsLive(t *testing.T) {
	id := os.Getenv("YOUTUBE_TEST_SHORTS_ID")
	if id == "" {
		t.Skip("设置 YOUTUBE_TEST_SHORTS_ID 以验证真实 Shorts 播放")
	}
	if !youTubeIDPattern.MatchString(id) {
		t.Fatal("无效的 Shorts ID")
	}
	if proxy := os.Getenv("PARSE_VIDEO_PROXY"); proxy != "" {
		if err := InitProxy(proxy); err != nil {
			t.Fatal("代理格式无效")
		}
		t.Cleanup(resetProxy)
	}
	// 记录真实请求结果，不输出带签名的播放地址。避免普通视频的 /shorts/ 别名误通过。
	base := newClient(SourceYouTube).GetClient().Transport
	var reel, media bool
	y := youTube{transport: youTubeLiveTransport(func(req *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if req.URL.Hostname() == "m.youtube.com" && req.URL.Path == "/shorts/"+id && resp.StatusCode == http.StatusOK {
			reel = true
		}
		if req.Header.Get("Range") != "" && validYouTubeMediaURL(req.URL.String()) && resp.StatusCode < 300 {
			b, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024))
			resp.Body.Close()
			if readErr != nil {
				return nil, readErr
			}
			t.Logf("HTTP %d, %s, %d bytes, SHA256 %x", resp.StatusCode, resp.Header.Get("Content-Type"), len(b), sha256.Sum256(b))
			resp.Body = io.NopCloser(strings.NewReader(string(b)))
			media = len(b) > 0
		}
		return resp, nil
	})}
	info, err := y.parseShareUrl(context.Background(), "https://www.youtube.com/shorts/"+id)
	if err != nil {
		t.Fatal(err)
	}
	if !reel || !media || info.Title == "" || info.VideoUrl == "" {
		t.Fatal("未验证到 Shorts 页面或媒体内容")
	}
	t.Logf("已验证媒体内容: %s (%s)", info.Title, info.Author.Name)
}

func TestYouTubeFallsBackToSecondPlayerClient(t *testing.T) {
	var clients []string
	transport := youTubeTestTransport(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtubei/v1/player":
			client := r.Header.Get("X-YouTube-Client-Name")
			clients = append(clients, client)
			if client == "3" {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			fmt.Fprint(w, `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"aB0_-123456","title":"回退视频"},"streamingData":{"formats":[{"mimeType":"video/mp4","url":"https://r1.googlevideo.com/videoplayback?x=1"}]}}`)
		case "/videoplayback":
			if r.Header.Get("Range") != "bytes=0-1023" {
				t.Errorf("播放探测 Range 错误: %q", r.Header.Get("Range"))
			}
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "\x00\x00\x00\x18ftypisom")
		default:
			t.Errorf("意外请求: %s", r.URL)
		}
	})

	info, err := (youTube{transport: transport}).parseVideoID(context.Background(), youTubeTestID)
	if err != nil {
		t.Fatalf("parseVideoID() error = %v", err)
	}
	if info.VideoUrl != "https://r1.googlevideo.com/videoplayback?x=1" || strings.Join(clients, ",") != "3,92" {
		t.Fatalf("未按预期回退: info=%+v clients=%v", info, clients)
	}
}

func TestYouTubePlayerErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want string
	}{
		{"http", 429, "", "HTTP 429"},
		{"malformed", 200, "{", "解析 YouTube"},
		{"private", 200, `{"playabilityStatus":{"status":"LOGIN_REQUIRED","reason":"Private video"}}`, "Private video"},
		{"wrong video", 200, `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"other"}}`, "不匹配"},
		{"no direct URL", 200, `{"playabilityStatus":{"status":"OK"},"videoDetails":{"videoId":"aB0_-123456"},"streamingData":{"formats":[{"mimeType":"video/mp4","signatureCipher":"s=xxx"},{"mimeType":"video/mp4","url":"https://googlevideo.com.example.org/v"}],"hlsManifestUrl":"javascript:alert(1)"}}`, "未找到"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := youTubeTestTransport(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			})
			info, err := (youTube{transport: transport}).parseVideoID(context.Background(), youTubeTestID)
			if info != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("应返回包含 %q 的错误，实际: %+v, %v", tc.want, info, err)
			}
		})
	}
}
