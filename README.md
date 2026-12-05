# 抽卡回看台

**Gacha Review** is a local gallery for reviewing AI gacha / roll images. Pictures already sit on disk — typically downloads from an online GPT Image session — and this app helps you decide what to share, what to keep as a runner-up, and what was an obvious miss. Review is split into projects. Browsing and classifying only record paths. Copying into a project folder happens only when you explicitly export, and originals stay where they are.

本地的生成图回看台。图已经在磁盘上（例如本机 ChatGPT 客户端留下的 GPT Image 文件），这个程序负责按项目过一遍：哪些拿去分享，哪些算落选留下，哪些是废片，哪些要复制进项目目录。

它是回看台，不是相册管理器，也不是画布或工作流。浏览、分类、添加来源都只记路径。只有在看图台里点「导出」，才会把图复制到该项目的目录。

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

来源文件夹不能互相包含。同一张图只归一个来源；如果旧数据里已经有重叠，打开时会把分类留在更具体的那个来源上，删掉外层来源也不会把还被别的来源盖住的图退回待看。

如果 `-addr` 不是回环地址，启动日志会打印带口令的打开地址。没有这个口令，不能读图、改分类，也不能看到设置。设置页不回传密钥和请求头、表单里的机密值，只标明有没有填过；保存时这些格子留空表示不修改。

## 项目

回看按项目分开。每个项目有自己的待看、落选、废片，图不会堆进一个全局列表。

- **新建项目。** 填名称，并指定项目目录。这个目录是以后导出的目的地。如果这一层文件夹还不存在，程序只创建它，不会去动里面的图。
- **添加项目。** 打开一个已经存在的文件夹。这台回看台如果已经记过这个目录，就回到原来的项目；否则用文件夹名新建一条项目记录。添加不会扫描这个目录里的图，也不会把已导出的副本收进待看。
- **来源文件夹。** 仍然是只读索引，挂在当前项目上，可以有多个。扫描收录 png、jpg、jpeg、gif、webp、bmp、tif、tiff，大约每 45 秒再扫一遍，也可以手动点「扫描」。来源不能是项目目录，也不能把项目目录包在里面，免得导出的副本被当成新图扫回来。
- **虚拟分类。** 待看、落选、废片都写在本地数据库里，按原始路径归类，不搬文件。

顶栏可以在项目之间切换。从回看台移除一个项目，只删本机索引，不删除项目目录里的文件，也不动原图。

## 导出

导出是看图台里的明确动作。选中图片时复制选中的那些；没有选中时，复制当前列表里的图，筛选后的结果也算在内。

- 只复制，不移动。原文件留在原来的路径，内容和修改时间都不变。
- 文件按原文件名放进项目目录，不保留来源里的子文件夹。
- 目标里如果已经有同名文件，而且内容和原图一致，就跳过，不重写。
- 同名但内容不同时，另存为「文件名 (2)」「文件名 (3)」，不覆盖已经在那里的文件。
- 结果会写明复制了多少、另存了多少、跳过了多少。分享不会把图复制进项目目录。

## 其他

- **一键分享。** 读取原图，上传到可配置的 HTTP（multipart）或 S3 兼容图床，复制链接，并记入单独的「已分享链接」。分享不改变分类，卡片上也不出现已分享。
- **原图保持原样。** 除了上面的导出复制，程序不移动、不删除、不改写来源文件，也不把废片送进回收站。
- **缩略图只在数据目录。** 需要预览时生成的缩略图，以及分享记录用的小图，都写在本程序自己的数据目录里，不会写到来源旁边。

文件里如果嵌了提示词（PNG 文本块，或 JPEG / WebP 的 EXIF 描述），大图侧栏会显示。很多 GPT Image 下载没有这段信息。

## 回看动作

| 动作 | 在回看台里 | 磁盘上的文件 |
| --- | --- | --- |
| 落选 | 从待看移到「落选」 | 留在原路径 |
| 废片 | 从待看移到「废片」 | 留在原路径 |
| 分享并复制 | 上传图床，把链接记到「已分享链接」，并复制到剪贴板 | 留在原路径，不进项目目录 |
| 导出 | 把当前列表或选中的图复制到该项目的目录 | 原路径不动；项目目录里多一份副本 |

满意的图可以分享后继续留在待看，也可以再导出到项目目录。

大图里可以用方向键翻页。`A` / `X` 做当前队列的两个分类动作并切到下一张，`S` 分享，`C` 加入对比，`1` 看实际像素。对比最多 4 张。选择模式、Ctrl/⌘ 点击或 Shift 连选可以一次处理多张；超过 500 张会分批提交，中途失败可以重试剩下的，或只撤销已经成功的。列表一次显示一部分，可以继续加载，排序和筛选保持不变。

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
