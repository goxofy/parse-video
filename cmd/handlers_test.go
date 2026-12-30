package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHealthHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/health", nil)

	healthHandler(c)

	if w.Code != 200 {
		t.Errorf("health 应返回 200，实际: %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"status":"ok"`) {
		t.Errorf("health 应返回 status:ok，实际: %s", body)
	}
	if !strings.Contains(body, `"platforms"`) {
		t.Errorf("health 应包含 platforms 字段，实际: %s", body)
	}
}

func TestPlatformsHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/platforms", nil)

	platformsHandler(c)

	if w.Code != 200 {
		t.Errorf("platforms 应返回 200，实际: %d", w.Code)
	}
	var resp struct {
		Status string         `json:"status"`
		Data   []platformInfo `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应不是有效 JSON: %v", err)
	}
	if resp.Status != "success" || len(resp.Data) == 0 || resp.Data[0].Source != "bilibili" {
		t.Fatalf("平台列表或排序不正确: %+v", resp)
	}
	platforms := make(map[string]platformInfo)
	for _, p := range resp.Data {
		platforms[p.Source] = p
	}
	for _, want := range []platformInfo{
		{Source: "douyin", Name: "抖音", URLParse: true, IDParse: true},
		{Source: "redbook", Name: "小红书", URLParse: true, IDParse: false},
		{Source: "tiktok", Name: "TikTok", URLParse: true, IDParse: true},
		{Source: "youtube", Name: "YouTube", URLParse: true, IDParse: true},
	} {
		if got := platforms[want.Source]; got != want {
			t.Errorf("平台信息 = %+v, want %+v", got, want)
		}
	}
}

func TestV1ParseURLHandlerMissingURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/parse", nil)

	v1ParseURLHandler(c)

	if w.Code != 400 {
		t.Errorf("缺少 url 应返回 400，实际: %d", w.Code)
	}
	if !containsJSONField(w.Body.String(), "code", ErrMissingParameter) {
		t.Errorf("应返回 MISSING_PARAMETER，实际: %s", w.Body.String())
	}
}

func TestV1ParseURLHandlerInvalidURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/parse?url=not-a-url", nil)

	v1ParseURLHandler(c)

	if w.Code != 400 {
		t.Errorf("无效 URL 应返回 400，实际: %d", w.Code)
	}
	if !containsJSONField(w.Body.String(), "code", ErrUnsupportedURL) {
		t.Errorf("应返回 UNSUPPORTED_URL，实际: %s", w.Body.String())
	}
}

func TestV1ParseURLHandlerUnknownDomain(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/parse?url=https://unknown-platform.com/video/123", nil)

	v1ParseURLHandler(c)

	if w.Code != 400 {
		t.Errorf("未知平台应返回 400，实际: %d", w.Code)
	}
	if !containsJSONField(w.Body.String(), "code", ErrUnsupportedURL) {
		t.Errorf("应返回 UNSUPPORTED_URL，实际: %s", w.Body.String())
	}
}

func TestV1ParseURLHandlerDomainMismatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	// 域名包含但不等于平台域名（如 notbilibili.com ≠ bilibili.com）
	c.Request = httptest.NewRequest("GET", "/api/v1/parse?url=https://notbilibili.com/video/123", nil)

	v1ParseURLHandler(c)

	if w.Code != 400 {
		t.Errorf("域名不精确匹配应返回 400，实际: %d", w.Code)
	}
	if !containsJSONField(w.Body.String(), "code", ErrUnsupportedURL) {
		t.Errorf("应返回 UNSUPPORTED_URL，实际: %s", w.Body.String())
	}
}

func TestMatchPlatformSubdomainHost(t *testing.T) {
	if !matchPlatform("https://www.bilibili.com/video/BV1xx411c7mD") {
		t.Error("www.bilibili.com 应匹配 bilibili.com 域名配置")
	}
	if matchPlatform("https://notbilibili.com/video/123") {
		t.Error("notbilibili.com 不应被识别为 bilibili 平台")
	}
}

func TestParseURLHandlersRejectLoopbackWithPlatformInPath(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`var videoInfo = {"title":"internal"};`))
	}))
	t.Cleanup(upstream.Close)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/api/v1/parse", v1ParseURLHandler)
	router.GET("/video/share/url/parse", legacyParseURLHandler)
	query := "?url=" + url.QueryEscape(upstream.URL+"/www.bilibili.com")

	legacy := httptest.NewRecorder()
	router.ServeHTTP(legacy, httptest.NewRequest("GET", "/video/share/url/parse"+query, nil))
	if legacy.Code != 200 || !strings.Contains(legacy.Body.String(), `"code":201`) {
		t.Fatalf("legacy got HTTP %d, %s", legacy.Code, legacy.Body.String())
	}
	v1 := httptest.NewRecorder()
	router.ServeHTTP(v1, httptest.NewRequest("GET", "/api/v1/parse"+query, nil))
	if v1.Code != 400 || !containsJSONField(v1.Body.String(), "code", ErrUnsupportedURL) {
		t.Fatalf("v1 got HTTP %d, %s", v1.Code, v1.Body.String())
	}
	if count := hits.Load(); count != 0 {
		t.Fatalf("forbidden upstream got %d requests", count)
	}
}

func TestV1ParseIDHandlerUnknownSource(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/parse/unknown/123", nil)
	c.Params = gin.Params{{Key: "source", Value: "unknown"}, {Key: "video_id", Value: "123"}}

	v1ParseIDHandler(c)

	if w.Code != 400 {
		t.Errorf("未知平台应返回 400，实际: %d", w.Code)
	}
	if !containsJSONField(w.Body.String(), "code", ErrUnsupportedSource) {
		t.Errorf("应返回 UNSUPPORTED_SOURCE，实际: %s", w.Body.String())
	}
}

func TestV1ParseIDHandlerNoIDParse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/parse/bilibili/123", nil)
	c.Params = gin.Params{{Key: "source", Value: "bilibili"}, {Key: "video_id", Value: "123"}}

	v1ParseIDHandler(c)

	if w.Code != 400 {
		t.Errorf("不支持 ID 解析应返回 400，实际: %d", w.Code)
	}
	if !containsJSONField(w.Body.String(), "code", ErrIDParseNotSupported) {
		t.Errorf("应返回 ID_PARSE_NOT_SUPPORTED，实际: %s", w.Body.String())
	}
}

func TestLegacyParseURLHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/video/share/url/parse?url=not-a-url", nil)

	legacyParseURLHandler(c)

	// 旧路由始终 200
	if w.Code != 200 {
		t.Errorf("旧路由应始终 200，实际: %d", w.Code)
	}
	var resp map[string]any
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp["code"] != float64(201) {
		t.Errorf("解析失败 code 应为 201，实际: %v", resp["code"])
	}
}
