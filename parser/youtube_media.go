package parser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

func youTubeMediaRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || !validYouTubeMediaURL(req.URL.String()) {
		return http.ErrUseLastResponse
	}
	return nil
}

// 只读媒体开头；Googlevideo 可能忽略 Range 并返回整个分片。错误中不能包含签名 URL。
func readYouTubeMedia(ctx context.Context, client *http.Client, raw string, limit int64, playlist bool) ([]byte, error) {
	if !validYouTubeMediaURL(raw) {
		return nil, errors.New("无效的 Googlevideo 地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, errors.New("构造媒体请求失败")
	}
	req.Header.Set(HttpHeaderUserAgent, DefaultUserAgent)
	if !playlist {
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", limit-1))
	}
	resp, err := client.Do(req)
	if err != nil {
		var e *url.Error
		if errors.As(err, &e) {
			return nil, e.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func probeYouTubeMP4(ctx context.Context, client *http.Client, raw string) error {
	data, err := readYouTubeMedia(ctx, client, raw, 1024, false)
	if err != nil {
		return err
	}
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return errors.New("无效的 MP4 文件头")
	}
	return nil
}

var (
	youTubeAudioGroup = regexp.MustCompile(`(?:^|,)AUDIO="([^"]+)"`)
	youTubeAudioURI   = regexp.MustCompile(`(?:^|,)URI="([^"]+)"`)
)

// YouTube 的 HLS 主清单可将视频和音频拆为不同的子清单，仅检查清单 HTTP 200 不代表分片可用。
func probeYouTubeHLS(ctx context.Context, client *http.Client, raw string) error {
	master, err := readYouTubeMedia(ctx, client, raw, 256<<10, true)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(master, []byte("#EXTM3U")) {
		return errors.New("无效的 HLS 清单")
	}
	var group string
	video := ""
	for line := range strings.Lines(string(master)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#EXT-X-STREAM-INF:") {
			if m := youTubeAudioGroup.FindStringSubmatch(line); m != nil {
				group = m[1]
			}
		} else if line != "" && !strings.HasPrefix(line, "#") {
			video = line
			break
		}
	}
	if err := probeYouTubeTrack(ctx, client, video, false); err != nil {
		return fmt.Errorf("视频分片: %w", err)
	}
	if group == "" {
		return nil
	}
	for line := range strings.Lines(string(master)) {
		attrs, ok := strings.CutPrefix(line, "#EXT-X-MEDIA:")
		if !ok || !strings.Contains(attrs, "TYPE=AUDIO") || !strings.Contains(attrs, `GROUP-ID="`+group+`"`) {
			continue
		}
		if m := youTubeAudioURI.FindStringSubmatch(attrs); m != nil {
			if err := probeYouTubeTrack(ctx, client, m[1], true); err != nil {
				return fmt.Errorf("音频分片: %w", err)
			}
			return nil
		}
	}
	return errors.New("未找到匹配的 HLS 音轨")
}

func probeYouTubeTrack(ctx context.Context, client *http.Client, raw string, audio bool) error {
	// 只需子清单的开头，避免为长视频读取完整分片列表。
	playlist, err := readYouTubeMedia(ctx, client, raw, 64<<10, true)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(playlist, []byte("#EXTM3U")) {
		return errors.New("无效的 HLS 子清单")
	}
	for line := range strings.Lines(string(playlist)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		b, err := readYouTubeMedia(ctx, client, line, 1024, false)
		if err != nil {
			return err
		}
		// iOS 播放器提供 MPEG-TS 视频，单独的 AAC 音轨可能带 ID3 时间戳。
		if audio && len(b) >= 10 && bytes.HasPrefix(b, []byte("ID3")) {
			size := 10 + int(b[6])<<21 + int(b[7])<<14 + int(b[8])<<7 + int(b[9])
			if size <= len(b) {
				b = b[size:]
			}
		}
		if audio && len(b) >= 7 && b[0] == 0xff && b[1]&0xf6 == 0xf0 {
			return nil
		}
		if len(b) >= 3*188 && b[0] == 0x47 && b[188] == 0x47 && b[376] == 0x47 {
			return nil
		}
		return errors.New("未收到有效媒体数据")
	}
	return errors.New("HLS 子清单为空")
}
