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

图先进入「总待看」。同一张图可以同时留在总待看里，并加入一个或多个项目。加入项目只记关系，不复制文件，也不把它从总待看拿走。

- **新建项目 / 添加项目。** 名称加上项目目录。目录是导出目的地。添加一个已经记过的目录会打开原来的项目。
- **废片是全局的。** 一旦标成废片，所有项目都不再把它当候选。
- **入选和落选按项目。** 同一个镜头可以在项目 A 入选，在项目 B 落选。还没放进项目的落选，先停在库一级的「落选」。
- **来源文件夹。** 只读索引，可以有多个。扫描收录 png、jpg、jpeg、gif、webp、bmp、tif、tiff。来源不能互相包含，也不能把项目目录包在里面。新扫到的图进入总待看，不会自动倒进第一个项目。
- **批次。** 按文件修改时间分组，默认间隔 20 分钟。可以整批加入某个项目。

顶栏切换项目。移除项目只删本机索引和关系，不删项目目录里的文件，也不动原图。

## 导出

导出只复制该项目里还没导出过的入选。已经导出的会跳过，所以可以反复点，只补新入选的。

- 只复制，不移动。记下导出时间和实际使用的文件名。
- 来源里常有 image.png、0001.png 这种重复名字。目标里同名且内容相同就跳过；内容不同则另存为「文件名 (2)」，并记住这个新名字。不覆盖已有文件。
- 分享不会把图复制进项目目录。

## 失联与重复

扫描发现路径不在时，把这一条标成失联，不删索引、分类、项目关系、备注或分享记录。新文件如果大小和开头 64KB 的指纹对上一条失联记录，会把历史认回来。已经同时存在的两张不同的图不会被并成一条；新出现的副本会折进同一张卡片，多出来的路径可以写进清理脚本。废片队列可以导出回收站清理脚本和路径清单，程序自己不执行删除。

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
