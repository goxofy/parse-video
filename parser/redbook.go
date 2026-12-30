package parser

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

type redBook struct{}

var redBookState = regexp.MustCompile(`(?s)window\.__INITIAL_STATE__\s*=\s*(.*?)</script>`)

func (redBook) parseShareUrl(ctx context.Context, shareURL string) (*VideoParseInfo, error) {
	body, err := fetchSharePage(ctx, SourceRedBook, shareURL, nil)
	if err != nil {
		return nil, err
	}
	return parseNoteInfoFromHtml(body)
}

func parseNoteInfoFromHtml(body []byte) (*VideoParseInfo, error) {
	match := redBookState.FindSubmatch(body)
	if len(match) != 2 {
		return nil, errors.New("小红书页面缺少笔记数据，请使用完整的公开分享链接")
	}
	state := gjson.ParseBytes(match[1])
	note := state.Get("noteData.data.noteData")
	if !note.IsObject() {
		// 旧版页面按笔记 ID 存放详情，不取推荐笔记。
		id := state.Get("note.currentNoteId").String()
		note = state.Get("note.noteDetailMap").Map()[id].Get("note")
	}
	if !note.IsObject() {
		return nil, errors.New("小红书笔记不可用，请检查分享链接是否有效或需要登录")
	}

	info := &VideoParseInfo{
		Title:    note.Get("title").String(),
		VideoUrl: redBookStreamURL(note.Get("video.media.stream")),
	}
	if info.Title == "" {
		info.Title = note.Get("desc").String()
	}
	info.Author.Uid = note.Get("user.userId").String()
	info.Author.Name = note.Get("user.nickName").String()
	if info.Author.Name == "" {
		info.Author.Name = note.Get("user.nickname").String()
	}
	info.Author.Avatar = firstMediaURL(note.Get("user.avatar").String())

	if note.Get("type").String() == "video" && info.VideoUrl == "" {
		return nil, errors.New("小红书视频缺少播放地址")
	}
	for _, image := range note.Get("imageList").Array() {
		raw := firstMediaURL(image.Get("urlDefault").String(), image.Get("url").String())
		if raw == "" {
			continue
		}
		if info.CoverUrl == "" {
			info.CoverUrl = raw
		}
		if info.VideoUrl != "" {
			break // 视频笔记的 imageList 是封面，不是图集。
		}
		img := ImgInfo{Url: redBookImageURL(raw)}
		if image.Get("livePhoto").Bool() {
			img.LivePhotoUrl = redBookStreamURL(image.Get("stream"))
		}
		info.Images = append(info.Images, img)
	}
	if info.VideoUrl == "" && len(info.Images) == 0 {
		return nil, errors.New("小红书笔记缺少可用媒体")
	}
	return info, nil
}

func redBookStreamURL(stream gjson.Result) string {
	for _, codec := range []string{"h265", "h264"} {
		for _, variant := range stream.Get(codec).Array() {
			if raw := firstMediaURL(variant.Get("masterUrl").String()); raw != "" {
				return raw
			}
		}
	}
	return ""
}

// 仅旧版 notes_pre_post 图片可使用原图路径；保留其他 CDN 的签名链接。
func redBookImageURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !hostMatches(httpHostname(u), "xhscdn.com") || u.RawQuery != "" {
		return raw
	}
	_, file, ok := strings.Cut(u.EscapedPath(), "/notes_pre_post/")
	file, _, _ = strings.Cut(file, "!")
	if !ok || file == "" {
		return raw
	}
	return "https://ci.xiaohongshu.com/notes_pre_post/" + file + "?imageView2/format/jpg"
}
