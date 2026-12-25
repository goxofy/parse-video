package parser

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-resty/resty/v2"
	"github.com/tidwall/gjson"
)

type twitter struct{}

func (t twitter) parseShareUrl(ctx context.Context, shareUrl string) (*VideoParseInfo, error) {
	client := newClient(SourceTwitter)

	// 处理 t.co 短链: 需要先跟随重定向获取真实URL
	if strings.Contains(shareUrl, "t.co/") {
		client.SetRedirectPolicy(resty.NoRedirectPolicy())
		res, err := client.R().SetContext(ctx).
			SetHeader(HttpHeaderUserAgent, DefaultUserAgent).
			Get(shareUrl)
		if !errors.Is(err, resty.ErrAutoRedirectDisabled) {
			return nil, fmt.Errorf("请求 t.co 短链失败: %v", err)
		}
		locationRes, err := checkedLocation(SourceTwitter, res)
		if err != nil {
			return nil, fmt.Errorf("获取 t.co 重定向地址失败: %v", err)
		}
		shareUrl = locationRes.String()
	}

	// 从 URL 中提取 tweet ID
	tweetId, err := t.extractTweetId(shareUrl)
	if err != nil {
		return nil, err
	}

	return t.parseVideoID(ctx, tweetId)
}

func (t twitter) parseVideoID(ctx context.Context, videoId string) (*VideoParseInfo, error) {
	// syndication 接口是 X 的官方嵌入接口，优先使用；该接口在部分网络出口会
	// 统一返回 403，因此保留 fxTwitter 作为兼容后备，避免 X 的分享解析整体失效。
	info, syndicationErr := t.parseSyndicationVideoID(ctx, videoId)
	if syndicationErr == nil {
		return info, nil
	}

	info, fxTwitterErr := t.parseFxTwitterVideoID(ctx, videoId)
	if fxTwitterErr == nil {
		return info, nil
	}
	return nil, fmt.Errorf("Twitter syndication 与 fxTwitter 解析均失败: syndication=%w; fxTwitter=%w", syndicationErr, fxTwitterErr)
}

func (t twitter) parseSyndicationVideoID(ctx context.Context, videoId string) (*VideoParseInfo, error) {
	token := t.getToken(videoId)
	apiURL := fmt.Sprintf("https://cdn.syndication.twimg.com/tweet-result?id=%s&lang=en&token=%s", videoId, token)

	client := newClient(SourceTwitter)
	res, err := client.R().SetContext(ctx).
		SetHeader(HttpHeaderUserAgent, DefaultUserAgent).
		SetHeader("Accept", "application/json").
		SetHeader("Referer", "https://platform.twitter.com/").
		Get(apiURL)
	if err != nil {
		return nil, fmt.Errorf("请求 Twitter syndication API 失败: %w", err)
	}

	if res.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("Twitter syndication API 返回错误状态码: %d", res.StatusCode())
	}

	jsonBytes := res.Body()
	if message := gjson.GetBytes(jsonBytes, "error").String(); message != "" {
		return nil, fmt.Errorf("Twitter syndication API 返回错误: %s", message)
	}

	return parseSyndicationResponse(jsonBytes)
}

func parseSyndicationResponse(jsonBytes []byte) (*VideoParseInfo, error) {
	// 提取作者信息
	authorName := gjson.GetBytes(jsonBytes, "user.name").String()
	authorScreenName := gjson.GetBytes(jsonBytes, "user.screen_name").String()
	authorAvatar := gjson.GetBytes(jsonBytes, "user.profile_image_url_https").String()
	authorID := gjson.GetBytes(jsonBytes, "user.id_str").String()

	// 提取推文文本作为标题
	title := gjson.GetBytes(jsonBytes, "text").String()

	// 提取视频信息: 从 mediaDetails 中查找 video 类型
	var videoURL string
	var coverURL string

	mediaDetails := gjson.GetBytes(jsonBytes, "mediaDetails")
	if mediaDetails.Exists() {
		for _, media := range mediaDetails.Array() {
			mediaType := media.Get("type").String()

			if mediaType == "video" || mediaType == "animated_gif" {
				// 获取封面图
				coverURL = media.Get("media_url_https").String()

				// 从 variants 中选取最高码率的 mp4
				var maxBitrate int64
				for _, variant := range media.Get("video_info.variants").Array() {
					contentType := variant.Get("content_type").String()
					if contentType != "video/mp4" {
						continue
					}
					bitrate := variant.Get("bitrate").Int()
					variantURL := variant.Get("url").String()
					if bitrate > maxBitrate || videoURL == "" {
						maxBitrate = bitrate
						videoURL = variantURL
					}
				}
				break // 只取第一个视频
			}
		}
	}

	// 如果没有视频, 尝试提取图集
	images := make([]ImgInfo, 0)
	if len(videoURL) == 0 {
		// 尝试从顶层 video 字段获取
		topVideoVariants := gjson.GetBytes(jsonBytes, "video.variants")
		if topVideoVariants.Exists() {
			coverURL = gjson.GetBytes(jsonBytes, "video.poster").String()
			var maxBitrate int64
			for _, variant := range topVideoVariants.Array() {
				contentType := variant.Get("content_type").String()
				if contentType != "video/mp4" {
					continue
				}
				bitrate := variant.Get("bitrate").Int()
				variantURL := variant.Get("url").String()
				if bitrate > maxBitrate || videoURL == "" {
					maxBitrate = bitrate
					videoURL = variantURL
				}
			}
		}

		// 如果还是没有视频, 提取图片
		if len(videoURL) == 0 && mediaDetails.Exists() {
			for _, media := range mediaDetails.Array() {
				if media.Get("type").String() == "photo" {
					imageURL := media.Get("media_url_https").String()
					if len(imageURL) > 0 {
						images = append(images, ImgInfo{Url: imageURL})
					}
				}
			}
			// 如果有图片, 用第一张作为封面
			if len(images) > 0 {
				coverURL = images[0].Url
			}
		}
	}

	if len(videoURL) == 0 && len(images) == 0 {
		return nil, errors.New("该推文中没有找到视频或图片")
	}

	// 使用 screen_name 作为作者名称的补充
	displayName := authorName
	if len(displayName) == 0 {
		displayName = authorScreenName
	}

	parseInfo := &VideoParseInfo{
		Title:    title,
		VideoUrl: videoURL,
		CoverUrl: coverURL,
		Images:   images,
	}
	parseInfo.Author.Uid = authorID
	parseInfo.Author.Name = displayName
	parseInfo.Author.Avatar = authorAvatar

	return parseInfo, nil
}

func (t twitter) parseFxTwitterVideoID(ctx context.Context, videoID string) (*VideoParseInfo, error) {
	apiURL := fmt.Sprintf("https://api.fxtwitter.com/status/%s", url.PathEscape(videoID))
	client := newClient(SourceTwitter)
	res, err := client.R().SetContext(ctx).
		SetHeader(HttpHeaderUserAgent, DefaultUserAgent).
		SetHeader("Accept", "application/json").
		Get(apiURL)
	if err != nil {
		return nil, fmt.Errorf("请求 fxTwitter API 失败: %w", err)
	}
	if res.StatusCode() != http.StatusOK {
		return nil, fmt.Errorf("fxTwitter API 返回错误状态码: %d", res.StatusCode())
	}
	return parseFxTwitterResponse(res.Body())
}

func parseFxTwitterResponse(jsonBytes []byte) (*VideoParseInfo, error) {
	tweet := gjson.GetBytes(jsonBytes, "tweet")
	if !tweet.Exists() {
		message := gjson.GetBytes(jsonBytes, "message").String()
		if message == "" {
			message = "响应中缺少 tweet 字段"
		}
		return nil, fmt.Errorf("fxTwitter API 返回错误: %s", message)
	}

	title := tweet.Get("text").String()
	parseInfo := &VideoParseInfo{Title: title, Images: make([]ImgInfo, 0)}
	parseInfo.Author.Uid = tweet.Get("author.id").String()
	parseInfo.Author.Name = tweet.Get("author.name").String()
	if parseInfo.Author.Name == "" {
		parseInfo.Author.Name = tweet.Get("author.screen_name").String()
	}
	parseInfo.Author.Avatar = tweet.Get("author.avatar_url").String()

	mediaItems := tweet.Get("media.all").Array()
	if len(mediaItems) == 0 {
		// 兼容旧版 fxTwitter 响应，旧版把图片和视频分开放置。
		for _, mediaPath := range []string{"media.photos", "media.videos"} {
			mediaItems = append(mediaItems, tweet.Get(mediaPath).Array()...)
		}
	}

	var videoURL string
	var videoBitrate int64 = -1
	for _, item := range mediaItems {
		mediaType := item.Get("type").String()
		switch mediaType {
		case "video":
			candidateURL, candidateBitrate := fxTwitterVideoURL(item)
			if candidateURL != "" && (videoURL == "" || candidateBitrate > videoBitrate) {
				videoURL = candidateURL
				videoBitrate = candidateBitrate
				parseInfo.CoverUrl = item.Get("thumbnail_url").String()
			}
		case "photo", "image":
			imageURL := item.Get("url").String()
			if imageURL != "" {
				parseInfo.Images = append(parseInfo.Images, ImgInfo{Url: imageURL})
				if parseInfo.CoverUrl == "" {
					parseInfo.CoverUrl = imageURL
				}
			}
		}
	}

	parseInfo.VideoUrl = videoURL
	if parseInfo.VideoUrl == "" && len(parseInfo.Images) == 0 {
		return nil, errors.New("该推文中没有找到视频或图片")
	}
	return parseInfo, nil
}

func fxTwitterVideoURL(media gjson.Result) (string, int64) {
	candidateURL := media.Get("url").String()
	var candidateBitrate int64 = -1
	for _, path := range []string{"formats", "variants"} {
		for _, format := range media.Get(path).Array() {
			container := format.Get("container").String()
			contentType := format.Get("content_type").String()
			if container != "mp4" && contentType != "video/mp4" {
				continue
			}
			bitrate := format.Get("bitrate").Int()
			if formatURL := format.Get("url").String(); formatURL != "" && bitrate > candidateBitrate {
				candidateURL = formatURL
				candidateBitrate = bitrate
			}
		}
	}
	return candidateURL, candidateBitrate
}

// extractTweetId 从推文 URL 中提取 tweet ID
// 支持格式:
// https://x.com/user/status/1234567890
// https://twitter.com/user/status/1234567890
// https://mobile.twitter.com/user/status/1234567890
func (t twitter) extractTweetId(shareUrl string) (string, error) {
	re := regexp.MustCompile(`(?:twitter\.com|x\.com)/[^/]+/status(?:es)?/(\d+)`)
	matches := re.FindStringSubmatch(shareUrl)
	if len(matches) < 2 {
		return "", fmt.Errorf("无法从 URL 中提取推文 ID: %s", shareUrl)
	}
	return matches[1], nil
}

// getToken 计算 syndication API 所需的 token。
// X 的嵌入接口使用 JavaScript Number.toString(36) 的结果，去除 0 和小数点。
func (t twitter) getToken(id string) string {
	num, err := strconv.ParseFloat(id, 64)
	if err != nil {
		return ""
	}
	value := (num / 1e15) * math.Pi
	integer := uint64(value)
	result := strconv.FormatUint(integer, 36)
	fraction := value - float64(integer)
	if fraction > 0 {
		// JavaScript 的 Number.toString(36) 对这组数会保留 8 位小数，
		// 先整体四舍五入再转成 base36，避免逐位乘法的累计误差。
		const fractionalDigits = 8
		scale := math.Pow(36, fractionalDigits)
		fractionValue := math.Round(fraction * scale)
		if fractionValue >= scale {
			result = strconv.FormatUint(integer+1, 36)
		} else {
			fractionText := strconv.FormatUint(uint64(fractionValue), 36)
			fractionText = strings.Repeat("0", fractionalDigits-len(fractionText)) + fractionText
			result += "." + fractionText
		}
	}
	return strings.NewReplacer("0", "", ".", "").Replace(result)
}
