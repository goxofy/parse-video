package parser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"

	"github.com/PuerkitoBio/goquery"
	"github.com/tidwall/gjson"
)

type tikTok struct{}

var (
	tikTokID       = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	tikTokPostPath = regexp.MustCompile(`/(?:video|photo)/([0-9]+)(?:/|$)`)
)

func (t tikTok) parseVideoID(ctx context.Context, id string) (*VideoParseInfo, error) {
	if !tikTokID.MatchString(id) {
		return nil, errors.New("TikTok 视频 ID 必须是正整数")
	}
	return t.parseShareUrl(ctx, "https://www.tiktok.com/@/video/"+id+"/")
}

func (tikTok) parseShareUrl(ctx context.Context, shareURL string) (*VideoParseInfo, error) {
	target, err := url.Parse(shareURL)
	if err != nil {
		return nil, errors.New("TikTok 分享链接无效")
	}
	var id string
	if match := tikTokPostPath.FindStringSubmatch(target.Path); match != nil {
		id = match[1]
	}
	previous := anonymousTikTokSession.Load()
	jar := &tikTokPageJar{}
	if previous != nil {
		jar.session = *previous
	}
	body, err := fetchSharePage(ctx, SourceTikTok, shareURL, jar)
	if err != nil {
		return nil, err
	}
	info, err := parseTikTokPage(body, id)
	if err != nil {
		return nil, err
	}
	if jar.active && jar.changed {
		anonymousTikTokSession.CompareAndSwap(previous, &jar.session)
	}
	info.VideoHeaders = jar.videoHeaders(info.VideoUrl)
	return info, nil
}

func parseTikTokPage(body []byte, id string) (*VideoParseInfo, error) {
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("TikTok 页面解析失败: %w", err)
	}
	state := doc.Find("script#__UNIVERSAL_DATA_FOR_REHYDRATION__").First().Text()
	// 移动分享页和普通作品页的 scope 键名不同，且键名本身包含点号。
	scope := gjson.Get(state, "__DEFAULT_SCOPE__").Map()
	detail := scope["webapp.reflow.video.detail"]
	if !detail.IsObject() {
		detail = scope["webapp.video-detail"]
	}
	if code := detail.Get("statusCode").Int(); code != 0 {
		return nil, fmt.Errorf("TikTok 作品不可用 (statusCode=%d)", code)
	}
	item := detail.Get("itemInfo.itemStruct")
	if !item.IsObject() {
		return nil, errors.New("TikTok 页面缺少作品数据，请检查链接或访问限制")
	}
	if id != "" && item.Get("id").String() != id {
		return nil, errors.New("TikTok 作品 ID 与请求不符")
	}

	info := &VideoParseInfo{Title: item.Get("desc").String()}
	info.Author.Uid = item.Get("author.id").String()
	info.Author.Name = item.Get("author.nickname").String()
	if info.Author.Name == "" {
		info.Author.Name = item.Get("author.uniqueId").String()
	}
	info.Author.Avatar = firstMediaURL(item.Get("author.avatarLarger").String(), item.Get("author.avatarThumb").String())
	if images := item.Get("imagePost.images"); images.IsArray() {
		for _, image := range images.Array() {
			for _, candidate := range image.Get("imageURL.urlList").Array() {
				if raw := firstMediaURL(candidate.String()); raw != "" {
					info.Images = append(info.Images, ImgInfo{Url: raw})
					break
				}
			}
		}
		if len(info.Images) > 0 {
			info.CoverUrl = info.Images[0].Url
		}
	} else {
		info.VideoUrl = firstMediaURL(item.Get("video.playAddr").String(), item.Get("video.downloadAddr").String())
		info.CoverUrl = firstMediaURL(item.Get("video.cover").String(), item.Get("video.originCover").String())
	}
	if info.VideoUrl == "" && len(info.Images) == 0 {
		return nil, errors.New("TikTok 作品缺少可用媒体")
	}
	return info, nil
}
