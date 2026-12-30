   * [支持平台](#支持平台)
   * [安装](#安装)
   * [命令行使用](#命令行使用)
   * [Docker](#docker)
   * [依赖模块](#依赖模块)

Golang 视频解析工具，支持抖音、哔哩哔哩、微博、小红书、TikTok、YouTube 和 X/Twitter。
> ps: 使用时, 请尽量使用app分享链接, 电脑网页版未做测试.

# 其他语言版本
- [Python版本](https://github.com/wujunwei928/parse-video-py)

---

# 支持平台

各平台的解析方式如下：

| 平台 | 分享链接 | 视频 ID |
|---|---:|---:|
| 抖音 | ✔ | ✔ |
| 哔哩哔哩 | ✔ | — |
| 微博 | ✔ | ✔ |
| 小红书（`redbook`） | ✔ | — |
| TikTok（`tiktok`） | ✔ | ✔ |
| YouTube（普通视频、Shorts） | ✔ | ✔ |
| X/Twitter | ✔ | ✔ |

小红书支持公开的视频笔记、图集和 LivePhoto。请直接粘贴 App 的分享文案、`xhslink.com` / `xhslink.cn` 短链或完整的 `xiaohongshu.com` / `rednote.com` 笔记链接。保留 `xsec_token` 等分享参数；链接过期时，请在 App 内重新分享。

TikTok 支持 `www.tiktok.com/@用户名/video/数字ID`、`/photo/` 图集、`vm.tiktok.com`、`vt.tiktok.com` 和 `www.tiktok.com/t/` 短链。视频也可通过 `go run . id --source tiktok "数字ID"` 解析。两个平台都依赖公开页面返回的媒体地址，需要登录或受地区限制的作品可能无法解析。

YouTube 支持 `youtube.com/watch?v=...`、`youtube.com/shorts/...`、`youtu.be/...` 和视频 ID。普通视频和 Shorts 的播放地址由上游签发且有时效，解析和播放最好使用同一网络出口。

# 安装
```go
// 根据分享链接解析
res, _ := parser.ParseVideoShareUrl("分享链接")
fmt.Printf("%#v", res)

// 根据视频id解析
res2, _ := parser.ParseVideoId(parser.SourceDouYin, "视频id")
fmt.Printf("%#v", res2)
```

# 命令行使用

编译安装后，可通过 `parse-video` 命令使用，开发阶段可用 `go run main.go` 代替。

## 子命令

### `serve` - 启动 HTTP 解析服务（默认命令）

```bash
# 默认监听 8080 端口
go run main.go

# 自定义端口
go run main.go serve --port 9090

# 开启 basic auth 认证
export PARSE_VIDEO_USERNAME=basic_auth_username
export PARSE_VIDEO_PASSWORD=basic_auth_password
go run main.go serve
```

> 不带子命令时默认执行 `serve`，`--port` / `--version` 等全局选项可直接使用。

Basic Auth 的两个环境变量同时留空时允许公开访问，仅配置其中一项时服务拒绝启动。单次解析的上游请求共享 30 秒时限，每个上游响应解压后最多 16 MiB。HTTP 客户端断开时会取消对应的上游请求。解析失败时，API 返回固定提示以保护上游地址和凭据。

### 抖音原生详情后备（可选）

抖音分享页未内嵌作品详情时，解析器会优先使用分享页下发的临时上下文，请求抖音官方 H5 详情接口。该路径不需要登录 Cookie；临时 token 仅在内存中按官方前端规则加密，不会记录或持久化。

如果 H5 详情接口不可用，解析器仍可使用部署者自有 Cookie 请求抖音官方 PC Web 详情接口作为第二后备：

```bash
export PARSE_VIDEO_DOUYIN_COOKIE='部署者自有的完整 Cookie 请求头'
go run main.go parse "抖音分享链接"
```

该值是敏感凭据，请勿提交到仓库或使用他人的 Cookie。解析器不会调用第三方下载或解析服务。

微博视频接口默认尝试匿名请求。若上游要求登录，可设置 `PARSE_VIDEO_WEIBO_COOKIE`，值为部署者自己的完整 Cookie 请求头。

### `parse` - 解析视频分享链接

```bash
# 解析单个链接
go run main.go parse "https://v.douyin.com/xxxxx"

# 也可直接传入包含链接的分享文案
go run main.go parse "7.87 Pjm:/ 复制打开抖音 https://v.douyin.com/xxxxx"

# 批量解析（传入多个链接）
go run main.go parse "链接1" "链接2" "链接3"

# 从文件读取链接（每行一个）
go run main.go parse --file links.txt

# 从标准输入读取
echo "https://v.douyin.com/xxxxx" | go run main.go parse -f -

# JSON 格式输出
go run main.go parse --format json "分享链接"

# 解析并下载媒体文件到当前目录
go run main.go parse --download "分享链接"

# 下载到指定目录
go run main.go parse -d -o ./downloads "分享链接"
```

### `id` - 根据视频 ID 解析

```bash
# 通过平台 + 视频 ID 解析
go run main.go id --source douyin "视频ID"

# JSON 格式输出
go run main.go id --source douyin --format json "视频ID"

# 解析并下载
go run main.go id --source douyin -d "视频ID"
```

> `--source` 为必填参数，可用值可通过解析失败时的错误提示查看。

### `version` - 查看版本

```bash
go run main.go version
```

## 全局选项

| 选项 | 说明 |
|------|------|
| `--port, -p` | 服务监听端口（默认 `8080`，serve 命令） |
| `--version` | 显示版本信息 |

## 解析命令通用选项（parse / id）

| 选项 | 说明 |
|------|------|
| `--format` | 输出格式：`text`（默认）、`json` |
| `--download, -d` | 下载解析到的媒体文件（视频、图集、封面、音乐） |
| `--output-dir, -o` | 下载文件保存目录（默认 `.`，即当前目录） |

CLI 下载先将媒体流写入输出目录的临时文件，完成后原子发布。已有同名文件会保留，并报告冲突。输出文件系统需支持硬链接。媒体请求和跳转仅使用本次解析结果中已有媒体地址的可注册域名，并沿用解析请求的公网地址检查和显式代理配置。单个文件下载时限为 10 分钟。

## parse 独有选项

| 选项 | 说明 |
|------|------|
| `--file, -f` | 从文件读取链接（每行一个，`-` 代表 stdin） |


# Docker
获取 docker image
```bash
docker pull wujunwei928/parse-video
```

运行 docker 容器, 端口 8080
```bash
docker run -d -p 8080:8080 wujunwei928/parse-video
```

自定义端口运行
```bash
docker run -d -p 9090:9090 wujunwei928/parse-video -port 9090
```

运行docker容器，开启basic auth认证
```bash
docker run -d -p 8080:8080 -e PARSE_VIDEO_USERNAME=basic_auth_username -e PARSE_VIDEO_PASSWORD=basic_auth_password wujunwei928/parse-video
 ```

分享链接和解析过程中的跳转仅允许访问对应平台配置的上游域名。直连时，解析请求会拒绝私网、回环和其他特殊用途目标地址。

设置 HTTP/HTTPS 代理后，解析请求通过显式配置的代理发送。YouTube 也支持单独配置 SOCKS5 代理，平台专用代理优先于全局代理。只使用受信任的代理，代理故障时请求失败。
```bash
# 无认证代理
docker run -d -p 8080:8080 -e PARSE_VIDEO_PROXY=http://proxy.example.com:端口 wujunwei928/parse-video

# 有认证代理
docker run -d -p 8080:8080 -e PARSE_VIDEO_PROXY=http://user:pass@proxy.example.com:端口 wujunwei928/parse-video

# YouTube 专用 SOCKS5 代理（覆盖全局代理）
docker run -d -p 8080:8080 \\
  -e PARSE_VIDEO_YOUTUBE_PROXY=socks5://127.0.0.1:1080 \\
  wujunwei928/parse-video

# 全局代理 + YouTube 专用 SOCKS5 代理
docker run -d -p 8080:8080 \\
  -e PARSE_VIDEO_PROXY=http://proxy.example.com:端口 \\
  -e PARSE_VIDEO_YOUTUBE_PROXY=socks5://127.0.0.1:1080 \\
  wujunwei928/parse-video
```

查看前端页面  
访问: http://127.0.0.1:8080/  

视频与图集使用同一个解析接口。对完整分享链接进行 URL 编码，避免 `&` 后的分享参数丢失：
```bash
curl -G 'http://127.0.0.1:8080/api/v1/parse' --data-urlencode 'url=完整分享链接' | jq
```

小红书图集响应示例（地址为示意值）：
```json
{
  "status": "success",
  "data": {
    "author": {"uid": "123", "name": "作者", "avatar": "https://example.com/avatar.jpg"},
    "title": "图集标题",
    "video_url": "",
    "music_url": "",
    "cover_url": "https://example.com/cover.jpg",
    "images": [
      {"url": "https://example.com/1.jpg", "live_photo_url": ""},
      {"url": "https://example.com/2.jpg", "live_photo_url": "https://example.com/2.mp4"}
    ]
  }
}
```

小红书视频笔记的 `data.video_url` 为播放地址，`data.images` 为 `null`。图集笔记的 `data.video_url` 为空字符串，按顺序读取 `data.images`；同一项的 `live_photo_url` 非空时，该图片还附带一段动态视频。旧接口 `/video/share/url/parse` 成功时返回 `code: 200` 和 `msg`，`data` 结构相同。

| 字段名                           | 说明                  | 
|-------------------------------|---------------------| 
| author.uid                    | 视频作者id              |
| author.name                   | 视频作者名称              |
| author.avatar                 | 视频作者头像              |
| title                         | 视频标题                |
| video_url                     | 视频播放链接              |
| video_headers.Cookie          | TikTok 匿名播放 Cookie（可选，仅用于对应视频请求） |
| music_url                     | 视频音乐链接              |
| cover_url                     | 视频封面                |
| images.[index].url            | 图集图片地址              |
| images.[index].live_photo_url | 图集图片 livePhoto 视频地址 |
> 各平台返回的媒体类型可能不同，读取前请检查 `video_url` 是否非空、`images` 是否为非空数组。

### TikTok 下载请求头

服务进程自动获取并复用匿名 Cookie，无需配置账号。进程重启、Cookie 过期或上游更新时，值可能变化。请使用同一次响应中的 `data.video_url` 和 `data.video_headers.Cookie`，不要缓存或记录 Cookie。解析接口不设置 `Referer`。

客户端请求对应 TikTok HTTPS 视频地址时，如响应包含 `video_headers.Cookie`，将它的值原样作为 `Cookie` 请求头，并自行设置 `Referer`。例如：

```http
Cookie: tt_chain_token=<本次响应中的匿名播放值>
Referer: https://www.tiktok.com/
```

仅向对应的 TikTok 视频域名发送该 Cookie，不要转发给第三方或用于封面、图集。CLI 的 `-d` 已自动处理。浏览器脚本不能直接设置 `Cookie` 请求头，复制视频链接单独打开也可能返回 403。

# 开发检查

安装 pre-commit 后，在仓库根目录运行 `pre-commit install`。Gitleaks 在提交前检查暂存区，并对输出中的命中内容脱敏。

`gosec` 和 `govulncheck` 在每次提交前扫描整个 Go 项目。任一安全检查失败都会阻止提交。也可以运行以下命令检查。

```bash
pre-commit run --all-files
pre-commit run gosec --all-files
pre-commit run govulncheck --all-files
```

构建和扫描使用 `go.mod` 声明的 Go 版本，Docker 构建也固定到该版本。首次运行会安装固定版本的扫描器，`govulncheck` 需要访问 Go 漏洞数据库。

pre-commit 会安装固定版本的 `goimports`。如果它整理了 Go 文件，请检查改动并重新暂存后再提交。Go 源文件统一使用 LF 换行。

# 依赖模块
| 模块                                                                       | 作用               |
|--------------------------------------------------------------------------|------------------|
| [github.com/gin-gonic/gin](https://github.com/gin-gonic/gin)             | web框架            |
| [github.com/go-resty/resty/v2](https://github.com/go-resty/resty/v2)     | HTTP 和 REST 客户端  |
| [github.com/tidwall/gjson](https://github.com/tidwall/gjson)             | 使用一行代码获取JSON的值   |
| [github.com/PuerkitoBio/goquery](https://github.com/PuerkitoBio/goquery) | 类jQuery语法解析html页面 |


```bash
go get github.com/gin-gonic/gin
go get github.com/go-resty/resty/v2
go get github.com/tidwall/gjson
go get github.com/PuerkitoBio/goquery
```
