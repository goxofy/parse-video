package parser

import "context"

// 视频渠道来源
const (
	SourceDouYin   = "douyin"   // 抖音
	SourceWeiBo    = "weibo"    // 微博
	SourceBiliBili = "bilibili" // 哔哩哔哩
	SourceRedBook  = "redbook"  // 小红书
	SourceTikTok   = "tiktok"   // TikTok
	SourceTwitter  = "twitter"  // X/Twitter
	SourceYouTube  = "youtube"  // YouTube
)

// http 相关
const (
	HttpHeaderUserAgent   = "User-Agent" //http header
	HttpHeaderReferer     = "Referer"
	HttpHeaderContentType = "Content-Type"
	HttpHeaderCookie      = "Cookie"

	// DefaultUserAgent 默认UserAgent
	DefaultUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1"
)

// videoShareUrlParser 根据视频分享地址解析
type videoShareUrlParser interface {
	parseShareUrl(ctx context.Context, shareUrl string) (*VideoParseInfo, error)
}

// videoIdParser 根据视频ID解析
type videoIdParser interface {
	parseVideoID(ctx context.Context, videoId string) (*VideoParseInfo, error)
}

// VideoParseInfo 视频解析信息
type VideoParseInfo struct {
	Author struct {
		Uid    string `json:"uid"`    // 作者id
		Name   string `json:"name"`   // 作者名称
		Avatar string `json:"avatar"` // 作者头像
	} `json:"author"`
	Title        string        `json:"title"`                   // 描述
	VideoUrl     string        `json:"video_url"`               // 视频播放地址
	VideoHeaders *VideoHeaders `json:"video_headers,omitempty"` // 仅供请求视频地址时使用
	MusicUrl     string        `json:"music_url"`               // 音乐播放地址
	CoverUrl     string        `json:"cover_url"`               // 视频封面地址
	Images       []ImgInfo     `json:"images"`                  // 图集图片地址列表
}

// VideoHeaders contains only the anonymous playback cookie, never a page session.
type VideoHeaders struct {
	Cookie string `json:"Cookie"`
}

type ImgInfo struct {
	Url          string `json:"url"`            // 图片url
	LivePhotoUrl string `json:"live_photo_url"` // livePhoto 视频地址
}

// BatchParseItem 批量解析时, 单条解析格式
type BatchParseItem struct {
	ParseInfo *VideoParseInfo // 视频解析信息
	Error     error           // 错误, 如果单条解析失败时, 记录error信息
}

// 视频渠道信息
type videoSourceInfo struct {
	VideoShareUrlDomain []string            // 视频分享地址域名
	VideoShareUrlParser videoShareUrlParser // 视频分享地址解析方法
	VideoIdParser       videoIdParser       // 视频id解析方法, 有些渠道可能没有id解析方法
}

// 视频渠道映射信息
var videoSourceInfoMapping = map[string]videoSourceInfo{
	SourceDouYin: {
		VideoShareUrlDomain: []string{"v.douyin.com", "www.iesdouyin.com", "www.douyin.com"},
		VideoShareUrlParser: douYin{},
		VideoIdParser:       douYin{},
	},
	SourceWeiBo: {
		VideoShareUrlDomain: []string{"weibo.com"},
		VideoShareUrlParser: weiBo{},
		VideoIdParser:       weiBo{},
	},
	SourceBiliBili: {
		VideoShareUrlDomain: []string{"bilibili.com", "b23.tv"},
		VideoShareUrlParser: biliBili{},
	},
	SourceRedBook: {
		VideoShareUrlDomain: []string{"xiaohongshu.com", "rednote.com", "xhslink.com", "xhslink.cn"},
		VideoShareUrlParser: redBook{},
	},
	SourceTikTok: {
		VideoShareUrlDomain: []string{"tiktok.com"},
		VideoShareUrlParser: tikTok{},
		VideoIdParser:       tikTok{},
	},
	SourceTwitter: {
		VideoShareUrlDomain: []string{"x.com", "twitter.com", "t.co"},
		VideoShareUrlParser: twitter{},
		VideoIdParser:       twitter{},
	},
	SourceYouTube: {
		VideoShareUrlDomain: []string{"youtube.com", "youtu.be"},
		VideoShareUrlParser: youTube{},
		VideoIdParser:       youTube{},
	},
}

// VideoSourceInfoMapping 导出的视频渠道映射信息，供外部使用
var VideoSourceInfoMapping = videoSourceInfoMapping
