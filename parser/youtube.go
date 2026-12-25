package parser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const youTubePlayerAPIURL = "https://youtubei.googleapis.com/youtubei/v1/player"

var (
	youTubeIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)
	youTubeReelPattern = regexp.MustCompile(`"reelWatchEndpoint"\s*:\s*\{\s*"videoId"\s*:\s*"([\w-]{11})"\s*,\s*"playerParams"\s*:\s*"([\w%+/=-]{1,512})"`)
)

type youTube struct {
	transport http.RoundTripper
}

func (y youTube) parseShareUrl(ctx context.Context, shareURL string) (*VideoParseInfo, error) {
	u, err := url.Parse(shareURL)
	if err != nil {
		return nil, fmt.Errorf("解析 YouTube 链接失败: %w", err)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return nil, errors.New("无效的 YouTube 链接")
	}

	var id string
	path := strings.TrimSuffix(u.Path, "/")
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if path == "/watch" {
			id = u.Query().Get("v")
		} else if strings.HasPrefix(path, "/shorts/") {
			return y.parse(ctx, strings.TrimPrefix(path, "/shorts/"), true)
		}
	case "youtu.be", "www.youtu.be":
		id = strings.TrimPrefix(path, "/")
	default:
		return nil, errors.New("不是 YouTube 视频链接")
	}
	return y.parseVideoID(ctx, id)
}

type youTubeClient struct {
	Number      string `json:"-"`
	UserAgent   string `json:"-"`
	Name        string `json:"clientName"`
	Version     string `json:"clientVersion"`
	DeviceMake  string `json:"deviceMake,omitempty"`
	DeviceModel string `json:"deviceModel,omitempty"`
	OSName      string `json:"osName,omitempty"`
	OSVersion   string `json:"osVersion,omitempty"`
}

type youTubePlayerResponse struct {
	PlayabilityStatus struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"playabilityStatus"`
	VideoDetails struct {
		VideoID   string `json:"videoId"`
		Title     string `json:"title"`
		Author    string `json:"author"`
		ChannelID string `json:"channelId"`
		Thumbnail struct {
			Thumbnails []struct {
				URL   string `json:"url"`
				Width int    `json:"width"`
			} `json:"thumbnails"`
		} `json:"thumbnail"`
	} `json:"videoDetails"`
	StreamingData struct {
		Formats []struct {
			URL      string `json:"url"`
			MimeType string `json:"mimeType"`
			Height   int    `json:"height"`
		} `json:"formats"`
		HLSManifestURL string `json:"hlsManifestUrl"`
	} `json:"streamingData"`
}

func (y youTube) parseVideoID(ctx context.Context, id string) (*VideoParseInfo, error) {
	return y.parse(ctx, id, false)
}

func (y youTube) parse(ctx context.Context, id string, shorts bool) (*VideoParseInfo, error) {
	if !youTubeIDPattern.MatchString(id) {
		return nil, errors.New("无效的 YouTube 视频 ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	client := newClient(SourceYouTube).SetTimeout(10 * time.Second).SetResponseBodyLimit(4 << 20)
	if y.transport != nil {
		client.SetTransport(y.transport)
	}
	var params string
	if shorts {
		// 同一页面可能包含多个推荐视频，不能借用其他作品的播放参数。
		// 页面探测只是增强信息，不能让 m.youtube.com 的网络故障阻断 player 请求。
		pageCtx, pageCancel := context.WithTimeout(ctx, 5*time.Second)
		page, err := client.R().SetContext(pageCtx).SetHeader(HttpHeaderUserAgent, DefaultUserAgent).
			Get("https://m.youtube.com/shorts/" + id)
		pageCancel()
		if err == nil && page.StatusCode() == http.StatusOK {
			for _, match := range youTubeReelPattern.FindAllSubmatch(page.Body(), -1) {
				if string(match[1]) == id {
					params = string(match[2])
					break
				}
			}
		}
	}

	// Shorts 优先获取多档 HLS 清单；普通视频优先获取音视频合一的 MP4。
	// Android/iOS producer 客户端彼此独立，某个客户端被 YouTube 限制时继续尝试另一个。
	clients := []youTubeClient{
		{
			Number: "3", Name: "ANDROID", Version: "20.10.38",
			UserAgent: "com.google.android.youtube/%s (Linux; U; Android 11) gzip",
		},
		{
			Number: "92", Name: "IOS_PRODUCER", Version: "0.147.945",
			UserAgent:  "com.google.ios.youtubeproducer/%s (iPhone16,2; U; CPU iOS 18_3_2 like Mac OS X;)",
			DeviceMake: "Apple", DeviceModel: "iPhone16,2", OSName: "iPhone", OSVersion: "18.3.2.22D82",
		},
	}
	if shorts {
		clients[0], clients[1] = clients[1], clients[0]
	}
	media := *client.GetClient()
	media.CheckRedirect = youTubeMediaRedirect
	var mediaErr error
	var fallbackHLS *VideoParseInfo
	var fallback *VideoParseInfo
	for _, c := range clients {
		var body struct {
			VideoID string `json:"videoId"`
			Params  string `json:"params,omitempty"`
			Context struct {
				Client youTubeClient `json:"client"`
			} `json:"context"`
		}
		body.VideoID = id
		body.Context.Client = c
		if c.Name == "ANDROID" {
			body.Params = params
		}
		resp, err := client.R().SetContext(ctx).
			SetHeader(HttpHeaderUserAgent, fmt.Sprintf(c.UserAgent, c.Version)).
			SetHeader("X-YouTube-Client-Name", c.Number).
			SetHeader("X-YouTube-Client-Version", c.Version).
			SetQueryParam("prettyPrint", "false").
			SetBody(body).Post(youTubePlayerAPIURL)
		if err != nil {
			mediaErr = errors.Join(mediaErr, fmt.Errorf("请求播放器 %s 失败: %w", c.Name, err))
			continue
		}
		if resp.StatusCode() != http.StatusOK {
			mediaErr = errors.Join(mediaErr, fmt.Errorf("播放器 %s 返回 HTTP %d", c.Name, resp.StatusCode()))
			continue
		}
		var player youTubePlayerResponse
		if err := json.Unmarshal(resp.Body(), &player); err != nil {
			mediaErr = errors.Join(mediaErr, fmt.Errorf("解析 YouTube 播放器 %s 响应失败: %w", c.Name, err))
			continue
		}
		if status := player.PlayabilityStatus; status.Status != "OK" {
			mediaErr = errors.Join(mediaErr, fmt.Errorf("播放器 %s 不可用 (%s): %s", c.Name, status.Status, status.Reason))
			continue
		}
		if player.VideoDetails.VideoID != id {
			mediaErr = errors.Join(mediaErr, errors.New("YouTube 播放器返回的视频 ID 不匹配"))
			continue
		}
		if mp4 := player.mp4URL(); mp4 != "" {
			err := probeYouTubeMP4(ctx, &media, mp4)
			if err == nil {
				if !shorts {
					return player.videoInfo(mp4), nil
				}
				// Shorts 的合并 MP4 通常只有 360p；保留它作为 HLS 失败时的回退。
				fallback = player.videoInfo(mp4)
			} else {
				mediaErr = errors.Join(mediaErr, fmt.Errorf("MP4: %w", err))
			}
		}
		if hls := player.StreamingData.HLSManifestURL; validYouTubeMediaURL(hls) {
			err := probeYouTubeHLS(ctx, &media, hls)
			if err == nil {
				return player.videoInfo(hls), nil
			}
			if canUseYouTubeMediaFallback(err) && fallbackHLS == nil {
				fallbackHLS = player.videoInfo(hls)
			}
			mediaErr = errors.Join(mediaErr, fmt.Errorf("HLS: %w", err))
		}
	}
	if fallbackHLS != nil {
		return fallbackHLS, nil
	}
	if fallback != nil {
		return fallback, nil
	}
	if mediaErr != nil {
		return nil, fmt.Errorf("YouTube 媒体不可读，请检查解析和播放端的网络出口及访问权限: %w", mediaErr)
	}
	return nil, errors.New("未找到 YouTube 音视频合一的 MP4 或 HLS 播放地址")
}

func (p *youTubePlayerResponse) mp4URL() string {
	// adaptiveFormats 是分离的音视频轨道，不能直接用作有声视频。
	var videoURL string
	var height int
	for _, f := range p.StreamingData.Formats {
		mime, _, _ := strings.Cut(f.MimeType, ";")
		if mime == "video/mp4" && (videoURL == "" || f.Height > height) && validYouTubeMediaURL(f.URL) {
			videoURL, height = f.URL, f.Height
		}
	}
	return videoURL
}

func (p *youTubePlayerResponse) videoInfo(videoURL string) *VideoParseInfo {
	details := p.VideoDetails
	info := &VideoParseInfo{Title: details.Title, VideoUrl: videoURL, Images: []ImgInfo{}}
	info.Author.Uid = details.ChannelID
	info.Author.Name = details.Author
	var width int
	for _, thumb := range details.Thumbnail.Thumbnails {
		if thumb.URL != "" && (info.CoverUrl == "" || thumb.Width > width) {
			info.CoverUrl, width = thumb.URL, thumb.Width
		}
	}
	return info
}

func canUseYouTubeMediaFallback(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var networkErr net.Error
	return errors.As(err, &networkErr) && networkErr.Timeout()
}

func validYouTubeMediaURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443") &&
		strings.HasSuffix(strings.ToLower(u.Hostname()), ".googlevideo.com")
}
