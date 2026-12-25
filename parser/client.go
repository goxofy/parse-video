package parser

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"

	"github.com/go-resty/resty/v2"
)

var proxyURL atomic.Value    // 存储全局代理 string
var sourceProxyURLs sync.Map // 存储平台专用代理，key 为 source，value 为 string

const maxParseResponseBytes = 16 << 20

// InitProxy 初始化全局代理配置，校验 URL 合法性。
// 空字符串表示不使用全局代理。应在程序启动时调用。
func InitProxy(proxy string) error {
	if err := validateProxyURL(proxy, "PARSE_VIDEO_PROXY"); err != nil {
		return err
	}
	proxyURL.Store(proxy)
	return nil
}

// InitSourceProxy 初始化指定平台的专用代理。
// 专用代理优先于 InitProxy 设置的全局代理；空字符串清除该平台专用代理。
func InitSourceProxy(source, proxy string) error {
	if source == "" {
		return errors.New("平台 source 不能为空")
	}
	if err := validateProxyURL(proxy, "平台专用代理"); err != nil {
		return err
	}
	if proxy == "" {
		sourceProxyURLs.Delete(source)
		return nil
	}
	sourceProxyURLs.Store(source, proxy)
	return nil
}

func validateProxyURL(proxy, name string) error {
	if proxy == "" {
		return nil
	}
	parsed, err := url.Parse(proxy)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "socks5" && parsed.Scheme != "socks5h") {
		return errors.New(name + " 必须是有效的 HTTP、HTTPS 或 SOCKS5 代理地址")
	}
	return nil
}

func proxyForSource(source string) string {
	if value, ok := sourceProxyURLs.Load(source); ok {
		return value.(string)
	}
	if proxy, ok := proxyURL.Load().(string); ok {
		return proxy
	}
	return ""
}

func newOutboundClient() *resty.Client {
	return newOutboundClientForSource("")
}

func newOutboundClientForSource(source string) *resty.Client {
	client := resty.New()
	transport := client.GetClient().Transport.(*http.Transport)
	if proxy := proxyForSource(source); proxy != "" {
		client.SetProxy(proxy)
	} else {
		transport.Proxy = nil
		transport.DialContext = publicDialContext(net.DefaultResolver.LookupNetIP, transport.DialContext)
	}
	client.SetRedirectPolicy(resty.FlexibleRedirectPolicy(maxRedirects), stripRedirectCredentials)
	return client
}

// newClient 创建受平台域名约束的解析客户端。
func newClient(source string) *resty.Client {
	client := newOutboundClientForSource(source)
	client.SetTransport(checkedTransport{
		Transport: client.GetClient().Transport.(*http.Transport),
		allows:    func(target *url.URL) bool { return outboundURLAllowed(source, target) },
	})
	client.SetResponseBodyLimit(maxParseResponseBytes)
	return client
}
