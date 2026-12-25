package parser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-resty/resty/v2"
)

// 添加Cookie可以爬取更高清的视频，记得要把下面请求里的Cookie的注释也去掉
// const BiliCookie = `_uuid=; buvid_fp=; buvid4=; SESSDATA=; bili_jct=; DedeUserID=;`

const UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/108.0.0.0 Safari/537.36"

type biliBili struct{}

func (b biliBili) parseShareUrl(ctx context.Context, shareUrl string) (*VideoParseInfo, error) {
	videoID, err := b.getVideoIDFromURL(ctx, shareUrl)
	if err != nil {
		return nil, fmt.Errorf("无法提取B站视频ID: %w", err)
	}
	queryName, queryValue, err := biliVideoIDQuery(videoID)
	if err != nil {
		return nil, err
	}
	viewQuery := url.Values{queryName: []string{queryValue}}
	viewRespBytes, err := b.sendBiliRequest(ctx, "https://api.bilibili.com/x/web-interface/view?"+viewQuery.Encode())
	if err != nil {
		return nil, fmt.Errorf("请求视频信息API失败: %w", err)
	}
	var viewResp biliViewResponse
	if err := json.Unmarshal(viewRespBytes, &viewResp); err != nil {
		return nil, fmt.Errorf("解析视频信息响应失败: %w", err)
	}
	if viewResp.Code != 0 {
		return nil, fmt.Errorf("B站API返回错误: %s (code: %d)", viewResp.Message, viewResp.Code)
	}
	if len(viewResp.Data.Pages) == 0 {
		return nil, fmt.Errorf("视频没有可用的分页数据")
	}
	pageNumber := biliPageNumber(shareUrl)
	if pageNumber > len(viewResp.Data.Pages) {
		return nil, fmt.Errorf("视频分 P %d 不存在", pageNumber)
	}
	pageCID := viewResp.Data.Pages[pageNumber-1].Cid

	playQuery := url.Values{
		"otype":    {"json"},
		"fnver":    {"0"},
		"fnval":    {"0"},
		"qn":       {"80"},
		queryName:  {queryValue},
		"cid":      {strconv.Itoa(pageCID)},
		"platform": {"html5"},
	}
	playAPIURL := "https://api.bilibili.com/x/player/playurl?" + playQuery.Encode()

	playRespBytes, err := b.sendBiliRequest(ctx, playAPIURL)
	if err != nil {
		return nil, fmt.Errorf("请求播放链接API失败: %w", err)
	}

	var playResp biliPlayURLResponse
	if err := json.Unmarshal(playRespBytes, &playResp); err != nil {
		return nil, fmt.Errorf("解析播放链接响应失败: %w", err)
	}
	if playResp.Code != 0 {
		return nil, fmt.Errorf("B站API返回错误: %s (code: %d)", playResp.Message, playResp.Code)
	}

	if len(playResp.Data.Durl) > 0 && playResp.Data.Durl[0].URL != "" {
		finalVideoURL := playResp.Data.Durl[0].URL

		videoInfo := &VideoParseInfo{
			Title:    viewResp.Data.Title,
			VideoUrl: finalVideoURL,
			CoverUrl: viewResp.Data.Pic,
			Images:   make([]ImgInfo, 0),
		}
		videoInfo.Author.Uid = fmt.Sprintf("%d", viewResp.Data.Owner.Mid)
		videoInfo.Author.Name = viewResp.Data.Owner.Name
		videoInfo.Author.Avatar = viewResp.Data.Owner.Face

		return videoInfo, nil
	}

	return nil, fmt.Errorf("无法获取该视频")
}

type biliViewResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Bvid  string `json:"bvid"`
		Title string `json:"title"`
		Pic   string `json:"pic"` // 封面图
		Owner struct {
			Mid  int64  `json:"mid"` // 作者UID
			Name string `json:"name"`
			Face string `json:"face"` // 作者头像
		} `json:"owner"`
		Pages []struct {
			Cid int `json:"cid"`
		} `json:"pages"`
	} `json:"data"`
}

type biliPlayURLResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Durl []struct {
			URL string `json:"url"`
		} `json:"durl"`

		Dash struct {
			Video []struct {
				BaseURL   string `json:"baseUrl"`
				Bandwidth int    `json:"bandwidth"`
			} `json:"video"`
			Audio []struct {
				BaseURL   string `json:"baseUrl"`
				Bandwidth int    `json:"bandwidth"`
			} `json:"audio"`
		} `json:"dash"`
	} `json:"data"`
}

func (b biliBili) getVideoIDFromURL(ctx context.Context, rawURL string) (string, error) {
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("URL格式无效")
	}

	if hostMatches(httpHostname(parsedURL), "b23.tv") {
		client := newClient(SourceBiliBili)
		client.SetRedirectPolicy(resty.NoRedirectPolicy())
		for hops := 0; hostMatches(httpHostname(parsedURL), "b23.tv"); hops++ {
			if hops == maxRedirects {
				return "", errors.New("b23.tv 短链重定向次数过多")
			}
			resp, err := client.R().SetContext(ctx).
				SetHeader(HttpHeaderUserAgent, UserAgent).
				Get(parsedURL.String())
			if !errors.Is(err, resty.ErrAutoRedirectDisabled) {
				if err == nil {
					return "", errors.New("无法从 b23.tv 获取重定向链接")
				}
				return "", fmt.Errorf("请求 b23.tv 短链失败: %w", err)
			}
			parsedURL, err = checkedLocation(SourceBiliBili, resp)
			if err != nil {
				return "", err
			}
		}
	}

	if !hostMatches(httpHostname(parsedURL), "bilibili.com") {
		return "", errors.New("不是有效的B站视频链接")
	}

	query := parsedURL.Query()
	for _, name := range []string{"bvid", "aid"} {
		if value := query.Get(name); value != "" {
			return normalizeBiliVideoID(name + value)
		}
	}

	parts := strings.Split(strings.Trim(parsedURL.Path, "/"), "/")
	for i := 0; i < len(parts); i++ {
		if parts[i] == "video" && i+1 < len(parts) {
			return normalizeBiliVideoID(parts[i+1])
		}
	}
	if len(parts) == 1 {
		return normalizeBiliVideoID(parts[0])
	}
	return "", errors.New("不是有效的B站视频链接")
}

func normalizeBiliVideoID(raw string) (string, error) {
	if strings.HasPrefix(raw, "BV") && len(raw) > 2 {
		return raw, nil
	}
	if strings.HasPrefix(strings.ToLower(raw), "av") {
		aid := raw[2:]
		if _, err := strconv.ParseUint(aid, 10, 64); err == nil {
			return "av" + aid, nil
		}
	}
	return "", errors.New("不是有效的B站视频ID")
}

func biliVideoIDQuery(videoID string) (string, string, error) {
	if strings.HasPrefix(videoID, "BV") {
		return "bvid", videoID, nil
	}
	if strings.HasPrefix(videoID, "av") {
		return "aid", strings.TrimPrefix(videoID, "av"), nil
	}
	return "", "", errors.New("不是有效的B站视频ID")
}

func biliPageNumber(rawURL string) int {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return 1
	}
	page, err := strconv.Atoi(parsed.Query().Get("p"))
	if err != nil || page < 1 {
		return 1
	}
	return page
}

func (b biliBili) sendBiliRequest(ctx context.Context, apiURL string) ([]byte, error) {
	client := newClient(SourceBiliBili)
	resp, err := client.R().SetContext(ctx).
		SetHeader(HttpHeaderUserAgent, UserAgent).
		// 如需爬取更高清的视频请取消这里的注释
		// SetHeader(HttpHeaderCookie, BiliCookie).
		SetHeader(HttpHeaderReferer, "https://www.bilibili.com/").
		Get(apiURL)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode() != 200 {
		return nil, fmt.Errorf("HTTP请求失败, 状态码: %d", resp.StatusCode())
	}

	return resp.Body(), nil
}
