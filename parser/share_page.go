package parser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

// fetchSharePage follows short links under the platform's normal outbound policy.
func fetchSharePage(ctx context.Context, source, shareURL string, jar http.CookieJar) ([]byte, error) {
	client := newClient(source)
	if jar != nil {
		client.GetClient().Jar = jar
	}
	// Resty 的跨域跳转会重置 UA；先执行现有安全策略，再恢复移动端 UA。
	checkRedirect := client.GetClient().CheckRedirect
	client.GetClient().CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := checkRedirect(req, via); err != nil {
			return err
		}
		req.Header.Set(HttpHeaderUserAgent, DefaultUserAgent)
		return nil
	}
	resp, err := client.R().SetContext(ctx).
		SetHeader(HttpHeaderUserAgent, DefaultUserAgent).Get(shareURL)
	if err != nil {
		// 分享参数可能包含临时凭据，不在错误消息中回显完整链接。
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		return nil, fmt.Errorf("%s: fetch share page: %w", source, err)
	}
	if !resp.IsSuccess() {
		return nil, fmt.Errorf("%s: share page returned HTTP %d", source, resp.StatusCode())
	}
	return resp.Body(), nil
}

func firstMediaURL(candidates ...string) string {
	for _, raw := range candidates {
		if target, err := url.Parse(raw); err == nil && httpHostname(target) != "" {
			return raw
		}
	}
	return ""
}
