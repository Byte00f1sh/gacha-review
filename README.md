# 抽卡回看台

**Gacha Review** is a local gallery for reviewing AI gacha / roll images. Pictures already sit on disk — typically downloads from an online GPT Image session — and this app helps you decide what to share, what to keep as a runner-up, and what was an obvious miss. It does not copy, move, delete, or rewrite those files.

本地的生成图回看台。图已经在磁盘上（例如本机 ChatGPT 客户端留下的 GPT Image 文件），这个程序负责快速过一遍：哪些拿去分享，哪些算落选留下，哪些是废片。

它是回看台，不是相册管理器，也不是画布或工作流。

## 运行

需要 Go 1.22 或更新版本。纯 Go 实现，不需要 CGO，也不需要安装 gcc。Windows、macOS、Linux 都可以跑。

```bash
go run .
```

然后打开 http://127.0.0.1:47621

也可以先编译：

```bash
go build -o gacha-bench .
```

Windows 上可写成 `gacha-bench.exe`。

常用参数：

```bash
go run . -addr 127.0.0.1:47621
go run . -data D:\gacha-bench-data
```

`GACHA_BENCH_DATA` 环境变量同样指定数据目录。默认位置：

- Windows：`%AppData%\gacha-bench`
- macOS：`~/Library/Application Support/gacha-bench`
- Linux：`$XDG_CONFIG_HOME/gacha-bench`，否则 `~/.config/gacha-bench`

监听地址默认是本机回环。图床密钥和索引都在数据目录的 `gacha.db` 里，不进这个仓库。

## v1 功能

- **多个来源文件夹。** 来源是监视列表和路径索引。扫描收录 png、jpg、jpeg、gif、webp、bmp、tif、tiff，大约每 45 秒再扫一遍，也可以手动点「扫描」。
- **虚拟分类。** 待看、落选、废片都写在本地数据库里，按原始路径归类，不搬文件。
- **一键分享。** 读取原图，上传到可配置的 HTTP（multipart）或 S3 兼容图床，复制链接，并记入单独的「已分享链接」。分享不改变分类，卡片上也不出现已分享。
- **原图保持原样。** 程序不复制、不移动、不删除、不改写来源文件，也不把废片送进回收站。
- **缩略图只在数据目录。** 需要预览时生成的缩略图，以及分享记录用的小图，都写在本程序自己的数据目录里。

文件里如果嵌了提示词（PNG 文本块，或 JPEG / WebP 的 EXIF 描述），大图侧栏会显示。很多 GPT Image 下载没有这段信息。

## 三种整理

| 动作 | 在回看台里 | 磁盘上的文件 |
| --- | --- | --- |
| 落选 | 从待看移到「落选」 | 留在原路径 |
| 废片 | 从待看移到「废片」 | 留在原路径 |
| 分享并复制 | 上传图床，把链接记到「已分享链接」，并复制到剪贴板 | 留在原路径 |

满意的图可以分享后继续留在待看。

大图里可以用方向键翻页。`A` / `X` 做当前队列的两个分类动作并切到下一张，`S` 分享，`C` 加入对比，`1` 看实际像素。对比最多 4 张。选择模式、Ctrl/⌘ 点击或 Shift 连选可以一次处理多张。

## 已分享链接

「已分享链接」单独列出每次上传：地址、时间、当时的文件名、原路径，以及一张存在数据目录里的缩略图。可以再次复制。删掉一条记录只影响这个列表，不会动图床上的文件，也不会动本地原图。

## 图床

在「来源与设置」里配置，二选一：

- **HTTP 上传**：`multipart/form-data`。填写上传地址、文件字段名、可选请求头和表单字段，以及返回 JSON 里的链接字段（例如 `data.url`）。字段留空时会尝试常见位置。设置页带有 SM.MS、ImgBB、Lsky Pro、Chevereto 的空模板，密钥要自己填。
- **S3 兼容**：Endpoint、Region、Bucket、密钥、可选前缀、公开 URL 前缀、path-style 和 ACL。

## 开发

```bash
go test ./...
```

```
main.go              启动与静态资源
internal/bench       扫描、缩略图缓存、图床上传
internal/db          SQLite 索引
internal/server      HTTP API
web                  浏览器界面
```

界面是普通的 HTML、CSS 和 JavaScript，由 Go 嵌入后一起提供，这样 `go run .` 就能打开。以后如果要加原生壳，可以包住这个本地服务，这一版不包含 Wails、Tauri 或 Electron。

## 许可证

[MIT](LICENSE)
